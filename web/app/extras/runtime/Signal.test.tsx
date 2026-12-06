import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { Suspense, type ReactNode } from 'react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { ThreadDumpSection } from './ThreadDump';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const THREADS = '/x/kind/runtime/pod/shop/billing-0/app/threads';
const SAID = 'No attach socket is open in this JVM: opening one sends it SIGQUIT once, which it absorbs.';

const dumped = {
  cluster: 'kind',
  namespace: 'shop',
  pod: 'billing-0',
  container: 'app',
  state: 'dumped',
  pid: 1,
  pidFrom: 'listed',
  total: 0,
  daemon: 0,
  counts: [],
  threads: [],
  deadlocks: [],
  raw: '',
  notes: [],
};

/** Answers the thread dump with confirm_signal until the request carries the word. */
function stub(): string[] {
  const asked: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
      if ((init?.method ?? 'GET') !== 'POST') return Promise.resolve(new Response('no stub', { status: 599 }));
      asked.push(url);
      const json = { headers: { 'Content-Type': 'application/json' } };
      if (url.includes('signal=confirm')) return Promise.resolve(new Response(JSON.stringify(dumped), { status: 200, ...json }));
      return Promise.resolve(new Response(JSON.stringify({ code: 'confirm_signal', message: SAID }), { status: 409, ...json }));
    }),
  );
  return asked;
}

function mount(element: ReactNode): void {
  const router = createMemoryRouter([{ path: '/c/:cluster/*', element: <Suspense>{element}</Suspense> }], {
    initialEntries: ['/c/kind/pods'],
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
}

function section(reach?: { via: 'tools' }): ReactNode {
  return (
    <ThreadDumpSection
      cluster="kind"
      namespace="shop"
      name="billing-0"
      container="app"
      failureTitle={{}}
      noJdk={false}
      onNoJcmd={() => undefined}
      reach={reach}
    />
  );
}

describe('the attach signal', () => {
  it('is sent only after Send SIGQUIT, with the word, and Cancel sends nothing', async () => {
    const asked = stub();
    mount(section());
    fireEvent.click(await screen.findByRole('button', { name: 'Thread dump' }));
    const send = await screen.findByRole('button', { name: 'Send SIGQUIT' });
    expect(send.getAttribute('title')).toBe(SAID);
    // Nothing was dumped yet.
    expect(screen.queryByRole('button', { name: 'Dump again' })).toBeNull();
    expect(asked).toEqual([THREADS]);

    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(document.querySelector('[data-jvm-signal-confirm]')).toBeNull();
    expect(asked).toEqual([THREADS]);

    fireEvent.click(screen.getByRole('button', { name: 'Thread dump' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Send SIGQUIT' }));
    await screen.findByRole('button', { name: 'Dump again' });
    expect(asked).toEqual([THREADS, THREADS, `${THREADS}?signal=confirm`]);
  });

  it('goes through the tool container when the tab says so', async () => {
    const asked = stub();
    mount(section({ via: 'tools' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Thread dump' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Send SIGQUIT' }));
    await screen.findByRole('button', { name: 'Dump again' });
    expect(asked).toEqual([`${THREADS}?via=tools`, `${THREADS}?via=tools&signal=confirm`]);
  });
});
