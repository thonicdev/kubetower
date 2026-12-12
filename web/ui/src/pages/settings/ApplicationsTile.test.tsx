import { act, fireEvent, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { resetKeyboardStack } from '../../keyboard/stack';
import { mountApp } from '../../testing/harness';

/**
 * Settings › General's Applications tile: the switch of the cluster Settings
 * is about, off until turned on; pressing it writes once and the cluster's
 * menu is read again.
 */

afterEach(() => {
  vi.unstubAllGlobals();
  resetKeyboardStack();
});

const SESSION = { identity: 'alice', idleExpiresAt: '2999-01-01T00:00:00Z', absoluteExpiresAt: '2999-01-01T00:00:00Z' };
const SETTINGS = {
  general: {},
  archive: { state: 'absent', reason: { code: 'not_installed', message: 'no archive' } },
  nodeShell: { enabled: false, available: false },
  info: { statePath: '/state', statePersistent: true, kubeconfigFiles: [], listenAddress: '127.0.0.1:5823', withoutPassword: true, version: 'kubetower test', development: false },
};

interface Served {
  /** Every PUT body, in order. */
  sent: { enabled: boolean }[];
  /** Every path read, in order. */
  read: string[];
}

/** Answers the page's reads with the switch at `enabled`, kept by its write. */
function serve(enabled: boolean, writable = true): Served {
  const served: Served = { sent: [], read: [] };
  let on = enabled;
  vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
    const raw = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
    const path = decodeURIComponent(raw.split('?')[0] ?? raw);
    const json = (status: number, body: unknown) =>
      Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' } }));
    if (path === '/api/c/prod/settings/apps' && init?.method === 'PUT') {
      const body = JSON.parse(String(init.body)) as { enabled: boolean };
      served.sent.push(body);
      on = body.enabled;
      return json(200, { enabled: on, writable });
    }
    served.read.push(path);
    if (path === '/api/c/prod/settings/apps') return json(200, { enabled: on, writable });
    const reads: Record<string, unknown> = {
      '/api/session': SESSION,
      '/api/settings': SETTINGS,
      '/api/clusters': { state: 'ok', items: [{ name: 'prod', label: 'prod', state: 'ok' }] },
      '/api/c/prod/nav': { state: 'ok', data: { groups: [] } },
      '/api/c/prod/extensions': { state: 'empty', items: [] },
    };
    const read = reads[path];
    return read === undefined ? json(404, { status: 404, title: 'Not Found', code: 'not_found', detail: `no stub for ${path}` }) : json(200, read);
  });
  return served;
}

function tile(): HTMLElement | null {
  return document.querySelector<HTMLElement>('[data-settings="applications"]');
}

function theSwitch(): HTMLElement {
  const found = tile()?.querySelector<HTMLElement>('[role="switch"]');
  if (found === null || found === undefined) throw new Error('no switch');
  return found;
}

async function drawn(): Promise<HTMLElement> {
  await waitFor(() => {
    expect(tile()).not.toBeNull();
  });
  return tile() as HTMLElement;
}

describe('the Applications tile', () => {
  it('is drawn off on a cluster that never chose, labelled Applications, with no sentence', async () => {
    serve(false);
    mountApp('/settings/general?cluster=prod');

    const card = await drawn();
    expect(card.getAttribute('data-applications-cluster')).toBe('prod');
    expect(card.getAttribute('data-on')).toBe('false');
    expect(theSwitch().getAttribute('aria-checked')).toBe('false');
    expect(theSwitch().getAttribute('aria-label')).toBe('Applications');
    expect(card.querySelector('[data-applications-state]')?.textContent).toBe('Off');
    expect(card.querySelector('p')).toBeNull();
  });

  it('is drawn on where it was turned on', async () => {
    serve(true);
    mountApp('/settings/general?cluster=prod');

    const card = await drawn();
    expect(card.getAttribute('data-on')).toBe('true');
    expect(theSwitch().getAttribute('aria-checked')).toBe('true');
    expect(card.querySelector('[data-applications-state]')?.textContent).toBe('On');
  });

  it('turns it on with one write, and the menu is read again on its next load', async () => {
    const served = serve(false);
    const { router } = mountApp('/c/prod');
    await waitFor(() => {
      expect(served.read).toContain('/api/c/prod/nav');
    });
    await act(() => router.navigate('/settings/general?cluster=prod'));
    await drawn();
    const menuReadsBefore = served.read.filter((path) => path === '/api/c/prod/nav').length;

    fireEvent.click(theSwitch());

    await waitFor(() => {
      expect(theSwitch().getAttribute('aria-checked')).toBe('true');
    });
    expect(served.sent).toEqual([{ enabled: true }]);
    await act(() => router.navigate('/c/prod'));
    await waitFor(() => {
      expect(served.read.filter((path) => path === '/api/c/prod/nav').length).toBeGreaterThan(menuReadsBefore);
    });
  });

  it('is disabled where the console keeps no choice', async () => {
    serve(false, false);
    mountApp('/settings/general?cluster=prod');
    await drawn();
    expect(theSwitch().hasAttribute('disabled')).toBe(true);
  });
});
