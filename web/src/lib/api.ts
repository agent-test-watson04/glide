export type Point = { lat: number; lon: number; name?: string };
export type SavedPlace = { id: string; label: string; address: string; lat: number; lng: number };
export type User = { id: string; email: string; name: string; role: 'rider' | 'driver' };
export type Cell = { south: number; west: number; north: number; east: number; expected: number };
export type Suggestion = Point & { source: 'history' | 'popular' };
export type Quote = { id: string; distanceMeters: number; durationSeconds: number; fare: number; normalFare: number; surgePercent: number; expiresAt: string };
export type TripStatus =
  | 'requested' | 'offered' | 'accepted' | 'arriving' | 'in_progress' | 'completed' | 'cancelled' | 'no_drivers';
export type Trip = {
  id: string; status: TripStatus; pickup: Point; dropoff: Point; fare: number; surgePercent: number; paid: boolean;
  driver?: { name: string; model: string; plate: string };
  offerExpiresAt?: string;
};
export type Live = { trip: Trip; driver?: Point; etaSeconds?: number; path?: Point[] };

export const finished = (status: TripStatus) => status === 'completed' || status === 'cancelled' || status === 'no_drivers';

export class ApiError extends Error {
  constructor(public code: string, public status: number) {
    super(code);
  }
}

export async function api<T>(path: string, body?: unknown, method = body === undefined ? 'GET' : 'POST'): Promise<T> {
  const response = await fetch(`/api/${path}`, {
    method,
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (response.status === 204) return undefined as T;
  const data = await response.json().catch(() => null);
  if (!response.ok || data === null) throw new ApiError(data?.error ?? 'server_error', response.status);
  return data as T;
}

const messages: Record<string, string> = {
  wrong_email_or_password: 'Wrong email or password.',
  email_taken: 'That email already has an account.',
  invalid_email: 'Enter a valid email address.',
  invalid_password: 'Use a password of at least 10 characters.',
  invalid_name: 'Enter your name.',
  too_many_attempts: 'Too many attempts. Try again in 15 minutes.',
  outside_service_area: 'We only cover T. Nagar. Pick a point on a road there.',
  no_route: 'No road route between those points.',
  trip_too_short: 'Those points are too close together.',
  routing_unavailable: 'Cannot price rides right now. Try again.',
  quote_expired: 'That price expired. Here is a new one.',
  not_signed_in: 'Please sign in again.',
  invalid_transition: 'It is too late for that.',
  offer_expired: 'That offer expired.',
  not_there: 'You are not there yet.',
  location_unavailable: 'Cannot check your location. Try again.',
  trip_not_found: 'That ride is no longer yours.',
  invalid_vehicle: 'Enter your car model and a plate of 4 to 12 characters.',
  plate_taken: 'That plate is already registered.',
  locations_unavailable: 'Cannot share your location right now.',
  invalid_label: 'Use a place name between 1 and 30 characters.',
  invalid_address: 'Enter an address for this place.',
  invalid_coordinates: 'Enter valid coordinates for this place.',
  home_already_exists: 'You already have a saved Home place.',
  work_already_exists: 'You already have a saved Work place.',
  saved_places_limit: 'You can save up to 10 places. Delete one to add another.',
  saved_place_conflict: 'A saved place could not be added because it conflicts with another place.',
};

export const explain = (error: unknown) =>
  (error instanceof ApiError && messages[error.code]) || 'Something went wrong. Try again.';

export const rupees = (paise: number) => `₹${(paise / 100).toLocaleString('en-IN')}`;
export const times = (percent: number) => `${(percent / 100).toFixed(1)}×`;
export const minutes = (seconds: number) => `${Math.max(1, Math.round(seconds / 60))} min`;
