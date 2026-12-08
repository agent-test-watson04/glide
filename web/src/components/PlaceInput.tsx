'use client';

import { useState } from 'react';
import type { Point } from '../lib/api';

type Props = { label: string; value?: Point; places: Point[]; active: boolean; onFocus: () => void; onChange: (p?: Point) => void };

export default function PlaceInput({ label, value, places, active, onFocus, onChange }: Props) {
  const [text, setText] = useState<string | null>(null); // null: not typing
  const query = text?.trim().toLowerCase() ?? '';
  const matches = text === null ? [] : places.filter((p) => p.name!.toLowerCase().includes(query)).slice(0, 6);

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
      {matches.length > 0 && (
        <ul>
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
