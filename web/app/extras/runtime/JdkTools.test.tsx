import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { Suspense } from 'react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { PodAnswer } from './data';
import JVMTab from './JVMTab';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

/** The buttons that run jcmd, greyed when the container has none. */

const POD = '/x/kind/runtime/pod/shop/billing-0';
const TITLE = 'No JDK tools in this container';

const pod: PodAnswer = {
  cluster: 'kind',
  namespace: 'shop',
  name: 'billing-0',
  phase: 'Running',
  java: true,
  containers: [
    {
      name: 'app',
      image: 'eclipse-temurin:21-jre',
      java: true,
      hints: [{ source: 'image', reason: 'a Java image' }],
      request: null,
      limit: null,
      heap: null,
      risk: null,
      notes: [],
    },
  ],
};

const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

const noJcmd = { code: 'no_jcmd', message: 'There is no jcmd in this image.' };

/** Answers the pod, and Inspect where a test gives it an answer. */
function stub(inspect?: () => Response): string[] {
  const asked: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
      const method = init?.method ?? 'GET';
      asked.push(`${method} ${url}`);
      if (url === POD) return Promise.resolve(json(200, pod));
      if (method === 'POST' && url === `${POD}/app/inspect` && inspect !== undefined) return Promise.resolve(inspect());
      return Promise.resolve(new Response('no stub', { status: 599 }));
    }),
  );
  return asked;
}

function mount(): void {
  const router = createMemoryRouter(
    [
      {
        path: '/c/:cluster/*',
        element: (
          <Suspense>
            <JVMTab cluster="kind" kind="pods" namespace="shop" name="billing-0" />
          </Suspense>
        ),
      },
    ],
    { initialEntries: ['/c/kind/pods'] },
  );
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
}

const jcmdButtons = () => [
  document.querySelector<HTMLButtonElement>('[data-jvm-inspect]'),
  document.querySelector<HTMLButtonElement>('[data-jvm-thread-dump]'),
  document.querySelector<HTMLButtonElement>('[data-jvm-heap-dump]'),
  document.querySelector<HTMLButtonElement>('[data-jvm-histogram-start]'),
  document.querySelector<HTMLButtonElement>('[data-jvm-jfr-record]'),
];

describe('a container with no JDK tools', () => {
  it('asks nothing of the container when the tab opens, and leaves the buttons active', async () => {
    const asked = stub();
    mount();
    await screen.findByRole('button', { name: 'Inspect' });
    await new Promise((r) => setTimeout(r, 50));
    expect(asked.filter((a) => !a.startsWith('GET '))).toEqual([]);
    for (const b of jcmdButtons()) {
      expect(b?.disabled).toBe(false);
      expect(b?.getAttribute('title')).not.toBe(TITLE);
    }
  });

  it('greys every jcmd button with a tooltip and adds no sentence once an action answers no_jcmd; Inspect reads the performance file', async () => {
    const asked = stub(() => json(422, noJcmd));
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Inspect' }));
    const greyed = () => jcmdButtons().slice(1);
    await waitFor(() => expect(greyed().every((b) => b?.disabled === true)).toBe(true));
    for (const b of greyed()) expect(b?.getAttribute('title')).toBe(TITLE);
    const inspectButton = jcmdButtons()[0];
    await waitFor(() => expect(inspectButton?.disabled).toBe(false));
    expect(inspectButton?.getAttribute('title')).toMatch(/performance file.*no attach, no signal/);
    expect(document.body.textContent).not.toMatch(/No JDK tools/);
    expect(asked.filter((a) => a.endsWith('/tools'))).toEqual([]);
    // The memory history reads Prometheus, not jcmd: it is not drawn disabled.
    expect(document.querySelector('[data-jvm-history] button:disabled')).toBeNull();
  });

  it.each([
    ['refused', 403, { code: 'exec_forbidden', message: 'no' }],
    ['failed', 502, { code: 'exec_failed', message: 'boom' }],
  ])('leaves the buttons active when an action is %s: that is not an absence', async (_n, status, body) => {
    const asked = stub(() => json(status, body));
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Inspect' }));
    await waitFor(() => expect(asked).toContain(`POST ${POD}/app/inspect`));
    await new Promise((r) => setTimeout(r, 20));
    for (const b of jcmdButtons()) expect(b?.disabled).toBe(false);
  });
});
