import { describe, expect, it } from 'vitest';

import { extras } from '.';

describe("the extras' emblems", () => {
  it('gives every extra a drawing of its own, no two alike', () => {
    expect(extras.filter((extra) => extra.emblem === undefined).map((extra) => extra.key)).toEqual([]);
    expect(new Set(extras.map((extra) => extra.emblem)).size).toBe(extras.length);
  });
});
