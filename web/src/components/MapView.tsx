'use client';

import { type GeoJSONSource, LngLatBounds, Map, Marker, setWorkerUrl } from 'maplibre-gl';
import 'maplibre-gl/dist/maplibre-gl.css';
import { useEffect, useRef, useState } from 'react';
import type { Point } from '../lib/api';

setWorkerUrl('/maplibre/maplibre-gl-worker.mjs');

export type MapProps = {
  roads: [Point, Point][];
  pickup?: Point;
  dropoff?: Point;
  car?: Point;
  nearby: Point[];
  path: Point[];
  /** The view re-frames when this changes, not every time the car moves. */
  focus: string;
  onPick?: (point: Point) => void;
};

// Roads get thicker as you zoom in.
const widen = (far: number, near: number): ['interpolate', ['linear'], ['zoom'], number, number, number, number] =>
  ['interpolate', ['linear'], ['zoom'], 13, far, 16, near];

const line = (paths: Point[][]) => ({
  type: 'Feature' as const,
  properties: {},
  geometry: { type: 'MultiLineString' as const, coordinates: paths.map((path) => path.map((p) => [p.lon, p.lat])) },
});

function marker(map: Map, className: string, at: Point) {
  const element = document.createElement('div');
  element.className = className;
  return new Marker({ element }).setLngLat([at.lon, at.lat]).addTo(map);
}

export default function MapView({ roads, pickup, dropoff, car, nearby, path, focus, onPick }: MapProps) {
  const container = useRef<HTMLDivElement>(null);
  const map = useRef<Map>(null);
  const pick = useRef(onPick);
  const [ready, setReady] = useState(false);
  pick.current = onPick;

  useEffect(() => {
    const created = new Map({
      container: container.current!,
      style: { version: 8, sources: {}, layers: [{ id: 'land', type: 'background', paint: { 'background-color': '#e9ebe6' } }] },
      center: [80.2335, 13.041],
      zoom: 14,
      attributionControl: { customAttribution: '© OpenStreetMap contributors' },
    });
    created.on('click', (event) => pick.current?.({ lat: event.lngLat.lat, lon: event.lngLat.lng }));
    created.on('load', () => {
      created.addSource('roads', { type: 'geojson', data: line([]) });
      created.addSource('route', { type: 'geojson', data: line([]) });
      // A darker edge under each road keeps the streets readable on the pale background.
      created.addLayer({ id: 'road-edges', type: 'line', source: 'roads', layout: { 'line-cap': 'round' }, paint: { 'line-color': '#b9bdb4', 'line-width': widen(2.5, 9) } });
      created.addLayer({ id: 'roads', type: 'line', source: 'roads', layout: { 'line-cap': 'round' }, paint: { 'line-color': '#ffffff', 'line-width': widen(1.5, 7) } });
      created.addLayer({
        id: 'route', type: 'line', source: 'route',
        layout: { 'line-cap': 'round', 'line-join': 'round' }, paint: { 'line-color': '#111111', 'line-width': 5 },
      });
      setReady(true);
    });
    map.current = created;
    return () => created.remove();
  }, []);

  useEffect(() => {
    if (ready) map.current!.getSource<GeoJSONSource>('roads')!.setData(line(roads));
  }, [ready, roads]);

  useEffect(() => {
    if (ready) map.current!.getSource<GeoJSONSource>('route')!.setData(line(path.length > 1 ? [path] : []));
  }, [ready, path]);

  useEffect(() => {
    const points = [pickup, dropoff, car, ...path].filter((p): p is Point => !!p);
    if (!ready || points.length === 0) return;
    const bounds = new LngLatBounds();
    for (const p of points) bounds.extend([p.lon, p.lat]);
    map.current!.fitBounds(bounds, { padding: 60, maxZoom: 16, duration: 600 });
    // Only `focus` decides when to move the camera.
  }, [ready, focus]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (!ready) return;
    const markers = [
      ...nearby.map((p) => marker(map.current!, 'pin car idle', p)),
      ...(pickup ? [marker(map.current!, 'pin from', pickup)] : []),
      ...(dropoff ? [marker(map.current!, 'pin to', dropoff)] : []),
      ...(car ? [marker(map.current!, 'pin car', car)] : []),
    ];
    return () => markers.forEach((m) => m.remove());
  }, [ready, nearby, pickup, dropoff, car]);

  return <div ref={container} className="map" />;
}
