import { onlineManager } from '@tanstack/react-query';
import { act, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { ApiError } from '../../api';
import type { Extension, ExtensionState } from '../../extension';
import { resetKeyboardStack } from '../../keyboard/stack';
import { setKindsMemory } from '../../shell/kindsMemory';
import { mountApp, stubFetch, type MountedApp } from '../../testing/harness';
import { STATE_STALE_MS } from './extraStates';
import { STATE_LIMIT_MS } from './secondRead';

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

const ofCluster = (name: string, extensions: Extension[], off: unknown[]): Parameters<typeof stubFetch>[0] => ({
  [`/api/c/${name}/extensions`]: { body: { state: off.length === 0 ? 'empty' : 'ok', items: off } },
  [`/api/c/${name}/nav`]: {
    body: { state: 'ok', data: { groups: [{ key: 'extra', label: 'Extra', deferred: false, items: extensions.map((one) => ({ text: one.key, href: `/c/${name}/x/${one.key}` })) }] } },
  },
  [`/api/c/${name}/nav/occupancy`]: { body: { state: 'ok', data: { kinds: {} } } },
  [`/api/c/${name}/namespaces`]: { body: { state: 'ok', items: [] } },
});

async function open(extensions: Extension[], off: unknown[] = [], at = '/c/prod/group/extra', listing: Parameters<typeof stubFetch>[0] = {}): Promise<HTMLElement> {
  stubFetch({
    '/api/session': { body: { identity: 'alice', idleExpiresAt: '2999-01-01T00:00:00Z', absoluteExpiresAt: '2999-01-01T00:00:00Z' } },
    '/api/clusters': { body: { state: 'ok', items: ['prod', 'lab'].map((name) => ({ name, label: name, state: 'ok' })) } },
    ...ofCluster('prod', extensions, off),
    ...ofCluster('lab', extensions, off),
    ...listing,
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

  it('does not say it where no extra has said that it is fine', async () => {
    const page = await open([extra('plain'), extra('empty', says({ text: 'No clusters' })), extra('gone', says({ level: 'off', text: 'Not installed' }))]);
    await waitFor(() => {
      expect(tiles(page)).toEqual(['plain', 'emptyNo clusters', 'goneNot installed']);
    });
    expect(fine(page)).toBe(false);
  });

  it('neither says it nor sorts before the last one has answered', async () => {
    let answer: (() => void) | undefined;
    const slow = extra(
      'slow',
      () =>
        new Promise((done) => {
          answer = () => {
            done({ level: 'ok', text: '3 ready' });
          };
        }),
    );
    for (const [first, last, calm] of [
      [{ level: 'ok', text: 'healthy' }, ['firsthealthy', 'worsehealthy', 'slow3 ready'], true],
      [{ level: 'bad', text: 'down' }, ['worseFailingdown', 'firsthealthy', 'slow3 ready'], false],
    ] as const) {
      const page = await open([extra('first', says({ level: 'ok', text: 'healthy' })), extra('worse', says(first)), slow]);
      const waiting = ['firsthealthy', calm ? 'worsehealthy' : 'worseFailingdown', 'slow…'];
      await waitFor(() => {
        expect(tiles(page)).toEqual(waiting);
      });
      expect(fine(page)).toBe(false);
      await act(async () => {
        answer?.();
        await Promise.resolve();
      });
      await waitFor(() => {
        expect([tiles(page), fine(page)]).toEqual([last, calm]);
      });
      app.view.unmount();
    }
  });

  it('says that one is on and cannot open here', async () => {
    const page = await open([extra('calm', says({ level: 'ok', text: '9 healthy' }))], [{ key: 'spare', label: 'Spare', enabled: true, unavailable: { reason: 'It needs a newer cluster.' } }]);
    await waitFor(() => {
      expect(tiles(page)).toEqual(['calm9 healthy', 'SpareUnavailable']);
    });
    expect(page.querySelector('[data-extra-off] a')?.getAttribute('title')).toBe('It needs a newer cluster.');
  });

  it.each([
    ['not_served', true],
    ['permission', true],
    ['unreviewable', false],
  ] as const)('is fine beside one that cannot open here only where that is an answer: %s', async (code, said) => {
    const page = await open([extra('calm', says({ level: 'ok', text: '9 healthy' }))], [{ key: 'spare', label: 'Spare', enabled: true, unavailable: { code, reason: 'no' } }]);
    await waitFor(() => {
      expect([tiles(page), fine(page)]).toEqual([['calm9 healthy', 'SpareUnavailable'], said]);
    });
  });

  const calm = extra('calm', says({ level: 'ok', text: '9 healthy' }));
  it.each([
    ['failed', { status: 502, body: { status: 502, title: 'Bad Gateway', code: 'unreachable', detail: 'no' } }],
    ['is unreadable', { status: 200, body: { state: 'unreadable', reason: { code: 'unreachable', message: 'no' } } }],
  ])('is not fine where the read of the list of the extras %s', async (_, reply) => {
    const page = await open([calm], [], undefined, { '/api/c/prod/extensions': reply });
    await waitFor(() => {
      expect(tiles(page)).toEqual(['calm9 healthy']);
    });
    expect(fine(page)).toBe(false);
  });

  it('is fine only once the list of the extras was read', async () => {
    let release = (): void => undefined;
    const after = new Promise<void>((done) => {
      release = done;
    });
    const page = await open([calm], [], undefined, { '/api/c/prod/extensions': { body: { state: 'empty', items: [] }, after } });
    await waitFor(() => {
      expect(tiles(page)).toEqual(['calm9 healthy']);
    });
    expect(fine(page)).toBe(false);
    release();
    await waitFor(() => {
      expect(fine(page)).toBe(true);
    });
  });

  it('keeps the answers of each cluster apart', async () => {
    const page = await open([extra('one', (cluster) => Promise.resolve({ level: 'ok', text: `of ${cluster}` }))]);
    await waitFor(() => {
      expect(tiles(page)).toEqual(['oneof prod']);
    });
    await act(() => app.router.navigate('/c/lab/group/extra'));
    await waitFor(() => {
      expect([...document.querySelectorAll('[data-extra-tile]')].map((one) => one.textContent)).toEqual(['oneof lab']);
    });
  });

  it('drops the read under way once it is closed', async () => {
    let dropped = false;
    await open([
      extra('stuck', (_, signal) => {
        signal.addEventListener('abort', () => {
          dropped = true;
        });
        return new Promise(() => undefined);
      }),
    ]);
    expect(dropped).toBe(false);
    await act(() => app.router.navigate('/c/prod/group/favourites'));
    await waitFor(() => {
      expect(dropped).toBe(true);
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

  describe('left open', () => {
    let seen: DocumentVisibilityState = 'visible';
    const see = async (now: DocumentVisibilityState): Promise<void> => {
      seen = now;
      await act(async () => {
        document.dispatchEvent(new Event('visibilitychange'));
        await Promise.resolve();
      });
    };
    const wait = (ms: number) =>
      act(async () => {
        await vi.advanceTimersByTimeAsync(ms);
      });
    beforeEach(() => {
      seen = 'visible';
      vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => seen);
      vi.useFakeTimers({ shouldAdvanceTime: true });
    });
    afterEach(() => {
      onlineManager.setOnline(true);
      vi.restoreAllMocks();
    });

    const late: ExtensionState = { level: 'warn', text: 'late' };
    const down: ExtensionState = { level: 'bad', text: 'down' };
    const healthy: ExtensionState = { level: 'ok', text: 'healthy' };
    /** Extras that answer `first`, then `then` once `answer` lets each. */
    async function twice(first: readonly ExtensionState[] = [healthy, healthy], then: readonly ExtensionState[] = [late, down]): Promise<{ page: HTMLElement; asked: string[]; answer: () => Promise<void> }> {
      const asked: string[] = [];
      let release: (() => void) | undefined;
      const one = (key: string, at: number) =>
        extra(key, () => {
          asked.push(key);
          if (asked.filter((each) => each === key).length === 1) return Promise.resolve(first[at] ?? healthy);
          return new Promise((done) => {
            release = () => {
              done(then[at] ?? healthy);
            };
          });
        });
      const page = await open(['one', 'two', 'three'].slice(0, first.length).map(one));
      await waitFor(() => {
        expect(page.querySelector('[aria-busy="false"]')).not.toBeNull();
      });
      const answer = async (): Promise<void> => {
        await act(async () => {
          release?.();
          await vi.advanceTimersByTimeAsync(10);
        });
      };
      return { page, asked, answer };
    }
    const before = ['onehealthy', 'twohealthy'];
    const after = ['twoFailingdown', 'oneWarninglate'];

    it('is read again after five minutes, one by one, and moves no tile until all have answered', async () => {
      const { page, asked, answer } = await twice();
      await wait(STATE_STALE_MS - 5000);
      expect(asked).toEqual(['one', 'two']);
      await wait(6000);
      expect(asked).toEqual(['one', 'two', 'one']);
      expect([tiles(page), fine(page)]).toEqual([before, true]);
      await answer();
      expect(asked).toEqual(['one', 'two', 'one', 'two']);
      // The first is late now: it says so where it is, and the page is no longer fine.
      expect([tiles(page), fine(page)]).toEqual([['oneWarninglate', 'twohealthy'], false]);
      await answer();
      await waitFor(() => {
        expect([tiles(page), fine(page)]).toEqual([after, false]);
      });
      await wait(STATE_STALE_MS + 1000);
      expect(asked).toHaveLength(5);
    });

    it('reads again five minutes after its own read a state that was there when the page opened', async () => {
      const asked: string[] = [];
      const one = (key: string) =>
        extra(key, () => {
          asked.push(key);
          return Promise.resolve(healthy);
        });
      const page = await open([one('one'), one('two')]);
      await waitFor(() => {
        expect(fine(page)).toBe(true);
      });
      await act(() => app.router.navigate('/c/prod/group/favourites'));
      await wait(4 * 60_000);
      // Four minutes old: served as it is, and due a minute later.
      await act(() => app.router.navigate('/c/prod/group/extra'));
      await wait(50_000);
      expect(asked).toEqual(['one', 'two']);
      await wait(15_000);
      expect(asked).toEqual(['one', 'two', 'one', 'two']);
      await wait(STATE_STALE_MS - 30_000);
      expect(asked).toHaveLength(4);
      await wait(31_000);
      expect(asked).toHaveLength(6);
    });

    it('reads alone the one state that is due, and the others at their own time', async () => {
      const asked: string[] = [];
      const one = (key: string) =>
        extra(key, () => {
          asked.push(key);
          return Promise.resolve(healthy);
        });
      setKindsMemory({ showUnused: false, favourites: { prod: ['extra:one'] } });
      await open([one('one'), one('two')], [], '/c/prod/group/favourites');
      await waitFor(() => {
        expect(asked).toEqual(['one']);
      });
      await wait(3 * 60_000);
      await act(() => app.router.navigate('/c/prod/group/extra'));
      await waitFor(() => {
        expect(asked).toEqual(['one', 'two']);
      });
      await wait(2 * 60_000 + 1000);
      expect(asked).toEqual(['one', 'two', 'one']);
      await wait(3 * 60_000);
      expect(asked).toEqual(['one', 'two', 'one', 'two']);
    });

    it('reads in one round the states that are due within a minute of each other', async () => {
      const asked: string[] = [];
      const one = (key: string, takes: number) =>
        extra(key, () => {
          asked.push(key);
          return new Promise((done) => setTimeout(() => { done(healthy); }, takes));
        });
      await open([one('one', 0), one('two', 25_000)]);
      await wait(26_000);
      expect(asked).toEqual(['one', 'two']);
      // The second is due 25 seconds after the first.
      await wait(STATE_STALE_MS - 20_000);
      // The first answers, then the second is asked.
      await wait(10);
      expect(asked).toEqual(['one', 'two', 'one', 'two']);
    });

    it('sets no clock where no extra has a state to give', async () => {
      const clock = vi.spyOn(globalThis, 'setTimeout');
      await open([extra('plain')]);
      await wait(1000);
      expect(clock.mock.calls.filter(([, ms]) => ms === Infinity)).toEqual([]);
    });

    it('says that nothing is in trouble again only once a whole round is fine', async () => {
      const { page, answer } = await twice([down, healthy], [healthy, healthy]);
      await wait(STATE_STALE_MS + 1000);
      expect([tiles(page), fine(page)]).toEqual([['oneFailingdown', 'twohealthy'], false]);
      await answer();
      expect([tiles(page), fine(page)]).toEqual([before, false]);
      await answer();
      await waitFor(() => {
        expect([tiles(page), fine(page)]).toEqual([before, true]);
      });
    });

    it('leaves a tile where it is when it turns bad before the last one has answered', async () => {
      const { page, answer } = await twice([healthy, healthy, healthy], [healthy, down, healthy]);
      await wait(STATE_STALE_MS + 1000);
      await answer();
      await answer();
      expect([tiles(page), fine(page)]).toEqual([['onehealthy', 'twoFailingdown', 'threehealthy'], false]);
      await answer();
      await waitFor(() => {
        expect(tiles(page)).toEqual(['twoFailingdown', 'onehealthy', 'threehealthy']);
      });
    });

    it('is not fine without a network', async () => {
      let asked = 0;
      const page = await open([
        extra('one', () => {
          asked += 1;
          return asked === 1 ? Promise.resolve(healthy) : Promise.reject(new TypeError('Failed to fetch'));
        }),
      ]);
      await waitFor(() => {
        expect(fine(page)).toBe(true);
      });
      act(() => {
        onlineManager.setOnline(false);
      });
      await wait(STATE_STALE_MS + 1000);
      await waitFor(() => {
        expect([tiles(page), fine(page)]).toEqual([['oneNot read'], false]);
      });
      expect(asked).toBe(2);
    });

    it('reads again what was answered before a sleep in the middle of a round', async () => {
      const { page, asked, answer } = await twice([healthy, healthy], [healthy, healthy]);
      await wait(STATE_STALE_MS + 1000);
      await answer();
      expect(asked).toEqual(['one', 'two', 'one', 'two']);
      vi.setSystemTime(Date.now() + 8 * 60 * 60_000);
      await answer();
      await waitFor(() => {
        expect(asked).toEqual(['one', 'two', 'one', 'two', 'one']);
      });
      expect([tiles(page), fine(page)]).toEqual([['one…', 'twohealthy'], false]);
    });

    it('asks nothing more of a round that a sleep cut in two', async () => {
      const { asked, answer } = await twice([healthy, healthy, healthy], [healthy, healthy, healthy]);
      await wait(STATE_STALE_MS + 1000);
      await answer();
      expect(asked.slice(3)).toEqual(['one', 'two']);
      vi.setSystemTime(Date.now() + 8 * 60 * 60_000);
      await answer();
      // The first again, in a new round, and not the third in the old one.
      await waitFor(() => {
        expect(asked.slice(3)).toEqual(['one', 'two', 'one']);
      });
    });

    it('is not read while the tab is hidden, and shows nothing old once it is seen again', async () => {
      const { page, asked, answer } = await twice();
      await see('hidden');
      await wait(2 * STATE_STALE_MS + 1000);
      expect(asked).toEqual(['one', 'two']);
      await see('visible');
      expect(asked).toEqual(['one', 'two', 'one']);
      expect([tiles(page), fine(page)]).toEqual([['one…', 'two…'], false]);
      await answer();
      await answer();
      await waitFor(() => {
        expect(tiles(page)).toEqual(after);
      });
    });

    it('shows nothing old where the computer slept with the tab in sight', async () => {
      const { page, asked } = await twice();
      // Asleep, the clock goes on and the timers do not.
      vi.setSystemTime(Date.now() + 8 * 60 * 60_000);
      await wait(STATE_STALE_MS + 1000);
      expect(asked).toEqual(['one', 'two', 'one']);
      expect([tiles(page), fine(page)]).toEqual([['one…', 'two…'], false]);
    });

    it('is not read again for a tab hidden a moment', async () => {
      const { page, asked } = await twice();
      await see('hidden');
      await wait(60_000);
      await see('visible');
      expect(asked).toEqual(['one', 'two']);
      expect([tiles(page), fine(page)]).toEqual([before, true]);
    });

    it('is not read again once it is closed', async () => {
      const { asked } = await twice();
      await act(() => app.router.navigate('/c/prod/group/favourites'));
      await wait(STATE_STALE_MS + 1000);
      expect(asked).toEqual(['one', 'two']);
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
