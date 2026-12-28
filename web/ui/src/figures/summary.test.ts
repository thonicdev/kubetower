import { expect, it } from 'vitest';

import { graver, summaryOf } from './summary';

it('says the gravest part, wherever its head counts it', () => {
  const parts = [
    { key: 'late', level: 'warn', label: 'Late', count: 5 },
    { key: 'moving', level: 'busy', label: 'Moving', count: 2 },
    { key: 'down', level: 'bad', label: 'Down', count: 1 },
  ] as const;
  expect(summaryOf({ parts, total: 9, noun: 'clusters', one: 'cluster' })).toEqual({ level: 'bad', text: '1 down' });
});

it('keeps the first of two states as grave as each other', () => {
  const first = { level: 'warn', text: '3 high' } as const;
  const beside = { level: 'warn', text: '4 high in the cluster' } as const;
  expect(graver(first, beside)).toBe(first);
  expect(graver(first, { level: 'bad', text: '1 critical' })).toEqual({ level: 'bad', text: '1 critical' });
  expect(graver(first, undefined)).toBe(first);
});
