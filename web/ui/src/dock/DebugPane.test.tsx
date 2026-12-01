import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { StrictMode, useEffect, type ReactNode } from 'react';
import { RouterProvider, createMemoryRouter } from 'react-router';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

import { knownNoShell } from '../debug/noShellMemory';
import { resetLiveHandles } from '../live/handles';
import { stubFetch, type StubRoutes } from '../testing/harness';
import { patientWithALoadedRunner } from '../testing/loadedRunner';
import { Dock } from './Dock';
import { DockProvider, useDock, type DockApi } from './DockContext';
import { terminalChunk } from './TerminalPane';

/**
 * A debug session in the dock (#147): the channel it opens, the refusals it
 * draws by code, a pod shell that found no shell offering Debug, and a reload
 * that must never run it again by itself - each run adds a container to the
 * pod that nothing can remove.
 */

patientWithALoadedRunner();

beforeAll(async () => {
  await terminalChunk.real();
});

const probe: { api: DockApi | null } = { api: null };

function Probe(): ReactNode {
  const api = useDock();
  useEffect(() => {
    probe.api = api;
  }, [api]);
  return null;
}

interface FakeSocket {
  url: string;
  onmessage: ((event: { data: string }) => void) | null;
  onclose: (() => void) | null;
}

const sockets: FakeSocket[] = [];

async function socket(index: number): Promise<FakeSocket> {
  return waitFor(() => {
    const found = sockets[index];
    if (found === undefined) throw new Error(`no socket ${String(index)} yet`);
    return found;
  });
}

function mount(): void {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const router = createMemoryRouter(
    [
      {
        path: '/c/:cluster',
        element: (
          <DockProvider>
            <Probe />
            <Dock />
          </DockProvider>
        ),
      },
    ],
    { initialEntries: ['/c/prod'] },
  );
  render(
    <StrictMode>
      <QueryClientProvider client={client}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </StrictMode>,
  );
}

const POD = '/api/c/prod/r/pods/pay/api-0';
const running = { state: 'running', ready: true, restarts: 0 };

const APP = [
  { name: 'web', image: 'shop/web:1', init: false, status: running },
  { name: 'envoy', image: 'envoyproxy/envoy:v1.31.2', init: false, status: running },
];

function routes(debug: unknown, containers: unknown[] = APP): StubRoutes {
  return {
    '/api/capabilities': {
      body: {
        mode: 'desktop',
        localShell: true,
        podExec: true,
        nodeShell: false,
        assistant: false,
        portForward: true,
        readOnly: { writesRefused: false, detailWritesRefused: false, measured: true },
      },
    },
    [POD]: {
      body: {
        state: 'ok',
        data: {
          kind: 'pods',
          namespace: 'pay',
          name: 'api-0',
          title: 'Pod',
          tabs: [],
          sections: [],
          containers,
          ...(debug === undefined ? {} : { debug }),
        },
      },
    },
    '/api/c/prod/debug/preview': {
      body: {
        token: 'plan-debug-2',
        expiresAt: '2999-01-01T00:00:00Z',
        channel: '/api/c/prod/ws/debug',
        sentence: 'Adds a debug container running busybox:1.36 to pod pay/api-0.',
        facts: { verb: 'debug', count: 1, destructive: true, targets: [{ kind: 'pods', namespace: 'pay', name: 'api-0' }] },
      },
    },
  };
}

/** The plan's dialog, agreed to: the only thing that opens a debug tab. */
async function agree(): Promise<void> {
  const apply = await screen.findByRole('button', { name: 'Apply' });
  expect(screen.getByText('Add a debug container to api-0?')).toBeTruthy();
  fireEvent.click(apply);
}

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  sockets.length = 0;
  sessionStorage.clear();
  vi.stubGlobal(
    'WebSocket',
    class {
      static readonly CONNECTING = 0;
      static readonly OPEN = 1;
      readyState = 0;
      onopen: (() => void) | null = null;
      onmessage: ((event: { data: string }) => void) | null = null;
      onerror: (() => void) | null = null;
      onclose: (() => void) | null = null;
      url: string;
      constructor(url: string) {
        this.url = url;
        sockets.push(this as unknown as FakeSocket);
      }
      send(): void {}
      close(): void {}
    },
  );
  vi.stubGlobal('matchMedia', () => ({
    matches: false,
    media: '',
    addEventListener: () => {},
    removeEventListener: () => {},
    addListener: () => {},
    removeListener: () => {},
    dispatchEvent: () => false,
    onchange: null,
  }));
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe(): void {}
      unobserve(): void {}
      disconnect(): void {}
    },
  );
  stubFetch(routes({ permitted: true }));
});

afterEach(() => {
  probe.api = null;
  resetLiveHandles();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  sessionStorage.clear();
});

