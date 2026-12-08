'use client';

import dynamic from 'next/dynamic';
import { useCallback, useEffect, useRef, useState } from 'react';
import { api, ApiError, type Cell, explain, type Point, rupees, type Trip, type User } from '../lib/api';
import { advance, metres } from '../lib/drive';

const MapView = dynamic(() => import('./MapView'), { ssr: false, loading: () => <div className="map" /> });

const SPEED = 40; // metres per second: city driving, several times faster so a demo is short
const SAVED = 'glide-driver-position';
const ONLINE = 'glide-driver-online'; // kept for this tab, so a reload does not drop you
const none: Point[] = [];
const noCells: Cell[] = [];

const working = (t: Trip) => ['offered', 'accepted', 'arriving', 'in_progress'].includes(t.status);
const drivingTo = (t: Trip) => (t.status === 'accepted' ? t.pickup : t.status === 'in_progress' ? t.dropoff : undefined);
const at = (p: Point) => `${p.lat},${p.lon}`;

function savedPosition(): Point {
  try {
    const p = JSON.parse(localStorage.getItem(SAVED) ?? '');
    if (typeof p.lat === 'number' && typeof p.lon === 'number') return p;
  } catch { /* nothing saved yet */ }
  return { lat: 13.0418, lon: 80.2341 }; // Pondy Bazaar
}

