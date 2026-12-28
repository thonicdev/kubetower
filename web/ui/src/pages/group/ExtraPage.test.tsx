import { act, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { ApiError } from '../../api';
import type { Extension, ExtensionState } from '../../extension';
import { resetKeyboardStack } from '../../keyboard/stack';
import { setKindsMemory } from '../../shell/kindsMemory';
import { mountApp, stubFetch, type MountedApp } from '../../testing/harness';
import { STATE_LIMIT_MS, STATE_STALE_MS } from './extraStates';

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  resetKeyboardStack();
  setKindsMemory({ showUnused: false, favourites: {} });
  localStorage.clear();
});

let app: MountedApp;
type Home = NonNullable<Extension['home']>;
const extra = (key: string, home?: Home, menu?: false): Extension => ({ key, nav: { label: key, path: `x/${key}`, ...(menu === false ? { menu } : {}) }, routes: [], ...(home === undefined ? {} : { home }) });
const says = (state: ExtensionState): Home => () => Promise.resolve(state);

async function open(extensions: Extension[], off: unknown[] = [], at = '/c/prod/group/extra'): Promise<HTMLElement> {
  stubFetch({
    '/api/session': { body: { identity: 'alice', idleExpiresAt: '2999-01-01T00:00:00Z', absoluteExpiresAt: '2999-01-01T00:00:00Z' } },
    '/api/clusters': { body: { state: 'ok', items: [{ name: 'prod', label: 'prod', state: 'ok' }] } },
    '/api/c/prod/extensions': { body: { state: 'ok', items: off } },
    '/api/c/prod/nav': {
      body: { state: 'ok', data: { groups: [{ key: 'extra', label: 'Extra', deferred: false, items: extensions.map((one) => ({ text: one.key, href: `/c/prod/x/${one.key}` })) }] } },
    },
    '/api/c/prod/nav/occupancy': { body: { state: 'ok', data: { kinds: {} } } },
    '/api/c/prod/namespaces': { body: { state: 'ok', items: [] } },
  });
  app = mountApp(at, extensions);
  return waitFor(() => {
    const page = document.querySelector<HTMLElement>('[data-group-page]');
    if (page?.querySelector('[data-extra-tile]') == null) throw new Error('no tile yet');
    return page;
  });
}

const tiles = (page: HTMLElement) => [...page.querySelectorAll('[data-extra-tile]')].map((one) => one.textContent);
const fine = (page: HTMLElement) => page.querySelector('[data-group-fine]') !== null;

