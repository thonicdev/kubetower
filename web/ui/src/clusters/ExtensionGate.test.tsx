import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

afterEach(() => {
  vi.unstubAllGlobals();
});

import { queryKeys, type ExtensionInfo } from '../api';
import { ShellProvider } from '../shell/ShellContext';
import { ExtensionGate, extensionKeyOf } from './ExtensionGate';

function draw(address: string, items: ExtensionInfo[]) {
  const client = new QueryClient();
  client.setQueryData(queryKeys.extensions('prod'), { state: 'ok', items });
  return render(
    <QueryClientProvider client={client}>
      <ShellProvider extensions={[{ key: 'argocd', nav: { label: 'Delivery', path: 'x/argocd' }, routes: [] }]}>
        <MemoryRouter initialEntries={[address]}>
          <Routes>
            <Route path="/c/:cluster" element={<ExtensionGate cluster="prod" />}>
              <Route path="x/argocd" element={<p>the page</p>} />
              <Route path="pods" element={<p>pods</p>} />
            </Route>
          </Routes>
        </MemoryRouter>
      </ShellProvider>
    </QueryClientProvider>,
  );
}
const row = (over: Partial<ExtensionInfo>): ExtensionInfo => ({
  key: 'argocd', label: 'Delivery Center', enabled: true, pinned: false, writable: true, settings: [], ...over,
});

describe('an extension page on a cluster where it cannot run', () => {
  it('answers the state, absent where what it requires is not served, and not the page', () => {
    draw('/c/prod/x/argocd', [row({ unavailable: { code: 'not_served', reason: 'applications.argoproj.io is not served on this cluster.' } })]);
    const notice = document.querySelector('[data-extension-unavailable="not_served"] [data-state]');
    expect(notice?.getAttribute('data-state')).toBe('absent');
    expect(screen.getByText('applications.argoproj.io is not served on this cluster.')).toBeTruthy();
    expect(screen.queryByText('the page')).toBeNull();
  });

  it('answers forbidden where the person may not use it', () => {
    draw('/c/prod/x/argocd', [row({ unavailable: { code: 'permission', reason: 'You may not use Delivery Center on this cluster.' } })]);
    expect(document.querySelector('[data-extension-unavailable="permission"] [data-state]')?.getAttribute('data-state')).toBe('forbidden');
  });

  it('draws the page where it can run, and every other page untouched', () => {
    draw('/c/prod/x/argocd', [row({})]);
    expect(screen.getByText('the page')).toBeTruthy();
    draw('/c/prod/pods', [row({ unavailable: { code: 'not_served', reason: 'x' } })]);
    expect(screen.getByText('pods')).toBeTruthy();
  });

  it('waits for the listing before drawing an extension page, and lets the page answer when it fails', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let fail: (reason: unknown) => void = () => undefined;
    vi.stubGlobal(
      'fetch',
      () =>
        new Promise<never>((_, reject) => {
          fail = reject;
        }),
    );
    render(
      <QueryClientProvider client={client}>
        <ShellProvider extensions={[{ key: 'argocd', nav: { label: 'Delivery', path: 'x/argocd' }, routes: [] }]}>
          <MemoryRouter initialEntries={['/c/prod/x/argocd']}>
            <Routes>
              <Route path="/c/:cluster" element={<ExtensionGate cluster="prod" />}>
                <Route path="x/argocd" element={<p>the page</p>} />
              </Route>
            </Routes>
          </MemoryRouter>
        </ShellProvider>
      </QueryClientProvider>,
    );
    expect(screen.queryByText('the page')).toBeNull();
    fail(new Error('the listing failed'));
    expect(await screen.findByText('the page')).toBeTruthy();
  });

  it('reads the key from the address', () => {
    expect(extensionKeyOf('/c/prod/x/argocd/apps/one')).toBe('argocd');
    expect(extensionKeyOf('/c/prod/pods')).toBeUndefined();
  });
});
