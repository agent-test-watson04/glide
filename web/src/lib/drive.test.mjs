import assert from 'node:assert/strict';
import { test } from 'node:test';
import { advance, metres } from './drive.ts';

const start = { lat: 13, lon: 80 };
const path = [{ lat: 13.001, lon: 80 }, { lat: 13.001, lon: 80.001 }];
const first = metres(start, path[0]);

test('stops part way along a road', () => {
  const [at, rest] = advance(start, path, first / 2);
  assert.equal(rest.length, 2);
  assert.ok(Math.abs(metres(start, at) - first / 2) < 1);
});

test('turns the corner', () => {
  const [at, rest] = advance(start, path, first + 10);
  assert.equal(rest.length, 1);
  assert.ok(Math.abs(metres(path[0], at) - 10) < 1);
});

test('ends at the destination', () => {
  const [at, rest] = advance(start, path, 1e6);
  assert.deepEqual(at, path[1]);
  assert.equal(rest.length, 0);
});
