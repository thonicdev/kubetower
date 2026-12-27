import { describe, expect, it } from 'vitest';

import { diskLevel } from './figures';

describe("a disk's level", () => {
  it.each([
    [79, 'ok'],
    [80, 'warn'],
    [89, 'warn'],
    [90, 'bad'],
    [100, 'bad'],
  ])('at %i %% is %s', (used, level) => {
    expect(diskLevel({ claim: 'data', usedBytes: used, capacityBytes: 100, trustworthy: true })).toBe(level);
  });

  it('says nothing of a capacity that is not the claim’s', () => {
    expect(diskLevel({ claim: 'data', usedBytes: 99, capacityBytes: 100, trustworthy: false })).toBe('ok');
  });
});
