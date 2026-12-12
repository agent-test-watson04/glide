'use client';

import dynamic from 'next/dynamic';
import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { api, ApiError, explain, finished, minutes, type Live, type Point, type Quote, rupees, type SavedPlace, type Suggestion, times, type Trip, type User } from '../lib/api';
import PlaceInput from './PlaceInput';

const MapView = dynamic(() => import('./MapView'), { ssr: false, loading: () => <div className="map" /> });

const headline: Record<Trip['status'], string> = {
  requested: 'Finding your driver…',
  offered: 'Finding your driver…',
  accepted: 'Your driver is on the way',
  arriving: 'Your driver is here',
  in_progress: 'On your way',
  completed: 'You have arrived',
  cancelled: 'Ride cancelled',
  no_drivers: 'No drivers available',
};

const none: Point[] = [];
type SavedPlaceDraft = { label: string; address: string; lat: string; lng: string };
const emptySavedPlace: SavedPlaceDraft = { label: '', address: '', lat: '', lng: '' };

// Places carry extra fields, and the API rejects anything it does not expect.
const stop = ({ lat, lon, name }: Point) => ({ lat, lon, name });

export default function Rider({ user, onSignOut }: { user: User; onSignOut: () => void }) {
  const [roads, setRoads] = useState<[Point, Point][]>([]);
  const [places, setPlaces] = useState<Point[]>([]);
  const [pickup, setPickup] = useState<Point>();
  const [dropoff, setDropoff] = useState<Point>();
  const [field, setField] = useState<'pickup' | 'dropoff'>('pickup');
  const [offer, setOffer] = useState<{ quote: Quote; path: Point[] }>();
  const [attempt, setAttempt] = useState(0); // bump to price the same ride again
  const [trip, setTrip] = useState<Trip>();
  const [live, setLive] = useState<Live>();
  const [nearby, setNearby] = useState<Point[]>(none);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [offline, setOffline] = useState(false);
  const [reconnect, setReconnect] = useState(0);
  const [suggestions, setSuggestions] = useState<Suggestion[]>([]);
  const [savedPlaces, setSavedPlaces] = useState<SavedPlace[]>([]);
  const [managingPlaces, setManagingPlaces] = useState(false);
  const [placeDraft, setPlaceDraft] = useState<SavedPlaceDraft>(emptySavedPlace);
  const [editingPlace, setEditingPlace] = useState<string>();

  // Shows the message, or signs out when the session has ended.
  const report = useCallback((problem: unknown) => {
    if (problem instanceof ApiError && problem.status === 401) onSignOut();
    else setError(explain(problem));
  }, [onSignOut]);

  const resume = useCallback(async () => {
    const { trips } = await api<{ trips: Trip[] }>('core/trips');
    setTrip(trips.find((t) => !finished(t.status)));
  }, []);

  const refreshSavedPlaces = useCallback(async () => {
    const result = await api<{ places: SavedPlace[] }>('core/saved-places');
    setSavedPlaces(result.places);
  }, []);

  useEffect(() => {
    api<{ segments: [Point, Point][] }>('dispatch/map').then((r) => setRoads(r.segments), report);
    api<{ places: Point[] }>('dispatch/places').then((r) => setPlaces(r.places), report);
    refreshSavedPlaces().catch(report);
    resume().catch(report);
  }, [report, refreshSavedPlaces, resume]);

  // Where they might be going, until they choose. Refreshed after each ride.
  const choosing = !trip && !dropoff;
  useEffect(() => {
    if (!choosing) return;
    let stale = false;
    api<{ suggestions: Suggestion[] }>(`core/suggestions${pickup ? `?from=${pickup.lat},${pickup.lon}` : ''}`)
      // Suggestions are a nicety: if they fail, booking still works.
      .then((r) => { if (!stale) setSuggestions(r.suggestions); }, () => { if (!stale) setSuggestions([]); });
    return () => { stale = true; };
  }, [choosing, pickup]);

  // Price the ride as soon as both ends are chosen.
  useEffect(() => {
    setOffer(undefined);
    if (!pickup || !dropoff || trip) return;
    let stale = false;
    const at = (p: Point) => `${p.lat},${p.lon}`;
    Promise.all([
      api<Quote>('core/quotes', { pickup: stop(pickup), dropoff: stop(dropoff) }),
      api<{ path: Point[] }>(`dispatch/route?from=${at(pickup)}&to=${at(dropoff)}`),
    ]).then(([quote, route]) => { if (!stale) setOffer({ quote, path: route.path }); },
      (problem) => { if (!stale) report(problem); });
    return () => { stale = true; };
  }, [pickup, dropoff, trip, attempt, report]);

  // Follow the current ride.
  const tripId = trip?.id;
  useEffect(() => {
    if (!tripId) return;
    const events = new EventSource(`/api/dispatch/trips/${tripId}/live`);
    let retry: ReturnType<typeof setTimeout>;
    events.onmessage = (message) => {
      const update = JSON.parse(message.data) as Live;
      setOffline(false);
      setLive(update);
      if (finished(update.trip.status)) events.close();
    };
    events.onerror = () => {
      setOffline(true);
      // The browser retries a dropped stream by itself, but gives up for good if it gets an
      // error reply, as it does while a service restarts. Then open a new one.
      if (events.readyState === EventSource.CLOSED) {
        api('core/me').catch((problem) => { if (problem instanceof ApiError && problem.status === 401) report(problem); });
        retry = setTimeout(() => setReconnect((n) => n + 1), 3000);
      }
    };
    return () => { clearTimeout(retry); events.close(); };
  }, [tripId, report, reconnect]);

  const current = live && live.trip.id === tripId ? live.trip : trip;

  // Idle cars around the pickup, while choosing and waiting.
  const watching = !current || current.status === 'requested' || current.status === 'offered';
  const around = current?.pickup ?? pickup;
  useEffect(() => {
    if (!watching) { setNearby(none); return; }
    const center = around ?? { lat: 13.041, lon: 80.2335 };
    let stale = false; // a reply that arrives after the ride starts must not bring the cars back
    const show = (cars: Point[]) => { if (!stale) setNearby(cars); };
    const load = () => api<{ cars: Point[] }>(`dispatch/drivers/near?at=${center.lat},${center.lon}`).then((r) => show(r.cars), () => show(none));
    load();
    const timer = setInterval(load, 3000);
    return () => { stale = true; clearInterval(timer); };
  }, [watching, around?.lat, around?.lon]); // eslint-disable-line react-hooks/exhaustive-deps

  async function run(action: () => Promise<void>) {
    setBusy(true);
    setError('');
    try {
      await action();
    } catch (problem) {
      report(problem);
    } finally {
      setBusy(false);
    }
  }

  const book = () => run(async () => {
    try {
      setTrip(await api<Trip>('core/trips', { quoteId: offer!.quote.id }));
    } catch (problem) {
      if (problem instanceof ApiError && problem.code === 'quote_expired') setAttempt((n) => n + 1);
      if (problem instanceof ApiError && problem.code === 'trip_already_active') return resume();
      throw problem;
    }
  });

  const cancel = () => run(async () => {
    const cancelled = await api<Trip>(`core/trips/${tripId}/cancel`, undefined, 'POST');
    setLive({ trip: cancelled });
  });

  function reset() {
    setTrip(undefined);
    setLive(undefined);
    setDropoff(undefined);
    setError('');
  }

  function startNewSavedPlace() {
    setEditingPlace(undefined);
    setPlaceDraft(emptySavedPlace);
  }

  function editSavedPlace(place: SavedPlace) {
    setEditingPlace(place.id);
    setPlaceDraft({ label: place.label, address: place.address, lat: String(place.lat), lng: String(place.lng) });
  }

  function saveManagedPlace(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    void run(async () => {
      const body = { label: placeDraft.label, address: placeDraft.address, lat: Number(placeDraft.lat), lng: Number(placeDraft.lng) };
      if (editingPlace) {
        const updated = await api<SavedPlace>(`core/saved-places/${editingPlace}`, body, 'PATCH');
        setSavedPlaces((currentPlaces) => currentPlaces.map((place) => place.id === updated.id ? updated : place));
      } else {
        const created = await api<SavedPlace>('core/saved-places', body);
        setSavedPlaces((currentPlaces) => [...currentPlaces, created]);
      }
      setPlaceDraft(emptySavedPlace);
      setEditingPlace(undefined);
    });
  }

  function deleteSavedPlace(id: string) {
    void run(async () => {
      await api<void>(`core/saved-places/${id}`, undefined, 'DELETE');
      setSavedPlaces((currentPlaces) => currentPlaces.filter((place) => place.id !== id));
      if (editingPlace === id) startNewSavedPlace();
    });
  }

  function saveCompletedDropoff(event: FormEvent<HTMLFormElement>, point: Point) {
    event.preventDefault();
    const values = new FormData(event.currentTarget);
    void run(async () => {
      const created = await api<SavedPlace>('core/saved-places', {
        label: values.get('label'), address: values.get('address'), lat: point.lat, lng: point.lon,
      });
      setSavedPlaces((currentPlaces) => [...currentPlaces, created]);
    });
  }

  const choose = (point: Point) => {
    setError('');
    const named = { ...point, name: point.name ?? 'Pinned location' };
    if (field === 'pickup') {
      setPickup(named);
      setField('dropoff');
    } else setDropoff(named);
  };

  const tracking = current && live?.trip.id === current.id ? live : undefined;

  return (
    <main className="app">
      <section className="panel">
        <header>
          <strong>Glide</strong>
          <button className="link" onClick={() => run(async () => { await api('core/auth/logout', undefined, 'POST'); onSignOut(); })}>
            Sign out ({user.name})
          </button>
        </header>
        <button className="link" type="button" aria-expanded={managingPlaces} onClick={() => setManagingPlaces((open) => !open)}>
          {managingPlaces ? 'Hide saved places' : `Saved places (${savedPlaces.length})`}
        </button>

        {managingPlaces && (
          <section aria-label="Manage saved places">
            <h2>Saved places</h2>
            {savedPlaces.length > 0 && (
              <ul className="suggestions">
                {savedPlaces.map((place) => (
                  <li key={place.id}>
                    <div className="quote">
                      <div><b>{place.label}</b><span>{place.address}</span></div>
                      <div>
                        <button className="link" type="button" onClick={() => editSavedPlace(place)}>Edit</button>
                        <button className="link" type="button" disabled={busy} onClick={() => deleteSavedPlace(place.id)}>Delete</button>
                      </div>
                    </div>
                  </li>
                ))}
              </ul>
            )}
            <form onSubmit={saveManagedPlace}>
              <h3>{editingPlace ? 'Edit place' : 'Add a place'}</h3>
              <input aria-label="Place label" placeholder="Name (for example, Home)" maxLength={30} required
                value={placeDraft.label} onChange={(event) => setPlaceDraft({ ...placeDraft, label: event.target.value })} />
              <input aria-label="Place address" placeholder="Address" required
                value={placeDraft.address} onChange={(event) => setPlaceDraft({ ...placeDraft, address: event.target.value })} />
              <input aria-label="Latitude" placeholder="Latitude" type="number" min={-90} max={90} step="any" required
                value={placeDraft.lat} onChange={(event) => setPlaceDraft({ ...placeDraft, lat: event.target.value })} />
              <input aria-label="Longitude" placeholder="Longitude" type="number" min={-180} max={180} step="any" required
                value={placeDraft.lng} onChange={(event) => setPlaceDraft({ ...placeDraft, lng: event.target.value })} />
              <button className="primary" disabled={busy}>{editingPlace ? 'Save changes' : 'Add saved place'}</button>
              {editingPlace && <button className="secondary" type="button" onClick={startNewSavedPlace}>Cancel edit</button>}
            </form>
          </section>
        )}

        {!current && (
          <>
            <h2>Where to?</h2>
            <PlaceInput label="Pickup" value={pickup} places={places} savedPlaces={savedPlaces} active={field === 'pickup'}
              onFocus={() => setField('pickup')} onChange={(p) => { setPickup(p); setError(''); if (p) setField('dropoff'); }} />
            <PlaceInput label="Destination" value={dropoff} places={places} savedPlaces={savedPlaces} active={field === 'dropoff'}
              onFocus={() => setField('dropoff')} onChange={(p) => { setDropoff(p); setError(''); }} />
            <p className="hint">Search, or tap a road on the map.</p>
            {!dropoff && suggestions.length > 0 && (
              <ul className="suggestions" aria-label="Suggested destinations">
                {suggestions.map((s) => (
                  <li key={`${s.lat},${s.lon}`}>
                    <button type="button" onClick={() => { setError(''); setDropoff(stop(s)); }}>
                      <b>{s.name}</b>
                      <span>{s.source === 'history' ? 'From your rides' : 'Popular'}</span>
                    </button>
                  </li>
                ))}
              </ul>
            )}
            {offer ? (
              <>
                <div className="quote">
                  <div><b>Glide car</b><span>{minutes(offer.quote.durationSeconds)} · {(offer.quote.distanceMeters / 1000).toFixed(1)} km</span></div>
                  <div className="amount">
                    <b className="price">{rupees(offer.quote.fare)}</b>
                    {offer.quote.surgePercent > 100 && <s aria-label="Normal price">{rupees(offer.quote.normalFare)}</s>}
                  </div>
                </div>
                {offer.quote.surgePercent > 100 && (
                  <p className="surge">Busy here: fares are {times(offer.quote.surgePercent)} while many people want rides.</p>
                )}
                <p className="hint">This price is held for 5 minutes.</p>
                <button className="primary" onClick={book} disabled={busy}>{busy ? 'Booking…' : 'Book ride'}</button>
              </>
            ) : pickup && dropoff && !error && <p className="hint">Getting your price…</p>}
          </>
        )}

        {current && (
          <div aria-live="polite">
            <h2>{headline[current.status]}</h2>
            {tracking?.etaSeconds !== undefined && (
              <p className="eta">{current.status === 'accepted' ? 'Arrives in' : 'Destination in'} {minutes(tracking.etaSeconds)}</p>
            )}
            {current.driver && (
              <div className="quote">
                <div><b>{current.driver.name}</b><span>{current.driver.model}</span></div>
                <b className="plate">{current.driver.plate}</b>
              </div>
            )}
            <p className="journey">{current.pickup.name || 'Pickup'}<br />→ {current.dropoff.name || 'Destination'}</p>
            <p>Fare <b>{rupees(current.fare)}</b>{current.surgePercent > 100 && ` · busy ${times(current.surgePercent)}`}{current.status === 'completed' && ' · paid (demo payment)'}</p>
            {current.status === 'completed' && !savedPlaces.some((place) => place.lat === current.dropoff.lat && place.lng === current.dropoff.lon) && (
              <form onSubmit={(event) => saveCompletedDropoff(event, current.dropoff)}>
                <h3>Save this destination?</h3>
                <input name="label" aria-label="Saved place label" placeholder="Name (for example, Home)" maxLength={30} required />
                <input name="address" aria-label="Saved place address" placeholder="Address" defaultValue={current.dropoff.name ?? ''} required />
                <button className="secondary" disabled={busy}>Save place</button>
              </form>
            )}
            {offline && !finished(current.status) && <p className="hint">Reconnecting…</p>}
            {finished(current.status) ? (
              <button className="primary" onClick={reset}>{current.status === 'completed' ? 'Done' : 'Try again'}</button>
            ) : current.status !== 'in_progress' && (
              <button className="secondary" onClick={cancel} disabled={busy}>Cancel ride</button>
            )}
          </div>
        )}
        {error && <p className="error" role="alert">{error}</p>}
      </section>

      <MapView
        roads={roads}
        pickup={current?.pickup ?? pickup}
        dropoff={current?.dropoff ?? dropoff}
        car={tracking && !finished(tracking.trip.status) ? tracking.driver : undefined}
        nearby={nearby}
        path={current ? tracking?.path ?? none : offer?.path ?? none}
        focus={current ? `${current.id} ${current.status} ${!!tracking?.driver}` : offer?.quote.id ?? ''}
        onPick={current ? undefined : choose}
      />
    </main>
  );
}