export default function Driver({ user, onSignOut }: { user: User; onSignOut: () => void }) {
  const [roads, setRoads] = useState<[Point, Point][]>([]);
  const [online, setOnline] = useState(() => sessionStorage.getItem(ONLINE) === 'yes');
  const [position, setPosition] = useState<Point>(savedPosition);
  const [trip, setTrip] = useState<Trip>();
  const [path, setPath] = useState<Point[]>(none);
  const [there, setThere] = useState(false); // reached the end of the current leg
  const [notice, setNotice] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [now, setNow] = useState(Date.now());
  const [demand, setDemand] = useState<Cell[]>(noCells);

  // The one-second loop reads and writes these without restarting.
  const car = useRef(position);
  const current = useRef<Trip>(undefined);
  const leg = useRef({ key: '', path: none });
  // Counts the driver's own actions: a poll sent before one must not undo what it did.
  const acted = useRef(0);

  useEffect(() => {
    sessionStorage.setItem(ONLINE, online ? 'yes' : 'no');
  }, [online]);

  const report = useCallback((problem: unknown) => {
    if (problem instanceof ApiError && problem.status === 401) onSignOut();
    else setError(explain(problem));
  }, [onSignOut]);

  const show = useCallback((next?: Trip) => {
    current.current = next;
    setTrip(next);
  }, []);

  const move = useCallback((p: Point) => {
    car.current = p;
    setPosition(p);
    localStorage.setItem(SAVED, JSON.stringify(p));
  }, []);

  // Picks up the latest state of my trips, and says what happened to one that went away.
  const refresh = useCallback(async () => {
    const mark = acted.current;
    const { trips } = await api<{ trips: Trip[] }>('core/trips');
    if (mark !== acted.current) return;
    const before = current.current;
    const active = trips.find(working);
    if (before && working(before) && active?.id !== before.id) {
      const ended = trips.find((t) => t.id === before.id);
      if (ended?.status === 'completed') {
        show(ended);
        return;
      }
      setNotice(ended?.status === 'cancelled' ? 'The rider cancelled.' : 'That offer is no longer yours.');
    }
    if (active) {
      setNotice('');
      show(active);
    } else if (before?.status !== 'completed') show(undefined);
  }, [show]);

  useEffect(() => {
    api<{ segments: [Point, Point][] }>('dispatch/map').then((r) => setRoads(r.segments), report);
    // After a reload in the middle of a ride, carry on with it.
    api<{ trips: Trip[] }>('core/trips').then(({ trips }) => {
      const active = trips.find(working);
      if (active) { show(active); setOnline(true); }
    }, report);
  }, [report, show]);

  // Where riders are expected, to help a waiting driver decide where to be.
  const waiting = !trip;
  useEffect(() => {
    if (!waiting) { setDemand(noCells); return; }
    let stale = false;
    const load = () => api<{ cells: Cell[] }>('dispatch/demand')
      // The forecast is extra help: without it the screen simply has no shading.
      .then((r) => { if (!stale) setDemand(r.cells); }, () => { if (!stale) setDemand(noCells); });
    load();
    const timer = setInterval(load, 20_000);
    return () => { stale = true; clearInterval(timer); };
  }, [waiting]);

  // While online: drive one second further, report the position, and look for work.
  useEffect(() => {
    if (!online) return;
    let stopped = false;
    let timer: ReturnType<typeof setTimeout>;
    const tick = async () => {
      try {
        const t = current.current;
        const target = t && drivingTo(t);
        const key = t && target ? `${t.id} ${t.status}` : '';
        if (key !== leg.current.key) {
          const route = target ? await api<{ path: Point[] }>(`dispatch/route?from=${at(car.current)}&to=${at(target)}`) : undefined;
          leg.current = { key, path: route?.path ?? none };
          setThere(false);
        } else if (key) {
          const [next, rest] = advance(car.current, leg.current.path, SPEED);
          leg.current.path = rest;
          move(next);
          setThere(rest.length === 0);
        }
        setPath(leg.current.path.length ? [car.current, ...leg.current.path] : none);
        await api('dispatch/drivers/location', { lat: car.current.lat, lon: car.current.lon });
        await refresh();
        if (!stopped) setError('');
      } catch (problem) {
        if (!stopped) report(problem);
      }
      setNow(Date.now());
      if (!stopped) timer = setTimeout(tick, 1000);
    };
    tick();
    return () => { stopped = true; clearTimeout(timer); };
  }, [online, move, refresh, report]);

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

  const act = (action: 'accept' | 'decline' | 'arrive' | 'start' | 'complete') => run(async () => {
    acted.current++;
    const updated = await api<Trip | undefined>(`core/trips/${trip!.id}/${action}`, undefined, 'POST');
    acted.current++;
    if (action === 'decline') setNotice('Offer declined.');
    show(updated);
  });

  const goOffline = () => run(async () => {
    setOnline(false);
    await api('dispatch/drivers/offline', undefined, 'POST');
  });

  const signOut = () => run(async () => {
    setOnline(false);
    sessionStorage.removeItem(ONLINE);
    await api('dispatch/drivers/offline', undefined, 'POST');
    await api('core/auth/logout', undefined, 'POST');
    onSignOut();
  });

  // Tapping the map moves a waiting driver, since a laptop has no GPS in T. Nagar.
  const place = (p: Point) => run(async () => {
    await api(`dispatch/route?from=${at(p)}&to=${at(p)}`); // rejects points away from any road
    move(p);
  });

  const done = trip?.status === 'completed';
  const busyDriving = !!trip && working(trip);
  const secondsLeft = trip?.offerExpiresAt ? Math.max(0, Math.round((Date.parse(trip.offerExpiresAt) - now) / 1000)) : 0;

  return (
    <main className="app">
      <section className="panel">
        <header>
          <strong>Glide driver</strong>
          <button className="link" onClick={signOut} disabled={busy || busyDriving}>Sign out ({user.name})</button>
        </header>

        <div aria-live="polite">
          {!trip && (
            <>
              <h2>{online ? 'Waiting for a ride…' : 'You are offline'}</h2>
              {notice && <p className="eta">{notice}</p>}
              <p className="hint">Tap a road on the map to set where your car is.</p>
              {demand.length > 0 && <p className="hint"><span className="swatch" /> Darker areas expect more ride requests in the next 15 minutes.</p>}
              {online
                ? <button className="secondary" onClick={goOffline} disabled={busy}>Go offline</button>
                : <button className="primary" onClick={() => { setNotice(''); setOnline(true); }}>Go online</button>}
            </>
          )}

          {trip && (
            <>
              <h2>{{
                offered: 'New ride request', accepted: 'Drive to the pickup', arriving: 'Waiting for your rider',
                in_progress: 'Drive to the destination', completed: 'Ride complete',
                requested: '', cancelled: 'Ride cancelled', no_drivers: '',
              }[trip.status]}</h2>
              <div className="quote">
                <div>
                  <b>{trip.pickup.name || 'Pickup'}</b>
                  <span>to {trip.dropoff.name || 'Destination'}</span>
                </div>
                <b className="price">{rupees(trip.fare)}</b>
              </div>
              {trip.status === 'offered' && (
                <>
                  <p className="hint">{(metres(position, trip.pickup) / 1000).toFixed(1)} km away · {secondsLeft}s to answer</p>
                  <div className="choices">
                    <button className="secondary" onClick={() => act('decline')} disabled={busy}>Decline</button>
                    <button className="primary" onClick={() => act('accept')} disabled={busy || secondsLeft === 0}>Accept</button>
                  </div>
                </>
              )}
              {trip.status === 'accepted' && (
                <button className="primary" onClick={() => act('arrive')} disabled={busy || !there}>
                  {there ? 'I have arrived' : 'Driving…'}
                </button>
              )}
              {trip.status === 'arriving' && <button className="primary" onClick={() => act('start')} disabled={busy}>Start ride</button>}
              {trip.status === 'in_progress' && (
                <button className="primary" onClick={() => act('complete')} disabled={busy || !there}>
                  {there ? 'Complete ride' : 'Driving…'}
                </button>
              )}
              {done && (
                <>
                  <p className="eta">You earned {rupees(trip.fare)} (demo payment)</p>
                  <button className="primary" onClick={() => show(undefined)}>Next ride</button>
                </>
              )}
            </>
          )}
        </div>
        {error && <p className="error" role="alert">{error}</p>}
      </section>

      <MapView
        roads={roads}
        pickup={trip && !done ? trip.pickup : undefined}
        dropoff={trip && !done ? trip.dropoff : undefined}
        car={position}
        nearby={none}
        path={trip && !done ? path : none}
        heat={demand}
        focus={trip ? `${trip.id} ${trip.status} ${path.length > 0}` : demand.length ? 'demand' : ''}
        onPick={trip ? undefined : place}
      />
    </main>
  );
}
