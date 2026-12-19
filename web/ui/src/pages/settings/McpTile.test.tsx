import { fireEvent, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { resetKeyboardStack } from '../../keyboard/stack';
import { mountApp } from '../../testing/harness';
import { releaseOf } from './McpTile';

/**
 * Settings › General's MCP tile: drawn where the console has the switch, off
 * until turned on, and absent where it has none.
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

interface Reply {
  status: number;
  body: unknown;
}

/** Answers the page's reads; `mcp` is GET /api/settings/mcp, `onPut` its write. */
function serve(mcp: Reply, onPut?: (body: { enabled: boolean }) => Reply): unknown[] {
  const sent: unknown[] = [];
  vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
    const raw = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
    const path = decodeURIComponent(raw.split('?')[0] ?? raw);
    const json = (status: number, body: unknown) =>
      Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' } }));
    if (path === '/api/settings/mcp' && init?.method === 'PUT') {
      const body = JSON.parse(String(init.body)) as { enabled: boolean };
      sent.push(body);
      const reply = onPut?.(body) ?? { status: 500, body: {} };
      // What the console kept is what it answers next.
      if (reply.status === 200) mcp = reply;
      return json(reply.status, reply.body);
    }
    if (path === '/api/settings/mcp') return json(mcp.status, mcp.body);
    const reads: Record<string, unknown> = {
      '/api/session': SESSION,
      '/api/settings': SETTINGS,
      '/api/clusters': { state: 'ok', items: [{ name: 'prod', label: 'prod', state: 'ok' }] },
    };
    const read = reads[path];
    return read === undefined ? json(404, { status: 404, title: 'Not Found', detail: `no stub for ${path}` }) : json(200, read);
  });
  return sent;
}

function tile(): HTMLElement | null {
  return document.querySelector<HTMLElement>('[data-settings="mcp"]');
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

describe('the MCP tile', () => {
  it('is drawn off on the desktop, with no sentence under it', async () => {
    serve({ status: 200, body: { available: true, enabled: false } });
    mountApp('/settings/general?cluster=prod');

    const card = await drawn();
    expect(card.getAttribute('data-on')).toBe('false');
    expect(theSwitch().getAttribute('aria-checked')).toBe('false');
    expect(card.querySelector('[data-mcp-state]')?.textContent).toBe('Off');
    expect(card.querySelector('p')).toBeNull();
    // Read-only, with the one write it makes named: proposals, kept for review.
    const pills = [...card.querySelectorAll('[data-pill]')].map((pill) => pill.textContent);
    expect(pills).toContain('read-only');
    expect(pills).toContain('proposals');
  });

  it('links to the guide of main on a development build', async () => {
    serve({ status: 200, body: { available: true, enabled: false } });
    const before = SETTINGS.info;
    SETTINGS.info = { ...before, repositoryUrl: 'https://github.com/thonicdev/kubetower/' } as typeof SETTINGS.info;
    try {
      mountApp('/settings/general?cluster=prod');
      await waitFor(() => {
        expect(tile()?.querySelector('[data-mcp-guide]')?.getAttribute('href')).toBe('https://github.com/thonicdev/kubetower/blob/main/docs/MCP.md');
      });
      expect(tile()?.querySelector('[data-mcp-guide]')?.getAttribute('target')).toBe('_blank');
    } finally {
      SETTINGS.info = before;
    }
  });

  it('links to the guide of the release it runs', async () => {
    serve({ status: 200, body: { available: true, enabled: false } });
    const before = SETTINGS.info;
    SETTINGS.info = {
      ...before,
      version: 'kubetower 0.6.0 (abc123, built 2026-12-08, go1.27.4 linux/amd64)',
      repositoryUrl: 'https://github.com/thonicdev/kubetower',
    } as typeof SETTINGS.info;
    try {
      mountApp('/settings/general?cluster=prod');
      await waitFor(() => {
        expect(tile()?.querySelector('[data-mcp-guide]')?.getAttribute('href')).toBe('https://github.com/thonicdev/kubetower/blob/0.6.0/docs/MCP.md');
      });
    } finally {
      SETTINGS.info = before;
    }
  });

  it.each([
    ['kubetower 0.6.0 (abc123, built 2026-12-08)', '0.6.0'],
    ['kubetower 0.7.0-rc.1', '0.7.0-rc.1'],
    ['kubetower dev (abc123, built unknown)', undefined],
    ['kubetower test', undefined],
    [undefined, undefined],
  ])('reads the release of %s', (version, want) => {
    expect(releaseOf(version)).toBe(want);
  });

  it('turns it on, and draws what the console kept', async () => {
    const sent = serve({ status: 200, body: { available: true, enabled: false } }, (body) => ({
      status: 200,
      body: { available: true, enabled: body.enabled },
    }));
    mountApp('/settings/general?cluster=prod');

    await drawn();
    fireEvent.click(theSwitch());
    await waitFor(() => {
      expect(theSwitch().getAttribute('aria-checked')).toBe('true');
    });
    expect(sent).toEqual([{ enabled: true }]);
    expect(tile()?.querySelector('[data-mcp-state]')?.textContent).toBe('On');
  });

  it('says a refused write in the console words, and stays off', async () => {
    serve({ status: 200, body: { available: true, enabled: false } }, () => ({
      status: 500,
      body: { status: 500, title: 'Not saved', code: 'not_saved', detail: 'the state directory is read-only' },
    }));
    mountApp('/settings/general?cluster=prod');

    await drawn();
    fireEvent.click(theSwitch());
    await waitFor(() => {
      expect(tile()?.querySelector('[role="alert"]')?.textContent).toContain('read-only');
    });
    expect(theSwitch().getAttribute('aria-checked')).toBe('false');
  });

  it('is not drawn where the console has no switch', async () => {
    serve({ status: 200, body: { available: false, enabled: false } });
    mountApp('/settings/general?cluster=prod');

    await waitFor(() => {
      expect(document.querySelector('[data-settings="monitoring"]')).not.toBeNull();
    });
    expect(tile()).toBeNull();
  });

  it('is not drawn where the route is absent', async () => {
    serve({ status: 404, body: { status: 404, title: 'Not Found' } });
    mountApp('/settings/general?cluster=prod');

    await waitFor(() => {
      expect(document.querySelector('[data-settings="monitoring"]')).not.toBeNull();
    });
    expect(tile()).toBeNull();
  });
});
