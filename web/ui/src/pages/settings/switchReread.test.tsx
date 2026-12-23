import { act, fireEvent, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { resetKeyboardStack } from '../../keyboard/stack';
import { mountApp } from '../../testing/harness';

/**
 * One press can bring back every choice the console's extras file holds: each
 * switch reads again the extensions, the Applications switch and the menus, of
 * every cluster, with no reload.
 */

afterEach(() => {
  vi.unstubAllGlobals();
  resetKeyboardStack();
  window.localStorage.clear();
});

/** A console whose first write, whatever it is, turns everything on. */
function serve(): { sent: string[]; read: string[] } {
  const served = { sent: [] as string[], read: [] as string[] };
  let on = false;
  vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
    const raw = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
    const path = decodeURIComponent(raw.split('?')[0] ?? raw);
    const json = (status: number, body: unknown) =>
      Promise.resolve(
        new Response(JSON.stringify(body), {
          status,
          headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' },
        }),
      );
    if (init?.method === 'PUT') {
      served.sent.push(path);
      on = true;
      return path.endsWith('/settings/apps') ? json(200, { enabled: on, writable: true }) : Promise.resolve(new Response(null, { status: 204 }));
    }
    served.read.push(path);
    if (path.endsWith('/extensions/suggestions')) {
      return json(200, on ? { state: 'empty', items: [] } : { state: 'ok', items: [{ key: 'redis', label: 'Redis', evidence: '2 Services' }] });
    }
    if (path.endsWith('/extensions')) {
      const row = (key: string) => ({ key, label: key, enabled: on, pinned: false, writable: true, settings: [] });
      return json(200, { state: 'ok', items: [row('redis'), row('helm')], truncated: false });
    }
    if (path.endsWith('/settings/apps')) return json(200, { enabled: on, writable: true });
    if (path.endsWith('/nav')) return json(200, { state: 'ok', data: { groups: [] } });
    const reads: Record<string, unknown> = {
      '/api/session': { identity: 'alice', idleExpiresAt: '2999-01-01T00:00:00Z', absoluteExpiresAt: '2999-01-01T00:00:00Z' },
      '/api/settings': {
        general: {},
        archive: { state: 'absent', reason: { code: 'not_installed', message: 'no archive' } },
        nodeShell: { enabled: false, available: false },
        info: { statePath: '/state', statePersistent: true, kubeconfigFiles: [], listenAddress: '127.0.0.1:5823', withoutPassword: true, version: 'kubetower test', development: false },
      },
      '/api/clusters': {
        state: 'ok',
        items: ['prod', 'staging'].map((name) => ({ name, label: name, state: 'ok' })),
      },
      '/api/capabilities': {
        mode: 'desktop',
        localShell: true,
        podExec: true,
        nodeShell: true,
        assistant: false,
        portForward: true,
        preferences: true,
        replicated: false,
        readOnly: { writesRefused: false, detailWritesRefused: false },
      },
    };
    const read = reads[path];
    return read === undefined ? json(404, { status: 404, title: 'Not Found', code: 'not_found', detail: `no stub for ${path}` }) : json(200, read);
  });
  return served;
}

const EXTRAS = '/settings/extra?cluster=';
const GENERAL = '/settings/general?cluster=';
const extra = (key: string): Element | null => document.querySelector(`[data-extra="${key}"] [role="switch"]`);
const apps = (): Element | null => document.querySelector('[data-settings="applications"] [role="switch"]');

async function reads(what: () => Element | null, checked: boolean): Promise<Element> {
  await waitFor(() => {
    expect(what()?.getAttribute('aria-checked')).toBe(String(checked));
  });
  return what() as Element;
}

describe('a press on one switch', () => {
  it('on Applications, draws the extras as the console keeps them', async () => {
    const served = serve();
    const { router } = mountApp(`${EXTRAS}prod`);
    await reads(() => extra('redis'), false);
    await act(() => router.navigate(`${GENERAL}prod`));
    fireEvent.click(await reads(apps, false));
    await reads(apps, true);
    await act(() => router.navigate(`${EXTRAS}prod`));
    await reads(() => extra('redis'), true);
    await reads(() => extra('helm'), true);
    expect(served.sent).toEqual(['/api/c/prod/settings/apps']);
  });

  it('on an extra, draws the Applications switch as the console keeps it', async () => {
    const served = serve();
    const { router } = mountApp(`${GENERAL}prod`);
    await reads(apps, false);
    await act(() => router.navigate(`${EXTRAS}prod`));
    fireEvent.click(await reads(() => extra('redis'), false));
    await reads(() => extra('helm'), true);
    await act(() => router.navigate(`${GENERAL}prod`));
    await reads(apps, true);
    expect(served.sent).toEqual(['/api/c/prod/extensions/redis']);
  });

  it('on one cluster, draws the switches and the menu of another already visited', async () => {
    const served = serve();
    const { router } = mountApp('/c/staging');
    const menus = (): number => served.read.filter((path) => path === '/api/c/staging/nav').length;
    await waitFor(() => {
      expect(menus()).toBeGreaterThan(0);
    });
    await act(() => router.navigate(`${EXTRAS}staging`));
    await reads(() => extra('redis'), false);
    await act(() => router.navigate(`${GENERAL}staging`));
    await reads(apps, false);
    await act(() => router.navigate(`${EXTRAS}prod`));
    fireEvent.click(await reads(() => extra('redis'), false));
    await reads(() => extra('redis'), true);
    const before = menus();
    await act(() => router.navigate(`${EXTRAS}staging`));
    await reads(() => extra('redis'), true);
    await act(() => router.navigate(`${GENERAL}staging`));
    await reads(apps, true);
    await act(() => router.navigate('/c/staging'));
    await waitFor(() => {
      expect(menus()).toBeGreaterThan(before);
    });
  });

  it('on a suggestion, draws the Applications switch as the console keeps it', async () => {
    const served = serve();
    const { router } = mountApp(`${GENERAL}prod`);
    await reads(apps, false);
    await act(() => router.navigate('/c/prod'));
    await waitFor(() => {
      expect(document.querySelector('[data-suggestion-on]')).not.toBeNull();
    });
    fireEvent.click(document.querySelector('[data-suggestion-on]') as Element);
    await waitFor(() => {
      expect(served.sent).toEqual(['/api/c/prod/extensions/redis']);
    });
    await act(() => router.navigate(`${GENERAL}prod`));
    await reads(apps, true);
  });
});
