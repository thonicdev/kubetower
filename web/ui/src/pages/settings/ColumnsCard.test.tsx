import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { resetKeyboardStack } from '../../keyboard/stack';
import { mountApp, stubFetch, type MountedApp, type StubReply } from '../../testing/harness';

afterEach(() => {
  vi.unstubAllGlobals();
  resetKeyboardStack();
  localStorage.clear();
});

const session = {
  body: { identity: 'alice', idleExpiresAt: '2999-01-01T00:00:00Z', absoluteExpiresAt: '2999-01-01T00:00:00Z' },
};

function capabilities(preferences: boolean): StubReply {
  return {
    body: {
      mode: preferences ? 'desktop' : 'shared',
      localShell: false,
      podExec: true,
      nodeShell: false,
      assistant: false,
      portForward: false,
      preferences,
      replicated: false,
      readOnly: { writesRefused: false, detailWritesRefused: false },
    },
  };
}

const preferences = {
  rail: { barCount: 1, activeBar: 1, bars: [['prod', 'staging']], hidden: [], nameplates: {} },
  columns: {
    kinds: {
      deployments: {
        cells: [
          { column: 'Image', order: 2, visible: false },
          { column: 'Ready', order: 1, label: 'Up' },
        ],
        fields: [{ render: 'value', path: '.spec.replicas' }],
      },
      pods: { cells: [{ column: 'Age', order: 0, visible: false }] },
    },
  },
};

interface Sent {
  url: string;
  body: unknown;
}

/** The paths every read asked, in order, and the app last mounted. */
let reads: string[] = [];
let app: MountedApp | undefined;

function mounted(keeps = true, routes: Record<string, StubReply> = {}, at = '/settings/general'): Sent[] {
  stubFetch({
    '/api/session': session,
    '/api/capabilities': capabilities(keeps),
    '/api/settings': { body: { general: {}, nodeShell: { enabled: false, available: false }, info: {} } },
    '/api/clusters': {
      body: {
        state: 'ok',
        items: [
          { name: 'prod', label: 'Production', initials: 'P', colour: 'amber', state: 'ok' },
          { name: 'staging', label: 'staging', initials: 'S', colour: 'teal', state: 'ok' },
        ],
      },
    },
    '/api/preferences': { body: preferences },
    '/api/preferences/columns/reset': { status: 204 },
    '/api/preferences/columns/export': { body: { format: 'kubetower.columns/v1', kinds: {} } },
    ...routes,
  });
  const sent: Sent[] = [];
  const stubbed = globalThis.fetch;
  vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url);
    if (init?.method === 'POST' && url.startsWith('/api/preferences/columns/')) sent.push({ url, body: JSON.parse(String(init.body)) });
    if (init?.method === undefined || init.method === 'GET') reads.push(url.split('?')[0] ?? url);
    return stubbed(input, init);
  });
  reads = [];
  app = mountApp(at);
  return sent;
}

function row(kind: string): HTMLElement {
  const found = document.querySelector<HTMLElement>(`[data-columns-kind="${kind}"]`);
  if (found === null) throw new Error(`no row for ${kind}`);
  return found;
}