function openDebug(target?: string): void {
  act(() => {
    probe.api?.openShell({
      kind: 'debug',
      cluster: 'prod',
      label: 'debug · api-0 · busybox',
      namespace: 'pay',
      name: 'api-0',
      image: 'busybox:1.36',
      token: 'plan-debug-1',
      ...(target === undefined ? {} : { target }),
    });
  });
}

function refuse(on: FakeSocket, code: string, message: string): void {
  act(() => {
    on.onmessage?.({ data: JSON.stringify({ type: 'state', state: 'forbidden', reason: { code, message } }) });
  });
}

describe('a debug session in the dock', () => {
  it('opens on the debug channel with the plan alone', async () => {
    mount();
    openDebug('web');
    const url = new URL((await socket(0)).url);
    expect(url.pathname).toBe('/api/c/prod/ws/debug');
    expect(Object.fromEntries(url.searchParams)).toEqual({ token: 'plan-debug-1' });
    // Its tab wears the bug, not a shell's `❯`.
    expect(screen.getByRole('tab').querySelector('use')?.getAttribute('href')).toBe('#i-debug');
  });

  it.each([
    ['verb_denied', 'not permitted'],
    ['pod_security', 'Refused by Pod Security'],
    ['admission_denied', 'refused by an admission policy'],
    ['not_supported_here', 'no ephemeral containers on this cluster'],
    ['container_not_started', 'debug container did not start'],
    ['timeout', 'debug container not running after 2 min'],
    ['no_such_object', 'pod or container not found'],
    ['no_shell', 'no shell in this image'],
  ])('says %s in a few words, with the server\'s sentence on hover', async (code, word) => {
    mount();
    openDebug();
    refuse(await socket(0), code, `the server's sentence for ${code}`);
    const note = screen.getByText(new RegExp(word));
    expect(note.getAttribute('title')).toBe(`the server's sentence for ${code}`);
  });

  it('draws the sentence whole for a code it has no words for', async () => {
    mount();
    openDebug();
    refuse(await socket(0), 'unclassified', 'the debug container was not added: boom');
    expect(screen.getByText(/the debug container was not added: boom/)).toBeTruthy();
  });

  it('says it was not opened when the socket closes before any answer', async () => {
    // A read-only cluster refuses `ws/debug` with 403 before the upgrade,
    // which a browser reports as a bare close.
    mount();
    openDebug();
    const gone = await socket(0);
    act(() => {
      gone.onclose?.();
    });
    const note = screen.getByText(/not opened/);
    expect(note.getAttribute('title')).toContain('read-only');
  });
});

describe('a pod shell that found no shell', () => {
  function openExec(): void {
    act(() => {
      probe.api?.openShell({
        kind: 'exec', cluster: 'prod', label: 'api-0/web', namespace: 'pay', name: 'api-0', container: 'web', image: 'shop/web:1',
      });
    });
  }

  it('offers Debug on that container, remembers the fact, and Start opens a debug tab', async () => {
    mount();
    openExec();
    refuse(await socket(0), 'no_shell', 'executable file not found in $PATH');
    expect(screen.getByText(/no shell in this image/)).toBeTruthy();
    expect(knownNoShell({ cluster: 'prod', namespace: 'pay', pod: 'api-0', container: 'web', image: 'shop/web:1' })).toBe(true);

    const debug = await screen.findByRole('button', { name: 'Debug' });
    expect(debug).toHaveProperty('disabled', false);
    fireEvent.click(debug);
    const pressed = [...document.querySelectorAll('[data-debug-form] button[aria-pressed="true"]')].map((one) => one.textContent);
    expect(pressed).toEqual(['busybox', 'web']);
    fireEvent.click(screen.getByRole('button', { name: 'Start' }));
    await agree();

    const url = new URL((await socket(1)).url);
    expect(url.pathname).toBe('/api/c/prod/ws/debug');
    expect(Object.fromEntries(url.searchParams)).toEqual({ token: 'plan-debug-2' });
    expect(probe.api?.state.tabs.at(-1)).toMatchObject({ kind: 'debug', target: 'web' });
  });

  it.each([
    ['the container it joined', 'envoy', ['busybox', 'envoy']],
    ['the first app container where it joined none', undefined, ['busybox', 'web']],
  ])('from a debug container\'s own shell, preselects %s, never the debug container', async (_, joined, want) => {
    const debugContainer = {
      name: 'kt-debug-abcde', image: 'gcr.io/distroless/static-debian12:nonroot', init: false, ephemeral: true, status: running,
      ...(joined === undefined ? {} : { target: joined }),
    };
    stubFetch(routes({ permitted: true }, [...APP, debugContainer]));
    mount();
    act(() => {
      probe.api?.openShell({
        kind: 'exec', cluster: 'prod', label: 'api-0/kt-debug-abcde', namespace: 'pay', name: 'api-0',
        container: 'kt-debug-abcde', image: debugContainer.image,
      });
    });
    refuse(await socket(0), 'no_shell', 'executable file not found in $PATH');
    fireEvent.click(await screen.findByRole('button', { name: 'Debug' }));
    const pressed = [...document.querySelectorAll('[data-debug-form] button[aria-pressed="true"]')].map((one) => one.textContent);
    expect(pressed).toEqual(want);
    expect(document.querySelector('[data-debug-form]')?.textContent).not.toContain('kt-debug-abcde');
  });

  it('grays Debug with the reason where the page refuses it', async () => {
    stubFetch(routes({ permitted: false, reason: { code: 'verb_denied', message: 'prod is marked read-only' } }));
    mount();
    openExec();
    refuse(await socket(0), 'no_shell', 'executable file not found in $PATH');
    const debug = await screen.findByRole('button', { name: 'Debug' });
    expect(debug).toHaveProperty('disabled', true);
    expect(debug.getAttribute('title')).toBe('prod is marked read-only');
  });

  it('offers nothing where the page withholds Debug', async () => {
    stubFetch(routes(undefined));
    mount();
    openExec();
    refuse(await socket(0), 'no_shell', 'executable file not found in $PATH');
    await act(async () => {
      await vi.advanceTimersByTimeAsync(200);
    });
    expect(screen.queryByRole('button', { name: 'Debug' })).toBeNull();
  });

  it('does not offer Debug on any other refusal', async () => {
    mount();
    openExec();
    refuse(await socket(0), 'verb_denied', 'prod is marked read-only');
    await act(async () => {
      await vi.advanceTimersByTimeAsync(200);
    });
    expect(screen.queryByRole('button', { name: 'Debug' })).toBeNull();
    // An exec refusal keeps the server's sentence whole, as before.
    expect(screen.getByText(/prod is marked read-only/)).toBeTruthy();
  });
});

