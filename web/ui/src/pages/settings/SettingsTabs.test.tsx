// @vitest-environment jsdom
import { fireEvent, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { resetKeyboardStack } from '../../keyboard/stack';
import { mountApp, stubFetch } from '../../testing/harness';

/**
 * The tabs of Settings and their addresses: the two that had another name still
 * lead somewhere, with the chosen cluster and the way back, and a screen has one
 * update button.
 */
const shown = vi.fn();
beforeEach(() => {
  shown.mockClear();
  // jsdom lays nothing out and has no scrollIntoView.
  Element.prototype.scrollIntoView = function scrolled(this: Element): void {
    shown(this.getAttribute('data-settings'));
  };
});
afterEach(() => {
  Reflect.deleteProperty(Element.prototype, 'scrollIntoView');
  vi.unstubAllGlobals();
  resetKeyboardStack();
});

const ORIGIN = { from: { path: '/c/prod/pods?q=web', key: 'k1', scroll: 0 } };

function serve(keeps = true): void {
  stubFetch({
    '/api/session': { body: { identity: 'alice', idleExpiresAt: '2999-01-01T00:00:00Z', absoluteExpiresAt: '2999-01-01T00:00:00Z' } },
    '/api/capabilities': {
      body: { mode: 'desktop', replicated: false, preferences: keeps, persistence: { state: 'ok' }, session: 'server', clusters: 'in-app', nodeShell: false, install: true },
    },
    '/api/clusters': { body: { state: 'ok', items: [{ name: 'prod', label: 'prod', state: 'ok' }] } },
    '/api/preferences': { body: { columns: { kinds: { pods: { cells: [{ column: 'Age', order: 0, visible: false }] } } } } },
    '/api/settings': {
      body: {
        general: { archiveEnabled: false, captureLogs: false, retentionDays: 7 },
        retentionChoices: [{ days: 7, label: '7 days' }],
        archive: { state: 'empty' },
        nodeShell: { enabled: false, available: false },
        info: {
          statePersistent: true,
          version: 'kubetower 0.1.2',
          update: {
            state: 'newer',
            latest: '0.1.3',
            checking: false,
            install: { supported: true, enabled: false, phase: 'idle', ends: { terminals: 0, forwards: 0 } },
          },
        },
      },
    },
  });
}

const updateButtons = (): number => document.querySelectorAll('[data-update-download]').length;
const tabs = (): string[] => [...document.querySelectorAll('nav[aria-label="Settings sections"] a')].map((one) => one.textContent);

describe('an old address of Settings', () => {
  for (const [old, now, hash] of [
    ['infos', 'about', ''],
    ['columns', 'general', '#columns'],
    ['nothing-of-the-kind', 'general', ''],
  ] as const) {
    it(`/settings/${old} leads to ${now}${hash}, with the chosen cluster`, async () => {
      serve();
      const { router } = mountApp(`/settings/${old}?cluster=prod`);
      await waitFor(() => {
        expect(router.state.location.pathname).toBe(`/settings/${now}`);
      });
      expect(router.state.location.search).toBe('?cluster=prod');
      expect(router.state.location.hash).toBe(hash);
      await waitFor(() => {
        expect(document.querySelector(now === 'about' ? '[data-about]' : '[data-columns-kind="pods"]')).not.toBeNull();
      });
    });

    it(`/settings/${old} keeps the way back`, async () => {
      serve();
      const { router } = mountApp('/settings/audit');
      await router.navigate(`/settings/${old}`, { state: ORIGIN });
      await waitFor(() => {
        expect(router.state.location.pathname).toBe(`/settings/${now}`);
      });
      expect(router.state.location.state).toEqual(ORIGIN);
      await waitFor(() => {
        expect(document.querySelector('[data-settings-back="/c/prod/pods?q=web"]')).not.toBeNull();
      });
      // The old address is not in the history: Back does not come to it again.
      await router.navigate(-1);
      await waitFor(() => {
        expect(router.state.location.pathname).toBe('/settings/audit');
      });
    });
  }

  it('brings the columns on the screen, and General does not without it', async () => {
    serve();
    const { router } = mountApp('/settings/general');
    await waitFor(() => {
      expect(document.querySelector('[data-columns-kind="pods"]')).not.toBeNull();
    });
    expect(shown).not.toHaveBeenCalledWith('columns');
    await router.navigate('/settings/columns');
    await waitFor(() => {
      expect(shown).toHaveBeenCalledWith('columns');
    });
  });

  it('brings the columns on the screen again once they are read, and then leaves them', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      serve();
      const answer = globalThis.fetch;
      let read: () => void = () => undefined;
      const hold = (): Promise<void> =>
        new Promise<void>((done) => {
          read = done;
        });
      let held = hold();
      let reads = 0;
      vi.stubGlobal('fetch', async (input: string, init?: RequestInit) => {
        if (String(input).startsWith('/api/preferences')) {
          reads += 1;
          await held;
        }
        return answer(input, init);
      });
      mountApp('/settings/columns');
      await waitFor(() => {
        expect(shown).toHaveBeenCalledWith('columns');
      });
      expect(document.querySelector('[data-columns-kind="pods"]')).toBeNull();
      shown.mockClear();
      read();
      await waitFor(() => {
        expect(document.querySelector('[data-columns-kind="pods"]')).not.toBeNull();
        expect(shown).toHaveBeenCalledWith('columns');
      });
      // All is read. A later read, as when the window takes the focus again, does not move the page.
      await vi.advanceTimersByTimeAsync(60_000);
      shown.mockClear();
      const before = reads;
      held = hold();
      window.dispatchEvent(new Event('visibilitychange'));
      await waitFor(() => {
        expect(reads).toBeGreaterThan(before);
      });
      await vi.advanceTimersByTimeAsync(1_000);
      read();
      await vi.advanceTimersByTimeAsync(1_000);
      expect(shown).not.toHaveBeenCalled();
    } finally {
      vi.useRealTimers();
    }
  });
});

describe('the tabs', () => {
  it('are General, Clusters, Audit and About where there is no extra, in this order', async () => {
    serve();
    mountApp('/settings/general');
    await waitFor(() => {
      expect(tabs()).toEqual(['General', 'Clusters', 'Audit', 'About']);
    });
  });

  it('draw one update button: the banner has it, and on About the update line', async () => {
    serve();
    mountApp('/settings/general');
    await waitFor(() => {
      expect(updateButtons()).toBe(1);
    });
    expect(document.querySelector('[data-update-banner] [data-update-download]')).not.toBeNull();
    fireEvent.click(document.querySelector('nav[aria-label="Settings sections"] a[href^="/settings/about"]') as Element);
    await waitFor(() => {
      expect(document.querySelector('[data-about] [data-update-download]')).not.toBeNull();
    });
    expect(updateButtons()).toBe(1);
    expect(document.querySelector('[data-update-banner]')).toBeNull();
  });
});