describe('Settings › General › Columns', () => {
  it('lists every kind with its own columns, one layout for every cluster', async () => {
    mounted();
    await waitFor(() => {
      expect(document.querySelectorAll('[data-columns-kind]')).toHaveLength(2);
    });
    expect(within(row('deployments')).getByText('1 hidden · 1 added · 1 renamed')).toBeTruthy();
    expect(within(row('pods')).getByText('1 hidden')).toBeTruthy();
    expect(document.querySelector('[data-scope]')).toBeNull();
    expect(screen.queryByText(/only$/)).toBeNull();
    // Open leads to the kind's list on the first cluster.
    expect(within(row('pods')).getByRole('link', { name: 'Open' }).getAttribute('href')).toBe('/c/prod/pods');
  });

  it('resets as the list does: the kind forgets its layout', async () => {
    const sent = mounted();
    await waitFor(() => {
      expect(document.querySelectorAll('[data-columns-kind]')).toHaveLength(2);
    });
    fireEvent.click(within(row('deployments')).getByRole('button', { name: 'Reset' }));
    fireEvent.click(within(row('pods')).getByRole('button', { name: 'Reset' }));
    await waitFor(() => {
      expect(sent).toEqual([
        { url: '/api/preferences/columns/reset', body: { kind: 'deployments' } },
        { url: '/api/preferences/columns/reset', body: { kind: 'pods' } },
      ]);
    });
  });

  it('shows what an import changes before it writes, and writes it on Import', async () => {
    const sent = mounted(true, {
      '/api/preferences/columns/import': {
        body: {
          applied: false,
          changes: [
            { kind: 'deployments', what: 'replace' },
            { kind: 'pods', what: 'same' },
            { kind: 'services', what: 'add' },
          ],
        },
      },
    });
    await waitFor(() => {
      expect(document.querySelectorAll('[data-columns-kind]')).toHaveLength(2);
    });
    const picker = document.querySelector<HTMLInputElement>('input[type="file"]');
    const file = new File(['{"format":"kubetower.columns/v1"}'], 'cols.json', { type: 'application/json' });
    fireEvent.change(picker as HTMLInputElement, { target: { files: [file] } });
    const dialog = await screen.findByRole('dialog', { name: 'Import columns' });
    expect(sent).toEqual([{ url: '/api/preferences/columns/import', body: { file: '{"format":"kubetower.columns/v1"}', apply: false } }]);
    const changes = within(dialog).getAllByRole('listitem').map((item) => item.dataset['change']);
    expect(changes).toEqual(['replace', 'same', 'add']);
    // Cancelled, nothing is imported; the file can be given again.
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(sent).toHaveLength(1);
    fireEvent.change(picker as HTMLInputElement, { target: { files: [file] } });
    const again = await screen.findByRole('dialog', { name: 'Import columns' });
    fireEvent.click(within(again).getByRole('button', { name: 'Import 2' }));
    await waitFor(() => {
      expect(sent.at(-1)).toEqual({ url: '/api/preferences/columns/import', body: { file: '{"format":"kubetower.columns/v1"}', apply: true } });
    });
  });

  it('says why a file is refused, and opens no preview', async () => {
    mounted(true, {
      '/api/preferences/columns/import': {
        status: 400,
        contentType: 'application/problem+json',
        body: { status: 400, title: 'Bad Request', code: 'invalid', detail: 'not a column export: format "x"' },
      },
    });
    await waitFor(() => {
      expect(document.querySelectorAll('[data-columns-kind]')).toHaveLength(2);
    });
    const picker = document.querySelector<HTMLInputElement>('input[type="file"]');
    fireEvent.change(picker as HTMLInputElement, { target: { files: [new File(['{}'], 'x.json')] } });
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('says a Reset the console refused', async () => {
    mounted(true, {
      '/api/preferences/columns/reset': {
        status: 500,
        contentType: 'application/problem+json',
        body: { status: 500, title: 'Not saved', code: 'not_saved', detail: 'the columns file could not be written' },
      },
    });
    await waitFor(() => {
      expect(document.querySelectorAll('[data-columns-kind]')).toHaveLength(2);
    });
    fireEvent.click(within(row('deployments')).getByRole('button', { name: 'Reset' }));
    expect(await screen.findByRole('alert')).toBeTruthy();
  });

  it('lists a row height change, and imports a file that changes nothing else', async () => {
    const sent = mounted(true, {
      '/api/preferences/columns/import': {
        body: { applied: false, changes: [{ kind: '', what: 'density' }] },
      },
    });
    await waitFor(() => {
      expect(document.querySelectorAll('[data-columns-kind]')).toHaveLength(2);
    });
    const picker = document.querySelector<HTMLInputElement>('input[type="file"]');
    fireEvent.change(picker as HTMLInputElement, { target: { files: [new File(['{}'], 'd.json')] } });
    const dialog = await screen.findByRole('dialog', { name: 'Import columns' });
    expect(within(dialog).getByText('Row height')).toBeTruthy();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Import 1' }));
    await waitFor(() => {
      expect(sent.at(-1)).toEqual({ url: '/api/preferences/columns/import', body: { file: '{}', apply: true } });
    });
  });

  it('reads the Helm list again after a Reset, so it draws the columns the store now holds', async () => {
    const sent = mounted(
      true,
      {
        '/api/c/prod/nav': { body: { state: 'ok', data: { groups: [] } } },
        '/api/c/prod/extensions': { body: { state: 'empty', items: [] } },
        '/api/c/prod/namespaces': { body: { state: 'ok', items: [{ name: 'default' }] } },
        '/api/c/prod/helm': { body: { state: 'empty', items: [] } },
      },
      '/c/prod/helm',
    );
    const helmReads = (): number => reads.filter((path) => path === '/api/c/prod/helm').length;
    await waitFor(() => {
      expect(helmReads()).toBe(1);
    });
    await app?.router.navigate('/settings/general');
    await waitFor(() => {
      expect(document.querySelectorAll('[data-columns-kind]')).toHaveLength(2);
    });
    fireEvent.click(within(row('deployments')).getByRole('button', { name: 'Reset' }));
    await waitFor(() => {
      expect(sent).toEqual([{ url: '/api/preferences/columns/reset', body: { kind: 'deployments' } }]);
    });
    // Back within the cache's five seconds: only the invalidation reads it again.
    await app?.router.navigate('/c/prod/helm');
    await waitFor(() => {
      expect(helmReads()).toBe(2);
    });
  });

  it('is not drawn where the console keeps no preferences', async () => {
    mounted(false, {
      '/api/settings': { body: { general: {}, archive: { state: 'empty' }, nodeShell: { enabled: false, available: false }, info: {} } },
    });
    await waitFor(() => {
      expect(document.querySelector('[data-archive="empty"]')).not.toBeNull();
    });
    expect(document.querySelector('[data-settings="columns"]')).toBeNull();
    expect(screen.queryByRole('heading', { name: 'Columns' })).toBeNull();
  });
});
