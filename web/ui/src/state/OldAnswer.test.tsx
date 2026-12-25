import { render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { OldAnswer } from './OldAnswer';

beforeEach(() => {
  vi.useFakeTimers({ now: new Date(2026, 9, 10, 14, 3, 5) });
});
afterEach(() => {
  vi.useRealTimers();
});

const drawn = (over: Partial<Parameters<typeof OldAnswer>[0]['query']> = {}) =>
  render(<OldAnswer query={{ isError: true, data: {}, error: new Error('It did not answer.'), dataUpdatedAt: new Date(2026, 9, 10, 14, 2, 1).getTime(), ...over }} />).container;

describe('an answer kept after a read that failed', () => {
  it('says when it was read and what failed', () => {
    expect(drawn().textContent).toBe('Old: read at 14:02:01Refresh failed: It did not answer.');
    expect(drawn().querySelector('[data-stale]')?.getAttribute('title')).toBeNull();
  });

  it('names the day where it is another', () => {
    expect(drawn({ dataUpdatedAt: new Date(2026, 9, 9, 14, 2, 1).getTime() }).textContent).toContain('Old: read at Oct 9, 14:02');
  });

  it('keeps the detail for the tooltip', () => {
    const c = drawn({ error: Object.assign(new Error('It did not answer.'), { detail: 'dial tcp: timeout' }) });
    expect(c.querySelector('[data-stale]')?.getAttribute('title')).toBe('dial tcp: timeout');
    expect(c.textContent).not.toContain('dial tcp');
  });

  it('is nothing without a failure, or without an answer to mark', () => {
    expect(drawn({ isError: false, error: null }).textContent).toBe('');
    expect(drawn({ data: undefined }).textContent).toBe('');
  });
});
