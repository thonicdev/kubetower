import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { ExtraSettingsLink } from './ExtraSettingsLink';
import { originOf } from './settingsOrigin';

describe("the button to an extra's settings", () => {
  it('opens its window on the cluster, carrying the page it was pressed on', () => {
    const router = createMemoryRouter(
      [
        { path: '/c/:cluster/pods', element: <ExtraSettingsLink cluster="a/b" extra="kubecron" label="KubeCron" /> },
        { path: '/settings/extra', element: null },
      ],
      { initialEntries: ['/c/x/pods?pod=shop%2Fapi&tab=kubecron'] },
    );
    render(<RouterProvider router={router} />);
    const link = screen.getByRole('link', { name: 'Settings › Extra › KubeCron' });
    expect(link.getAttribute('href')).toBe('/settings/extra?cluster=a%2Fb&extra=kubecron');
    fireEvent.click(link);
    expect(`${router.state.location.pathname}${router.state.location.search}`).toBe('/settings/extra?cluster=a%2Fb&extra=kubecron');
    expect(originOf(router.state.location)?.path).toBe('/c/x/pods?pod=shop%2Fapi&tab=kubecron');
  });

  describe('for one setting', () => {
    afterEach(() => vi.unstubAllGlobals());

    /** Draws it on a cluster whose listing holds that extra as `item` says; the listing is read when this returns. */
    async function drawn(item: object, setting: object = {}): Promise<HTMLElement> {
      const body = {
        state: 'ok',
        items: [{ key: 'kafka', label: 'Kafka Explorer', enabled: true, pinned: false, writable: true, settings: [{ key: 'messages', label: 'Messages', kind: 'choice', value: false, default: false, perCluster: true, env: 'KT_KAFKA_MESSAGES', ...setting }], ...item }],
      };
      const fetched = vi.fn(() => Promise.resolve(new Response(JSON.stringify(body), { headers: { 'Content-Type': 'application/json' } })));
      vi.stubGlobal('fetch', fetched);
      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const router = createMemoryRouter([{ path: '/', element: <ExtraSettingsLink cluster="demo" extra="kafka" label="Kafka Explorer" setting="messages" /> }]);
      const { container } = render(
        <QueryClientProvider client={client}>
          <RouterProvider router={router} />
        </QueryClientProvider>,
      );
      await waitFor(() => expect(client.getQueryCache().getAll().map((q) => q.state.status)).toEqual(['success']));
      return container;
    }

    it('is a button for who may change it', async () => {
      await drawn({});
      expect((await screen.findByRole('link')).getAttribute('href')).toBe('/settings/extra?cluster=demo&extra=kafka');
    });

    it('names the variable where the deployment sets it, writable or not', async () => {
      for (const writable of [true, false]) {
        const box = await drawn({ writable }, { pinned: true });
        await waitFor(() => expect(box.textContent).toBe('KT_KAFKA_MESSAGES'));
        expect(box.querySelector('a')).toBeNull();
      }
    });

    it('is nothing for who may not change it, or where there is no such setting', async () => {
      expect((await drawn({ writable: false, locked: 'pinned' })).textContent).toBe('');
      expect((await drawn({ settings: [] })).textContent).toBe('');
      expect((await drawn({ key: 'dns' })).textContent).toBe('');
    });
  });
});