describe('the page of the extras', () => {
  it('has the worst first, what is off last, and each emblem in the color of its state', async () => {
    const page = await open(
      [extra('plain'), extra('calm', says({ level: 'ok', text: '9 healthy' })), extra('late', says({ level: 'warn', text: '1 late' })), extra('broken', says({ level: 'bad', text: '2 down' })), extra('inside', undefined, false)],
      [{ key: 'spare', label: 'Spare', enabled: false }, { key: 'inside', label: 'Inside', enabled: false }],
    );
    await waitFor(() => {
      expect(tiles(page)).toEqual(['brokenFailing2 down', 'lateWarning1 late', 'plain', 'calm9 healthy', 'SpareOff']);
    });
    const colors = [...page.querySelectorAll<SVGElement>('[data-extra-tile] svg[data-emblem]')].map((one) => one.style.getPropertyValue('--color-deck'));
    expect(colors).toEqual(['var(--color-bad)', 'var(--color-warn)', '', 'var(--color-ok)', '']);
    expect(page.querySelector('[data-extra-off] a')?.getAttribute('href')).toBe('/settings/extra?cluster=prod&extra=spare');
    expect(fine(page)).toBe(false);
  });

  it('says a read that was refused and one that failed, and neither is fine', async () => {
    const page = await open([
      extra('calm', says({ level: 'ok', text: '9 healthy' })),
      extra('refused', () => Promise.reject(new ApiError(403, 'You may not list this.', { code: 'list_forbidden' }))),
      extra('failed', () => Promise.reject(new Error('timed out'))),
    ]);
    await waitFor(() => {
      expect(tiles(page)).toEqual(['refusedRefused', 'failedNot read', 'calm9 healthy']);
    });
    expect(page.querySelector('[data-extra-tile="refused"]')?.getAttribute('data-level')).toBe('unknown');
    expect(fine(page)).toBe(false);
  });

  it('says that nothing is in trouble once all of them were read', async () => {
    const page = await open([extra('plain'), extra('calm', says({ level: 'ok', text: '9 healthy' })), extra('gone', says({ level: 'off', text: 'Not installed' }))]);
    await waitFor(() => {
      expect(fine(page)).toBe(true);
    });
  });

  it('reads one after another, and nothing more once it is closed', async () => {
    const asked: string[] = [];
    const waiting: (() => void)[] = [];
    const slow = (key: string) =>
      extra(key, () => {
        asked.push(key);
        return new Promise((done) => {
          waiting.push(() => {
            done({ level: 'ok', text: key });
          });
        });
      });
    await open([slow('one'), slow('two'), slow('three')]);
    await waitFor(() => {
      expect(asked).toEqual(['one']);
    });
    await act(async () => {
      waiting[0]?.();
      await Promise.resolve();
    });
    await waitFor(() => {
      expect(asked).toEqual(['one', 'two']);
    });
    await act(async () => {
      await app.router.navigate('/c/prod/group/favourites');
    });
    await waitFor(() => {
      expect(document.querySelector('[data-group-page="favourites"]')).not.toBeNull();
    });
    await act(async () => {
      waiting[1]?.();
      await Promise.resolve();
    });
    expect(asked).toEqual(['one', 'two']);
  });

  it('asks the heavy ones last, wherever they are in the menu', async () => {
    const asked: string[] = [];
    const noted = (key: string) =>
      extra(key, () => {
        asked.push(key);
        return Promise.resolve({ level: 'ok', text: key });
      });
    await open([{ ...noted('pods'), homeIsHeavy: true }, noted('one'), noted('two')]);
    await waitFor(() => {
      expect(asked).toEqual(['one', 'two', 'pods']);
    });
  });

  it('gives up on one that does not answer, and draws the waiting ones as neither fine nor failing', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let dropped = false;
    const page = await open([
      extra('stuck', (_, signal) => {
        signal.addEventListener('abort', () => {
          dropped = true;
        });
        return new Promise(() => undefined);
      }),
      extra('next', says({ level: 'ok', text: '9 healthy' })),
    ]);
    expect(tiles(page)).toEqual(['stuck…', 'next…']);
    for (const tile of page.querySelectorAll('[data-extra-tile]')) {
      expect(tile.getAttribute('data-level')).toBeNull();
      expect(tile.querySelector<SVGElement>('svg[data-emblem]')?.style.getPropertyValue('--color-deck')).toBe('');
    }
    expect(fine(page)).toBe(false);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(STATE_LIMIT_MS);
    });
    await waitFor(() => {
      expect(tiles(page)).toEqual(['stuckNot read', 'next9 healthy']);
    });
    expect(dropped).toBe(true);
    expect(fine(page)).toBe(false);
  });

  it('does not count an answer of more than five minutes ago, and reads it again', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const waiting: (() => void)[] = [];
    let asked = 0;
    const page = await open([
      extra('one', () => {
        asked += 1;
        if (asked === 1) return Promise.resolve({ level: 'ok', text: '9 healthy' });
        return new Promise((done) => {
          waiting.push(() => {
            done({ level: 'bad', text: '1 down' });
          });
        });
      }),
    ]);
    await waitFor(() => {
      expect(fine(page)).toBe(true);
    });
    const back = async (after: number): Promise<HTMLElement> => {
      await act(() => app.router.navigate('/c/prod/group/favourites'));
      await act(async () => {
        await vi.advanceTimersByTimeAsync(after);
      });
      await act(() => app.router.navigate('/c/prod/group/extra'));
      return waitFor(() => {
        const now = document.querySelector<HTMLElement>('[data-group-page="extra"]');
        if (now === null) throw new Error('no page yet');
        return now;
      });
    };
    // A recent one is served as it is.
    const recent = await back(1000);
    expect(tiles(recent)).toEqual(['one9 healthy']);
    expect(asked).toBe(1);

    // Left before the five minutes and opened after them, the answer is still held.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(STATE_STALE_MS / 2);
    });
    const later = await back(STATE_STALE_MS / 2);
    await waitFor(() => {
      expect(asked).toBe(2);
    });
    expect(tiles(later)).toEqual(['one…']);
    expect(fine(later)).toBe(false);
    await act(async () => {
      waiting[0]?.();
      await Promise.resolve();
    });
    await waitFor(() => {
      expect(tiles(later)).toEqual(['oneFailing1 down']);
    });
  });

  it('gives a favorite the same state', async () => {
    setKindsMemory({ showUnused: false, favourites: { prod: ['extra:broken'] } });
    const page = await open([extra('broken', says({ level: 'bad', text: '2 down' }))], [], '/c/prod/group/favourites');
    await waitFor(() => {
      expect(tiles(page)).toEqual(['brokenFailing2 down']);
    });
  });
});
