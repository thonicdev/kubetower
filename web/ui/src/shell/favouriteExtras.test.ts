import { describe, expect, it } from 'vitest';

import { extraFavouriteOfHref, extraKeyOfHref } from './favouriteExtras';

describe('the extra a menu row opens', () => {
  it.each([
    ['/c/prod/x/security', 'security'],
    ['/c/prod/x/security/deep?sort=name', 'security'],
    ['/c/prod/x/custom/node-pressure', 'custom/node-pressure'],
    ['/c/prod/x/custom/api-latency?x=1', 'custom/api-latency'],
    ['/c/prod/pods', undefined],
    [undefined, undefined],
  ] as const)('%s is %s', (href, key) => {
    expect(extraKeyOfHref(href)).toBe(key);
  });

  it('keeps each custom extra a favourite of its own', () => {
    expect(extraFavouriteOfHref('/c/prod/x/custom/a-1')).toBe('extra:custom/a-1');
    expect(extraFavouriteOfHref('/c/prod/x/custom/b-2')).toBe('extra:custom/b-2');
  });
});
