// Moves the demo driver's car along a road path, standing in for a phone's GPS.
import type { Point } from './api';

export function metres(a: Point, b: Point) {
  const rad = Math.PI / 180;
  const x = (b.lon - a.lon) * rad * Math.cos(((a.lat + b.lat) / 2) * rad);
  const y = (b.lat - a.lat) * rad;
  return Math.hypot(x, y) * 6_371_000;
}

/** Moves up to `distance` metres along `path`; returns the new position and what is left. */
export function advance(at: Point, path: Point[], distance: number): [Point, Point[]] {
  let index = 0;
  for (; index < path.length; index++) {
    const next = path[index];
    const length = metres(at, next);
    if (length > distance) {
      const share = distance / length;
      return [{ lat: at.lat + (next.lat - at.lat) * share, lon: at.lon + (next.lon - at.lon) * share }, path.slice(index)];
    }
    distance -= length;
    at = next;
  }
  return [at, []];
}
