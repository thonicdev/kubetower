import { waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { resetKeyboardStack } from '../keyboard/stack';
import { mountApp, stubFetch } from '../testing/harness';

afterEach(() => {
  vi.unstubAllGlobals();
  resetKeyboardStack();
});

const session = {
  body: { identity: 'operator', absoluteExpiresAt: '2999-01-01T00:00:00Z', idleExpiresAt: '2999-01-01T00:00:00Z' },
};

const FILE = '/home/user/.kube/config';

const CASES = [
  { body: { state: 'empty', items: [], reason: { code: 'no_kubeconfig', message: 'm', detail: FILE } }, title: 'No kubeconfig', state: 'empty' },
  { body: { state: 'empty', items: [], reason: { code: 'empty_scope', message: 'm', detail: FILE } }, title: 'No context', state: 'empty' },
  { body: { state: 'unreadable', reason: { code: 'undecodable', message: 'm', detail: FILE } }, title: 'Kubeconfig not readable', state: 'unreadable' },
];

function serve(body: object): void {
  stubFetch({
    '/api/session': session,
    '/api/clusters': { body },
    '/api/capabilities': { body: { mode: 'desktop', localShell: false } },
    '/api/settings': {
      body: {
        general: {},
        archive: { state: 'absent', reason: { code: 'not_installed', message: 'no archive' } },
        nodeShell: { enabled: false, available: false },
        info: { statePath: '/state', statePersistent: true, kubeconfigFiles: [], listenAddress: '127.0.0.1:5823', withoutPassword: true, version: 'kubetower test', development: false },
      },
    },
    '/api/preferences': { body: { rail: { barCount: 1, activeBar: 1, bars: [[]], hidden: [] } } },
    '/api/kubeconfig/contexts': { body: { state: 'empty', items: [] } },
  });
}

describe('a console with no cluster says which of three facts it is', () => {
  it.each(CASES)('$title, with its file, on the page and on the rail', async ({ body, title, state }) => {
    serve(body);
    mountApp('/');
    await waitFor(() => {
      expect(document.querySelector('#page [data-no-clusters]')).not.toBeNull();
    });
    const notice = document.querySelector<HTMLElement>('#page [data-no-clusters]');
    // The line and the path, and nothing else.
    expect([...(notice?.querySelectorAll('p') ?? [])].map((p) => p.textContent)).toEqual([title, FILE]);
    expect(notice?.dataset['state']).toBe(state);
    const mark = document.querySelector('#rail [role="status"]');
    expect(mark?.getAttribute('aria-label')).toBe(title);
    expect(mark?.getAttribute('title')).toBe(`${title}\n${FILE}`);
  });

  it.each(CASES)('$title in Settings, and no failed read', async ({ body, title }) => {
    serve(body);
    mountApp('/settings/clusters');
    await waitFor(() => {
      expect(document.querySelector('[data-kubeconfig-none]')).not.toBeNull();
    });
    expect(document.querySelector('[data-kubeconfig-none]')?.textContent).toBe(title + FILE);
    expect(document.querySelector('[data-unread]')).toBeNull();
  });
});