describe('a debug tab across a reload', () => {
  function reload(): void {
    cleanup();
    resetLiveHandles();
    probe.api = null;
    mount();
  }

  it('comes back ended and never runs again by itself; only Start again does', async () => {
    mount();
    openDebug('web');
    await socket(0);

    for (let i = 0; i < 3; i++) {
      reload();
      await act(async () => {
        await vi.advanceTimersByTimeAsync(300);
      });
    }
    expect(sockets).toHaveLength(1);
    expect(probe.api?.state.tabs[0]).toMatchObject({ kind: 'debug', live: false, dormant: true, image: 'busybox:1.36', target: 'web' });
    expect(screen.getByText(/ended with the reload/)).toBeTruthy();

    act(() => {
      screen.getByRole('button', { name: 'Start again' }).click();
    });
    await agree();
    const again = new URL((await socket(1)).url);
    expect(again.pathname).toBe('/api/c/prod/ws/debug');
    expect(Object.fromEntries(again.searchParams)).toEqual({ token: 'plan-debug-2' });
    // The new tab replaces the dormant one, which held no plan.
    expect(probe.api?.state.tabs).toHaveLength(1);
    expect(probe.api?.state.tabs[0]).toMatchObject({ kind: 'debug', live: true, target: 'web', token: 'plan-debug-2' });
  });

  it('asks again on the next Start once a preview was refused', async () => {
    let previews = 0;
    const served = globalThis.fetch;
    vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
      const path = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
      if (path.startsWith('/api/c/prod/debug/preview')) {
        previews++;
        if (previews === 1) {
          return Promise.resolve(
            new Response(JSON.stringify({ status: 403, title: 'Forbidden', code: 'forbidden', detail: 'not allowed here' }), {
              status: 403,
              headers: { 'Content-Type': 'application/problem+json' },
            }),
          );
        }
      }
      return served(input, init);
    });
    mount();
    openDebug('web');
    await socket(0);
    reload();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(300);
    });
    const button = screen.getByRole('button', { name: 'Start again' }) as HTMLButtonElement;
    act(() => {
      button.click();
    });
    await waitFor(() => expect(screen.getByRole('alert').textContent).toMatch(/not allowed here/));
    await waitFor(() => expect(button.disabled).toBe(false));
    act(() => {
      button.click();
    });
    await agree();
    expect(previews).toBe(2);
  });

  it('asks one plan for a double press of Start again, and is busy until it comes', async () => {
    let previews = 0;
    let answer: (() => void) | undefined;
    const served = globalThis.fetch;
    vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
      const path = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
      if (path.startsWith('/api/c/prod/debug/preview')) {
        previews++;
        return new Promise<Response>((resolve) => {
          answer = () => void served(input, init).then(resolve);
        });
      }
      return served(input, init);
    });
    mount();
    openDebug('web');
    await socket(0);
    reload();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(300);
    });
    const button = screen.getByRole('button', { name: 'Start again' }) as HTMLButtonElement;
    act(() => {
      button.click();
      button.click();
    });
    await waitFor(() => expect(button.disabled).toBe(true));
    act(() => {
      button.click();
    });
    expect(previews).toBe(1);
    act(() => answer?.());
    await agree();
    expect(previews).toBe(1);
  });
});
