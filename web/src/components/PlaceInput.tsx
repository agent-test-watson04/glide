'use client';

import { useState } from 'react';
import type { Point, SavedPlace } from '../lib/api';

type Props = { label: string; value?: Point; places: Point[]; savedPlaces: SavedPlace[]; active: boolean; onFocus: () => void; onChange: (p?: Point) => void };

export default function PlaceInput({ label, value, places, savedPlaces, active, onFocus, onChange }: Props) {
  const [text, setText] = useState<string | null>(null); // null: not typing
  const query = text?.trim().toLowerCase() ?? '';
  const savedMatches = text === null ? [] : savedPlaces
    .filter((p) => `${p.label} ${p.address}`.toLowerCase().includes(query)).slice(0, 5);
  const matches = text === null ? [] : places.filter((p) => p.name?.toLowerCase().includes(query)).slice(0, 6);

  return (
    <div className={active ? 'field active' : 'field'}>
      <input
        aria-label={label}
        placeholder={label}
        value={text ?? value?.name ?? ''}
        onFocus={() => { onFocus(); setText(''); }}
        onBlur={() => setText(null)}
        onChange={(event) => { setText(event.target.value); if (value) onChange(undefined); }}
      />
      {(savedMatches.length > 0 || matches.length > 0) && (
        <ul>
          {savedMatches.map((place) => (
            <li key={`saved-${place.id}`}>
              <button type="button" onMouseDown={(event) => { event.preventDefault(); onChange({ lat: place.lat, lon: place.lng, name: place.label }); setText(null); (document.activeElement as HTMLElement)?.blur(); }}>
                <b>{place.label}</b><br />{place.address}
              </button>
            </li>
          ))}
          {matches.map((place, index) => (
            // mousedown fires before the input loses focus and closes the list
            <li key={index}>
              <button type="button" onMouseDown={(event) => { event.preventDefault(); onChange(place); setText(null); (document.activeElement as HTMLElement)?.blur(); }}>
                {place.name}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
