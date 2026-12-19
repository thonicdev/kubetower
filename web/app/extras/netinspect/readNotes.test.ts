import { describe, expect, it } from 'vitest';

import type { Flows } from './data';
import { readNotes } from './parts';

const read = (over: Partial<Flows>): Flows => ({
  mode: 'observed',
  source: 'hubble',
  state: 'read',
  window: 0,
  live: true,
  read: 10,
  narrowed: false,
  truncated: false,
  forwarded: 0,
  dropped: 0,
  rows: [],
  edges: [],
  ...over,
});

describe('readNotes', () => {
  it('names ten unavailable nodes and counts the rest', () => {
    const unavailable = Array.from({ length: 25 }, (_, i) => `node-${String(i).padStart(2, '0')}`);
    const [note] = readNotes(read({ partial: true, unavailable }));
    expect(note).toContain('partial: 25 nodes unavailable (node-00, ');
    expect(note).toContain('node-09 +15)');
    expect(note).not.toContain('node-10');
  });

  it('says a node could not be read where none is named, and the deadline apart', () => {
    expect(readNotes(read({ state: 'empty', partial: true }))).toEqual(['partial: a node could not be read']);
    expect(readNotes(read({ partial: true, cut: true }))).toEqual(['partial: a node did not answer in time']);
    expect(readNotes(read({}))).toEqual([]);
  });
});
