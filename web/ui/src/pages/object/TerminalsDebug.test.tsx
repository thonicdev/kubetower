import { act, fireEvent, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { PLAN_MARGIN_MS } from '../../components/PlanDialog';
import { rememberNoShell } from '../../debug/noShellMemory';
import { terminalChunk } from '../../dock/TerminalPane';
import { resetKeyboardStack } from '../../keyboard/stack';
import { resetLiveHandles } from '../../live/handles';
import { mountApp, stubFetch, type StubRoutes } from '../../testing/harness';

/**
 * Debug on a pod's row (#147): the Shell menu's debug form, the Debug control
 * beside Shell where a container probably has no shell, the dock tab a Start
 * opens, and how the page's `debug` offer gates all of it.
 */

/** Every socket the pane opened, by its address. */
const sockets: string[] = [];
/** The sockets themselves, so a test can close one before any answer. */
const opened: { url: string; onclose: (() => void) | null }[] = [];
/** Every debug preview asked for, by its body. */
const previews: unknown[] = [];

beforeEach(() => {
  sockets.length = 0;
  opened.length = 0;
  previews.length = 0;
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
  vi.stubGlobal(
    'WebSocket',
    class {
      static readonly OPEN = 1;
      readyState = 0;
      onclose: (() => void) | null = null;
      readonly url: string;
      constructor(url: string) {
        this.url = url;
        sockets.push(url);
        opened.push(this);
      }
      close(): void {}
      send(): void {}
    },
  );
});

afterEach(() => {
  // A test that failed with fake timers on leaves none for the next.
  vi.useRealTimers();
  resetKeyboardStack();
  resetLiveHandles();
  vi.unstubAllGlobals();
  sessionStorage.clear();
});

const POD = '/api/c/prod/r/pods/pay/api-0';
const running = { state: 'running', ready: true, restarts: 0 };
const DISTROLESS = { name: 'api', image: 'gcr.io/distroless/static-debian12:nonroot', init: false, status: running };
const NGINX = { name: 'web', image: 'docker.io/library/nginx:1.27.2', init: false, status: running };
const ENVOY = { name: 'envoy', image: 'docker.io/envoyproxy/envoy:v1.31.2', init: false, status: running };

function capabilities(mode: 'desktop' | 'shared' = 'desktop', podExec = true): StubRoutes[string] {
  return {
    body: {
      mode,
      localShell: true,
      podExec,
      nodeShell: false,
      assistant: false,
      portForward: true,
      readOnly: { writesRefused: false, detailWritesRefused: false, measured: true },
    },
  };
}

function podPage(containers: unknown[], extra: Record<string, unknown> = { debug: { permitted: true } }): StubRoutes[string] {
  return {
    body: {
      state: 'ok',
      data: {
        kind: 'pods',
        namespace: 'pay',
        name: 'api-0',
        title: 'Pod',
        tabs: [],
        sections: [],
        actions: [],
        containers,
        ...extra,
      },
    },
  };
}

const PREVIEW = '/api/c/prod/debug/preview';

function plan(expiresAt = '2999-01-01T00:00:00Z'): StubRoutes[string] {
  return {
    body: {
      // One token per preview asked for: a fresh plan is a fresh token.
      get token() {
        return `plan-debug-${String(Math.max(1, previews.length))}`;
      },
      expiresAt,
      expiresIn: 120,
      channel: '/api/c/prod/ws/debug',
      sentence: 'Adds a debug container running busybox:1.36 to pod pay/api-0.',
      facts: { verb: 'debug', count: 1, destructive: true, targets: [{ kind: 'pods', namespace: 'pay', name: 'api-0' }] },
    },
  };
}

function stub(
  page: StubRoutes[string],
  able: StubRoutes[string] = capabilities(),
  preview: StubRoutes[string] = plan(),
): void {
  stubFetch({
    '/api/session': {
      body: { identity: 'alice', idleExpiresAt: '2999-01-01T00:00:00Z', absoluteExpiresAt: '2999-01-01T00:00:00Z' },
    },
    '/api/clusters': { body: { state: 'ok', items: [{ name: 'prod', label: 'prod', state: 'ok' }] } },
    '/api/c/prod/nav': { body: { state: 'ok', data: { groups: [] } } },
    '/api/capabilities': able,
    [POD]: page,
    [PREVIEW]: preview,
  });
  const stubbed = globalThis.fetch;
  vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url);
    if (init?.method === 'POST' && path.startsWith(PREVIEW)) previews.push(JSON.parse(String(init.body)));
    return stubbed(input, init);
  });
}

/** The debug socket that carries this plan's token, once the pane opened it. */
async function debugSocketFor(token: string): Promise<(typeof opened)[number]> {
  return waitFor(() => {
    const found = opened.find((one) => one.url.includes('/ws/debug') && one.url.includes(`token=${token}`));
    if (found === undefined) throw new Error(`no debug socket for ${token} yet`);
    return found;
  });
}

/** Start asks for a plan and opens nothing; the dialog's Apply opens the tab. */
async function agree(already = 0): Promise<void> {
  await waitFor(() => {
    expect(document.body.textContent).toContain('Add a debug container to api-0?');
  });
  expect(sockets.filter((one) => one.includes('/ws/debug'))).toHaveLength(already);
  const apply = [...document.querySelectorAll('button')].find((one) => one.textContent?.trim() === 'Apply');
  if (apply === undefined) throw new Error('no Apply in the dialog');
  fireEvent.click(apply);
}

function terminals(): HTMLElement {
  const element = document.querySelector('[aria-label="Terminals"]');
  if (element === null) throw new Error('no terminal controls');
  return element as HTMLElement;
}

/** The group, once the pod has answered: Shell is no longer waiting on it. */
async function ready(): Promise<void> {
  await waitFor(() => {
    const shell = [...terminals().querySelectorAll('button')].find((one) => one.textContent === 'Shell');
    expect(shell).toBeDefined();
    expect(shell?.title.startsWith('Still reading')).toBe(false);
  });
}

function debugButton(): HTMLButtonElement | null {
  return terminals().querySelector<HTMLButtonElement>('button[data-debug-entry]');
}

function shellMenu(): HTMLButtonElement {
  const found = terminals().querySelector<HTMLButtonElement>('button[aria-label="Shell menu"]');
  if (found === null) throw new Error('no Shell menu control');
  return found;
}

function press(form: HTMLElement, name: string): void {
  const found = [...form.querySelectorAll('button')].find((one) => one.textContent?.trim() === name);
  if (found === undefined) throw new Error(`no ${name} in the form`);
  fireEvent.click(found);
}

function form(): HTMLElement {
  const found = document.querySelector<HTMLElement>('[data-debug-form]');
  if (found === null) throw new Error('no debug form');
  return found;
}

async function debugSocket(): Promise<URL> {
  return waitFor(() => {
    const found = sockets.find((one) => one.includes('/ws/debug'));
    if (found === undefined) throw new Error('no debug socket yet');
    return new URL(found);
  });
}

describe('the Debug control beside Shell', () => {
  it('is drawn where a running container probably has no shell, and not on a pod whose containers have one', async () => {
    stub(podPage([DISTROLESS, ENVOY]));
    const first = mountApp('/c/prod/pods/pay/api-0');
    await ready();
    await waitFor(() => {
      expect(debugButton()).not.toBeNull();
    });
    first.view.unmount();

    stub(podPage([NGINX, ENVOY]));
    mountApp('/c/prod/pods/pay/api-0');
    await ready();
    expect(debugButton()).toBeNull();
  });

  it('is never drawn for an ephemeral container, which is the debug container itself', async () => {
    stub(podPage([NGINX, { ...DISTROLESS, name: 'kt-debug-abcde', ephemeral: true, target: 'web' }]));
    mountApp('/c/prod/pods/pay/api-0');
    await ready();
    expect(debugButton()).toBeNull();
  });

  it('leaves debug containers out of the Shell picker, so a crashing app container still says so', async () => {
    const crashing = { ...NGINX, status: { state: 'waiting', ready: false, restarts: 4, reason: 'CrashLoopBackOff' } };
    const debugContainer = { name: 'kt-debug-abcde', image: 'busybox:1.36', init: false, ephemeral: true, target: 'web', status: running };
    stub(podPage([crashing, ENVOY, debugContainer]));
    mountApp('/c/prod/pods/pay/api-0');
    await ready();
    fireEvent.click(shellMenu());
    const listed = [...document.querySelectorAll('ul[aria-label="Container"] li')].map((one) => one.textContent ?? '');
    expect(listed.some((one) => one.includes('envoy'))).toBe(true);
    expect(listed.some((one) => one.includes('kt-debug-abcde'))).toBe(false);
  });

  it('is drawn once a Shell on that container found no shell', async () => {
    rememberNoShell({ cluster: 'prod', namespace: 'pay', pod: 'api-0', container: 'web', image: NGINX.image });
    stub(podPage([NGINX]));
    mountApp('/c/prod/pods/pay/api-0');
    await ready();
    await waitFor(() => {
      expect(debugButton()).not.toBeNull();
    });
  });

  it('opens the form with the container that has no shell, and Start opens a debug tab on it', async () => {
    stub(podPage([ENVOY, DISTROLESS]));
    mountApp('/c/prod/pods/pay/api-0');
    await ready();
    await waitFor(() => {
      expect(debugButton()).not.toBeNull();
    });
    fireEvent.click(debugButton() as HTMLButtonElement);
    const target = [...form().querySelectorAll('button[aria-pressed="true"]')].map((one) => one.textContent);
    expect(target).toEqual(['busybox', 'api']);
    // Never an ephemeral container, never an init one: the pod's own running ones.
    expect(form().textContent).toContain('envoy');
    expect(form().textContent).toContain('stays in pod');

    press(form(), 'Start');
    await agree();
    expect(previews).toEqual([{ namespace: 'pay', pod: 'api-0', image: 'busybox:1.36', target: 'api' }]);
    const url = await debugSocket();
    expect(url.pathname).toBe('/api/c/prod/ws/debug');
    expect(Object.fromEntries(url.searchParams)).toEqual({ token: 'plan-debug-1' });
    await waitFor(() => {
      expect(document.querySelector('#dock [role="tab"]')?.textContent).toContain('debug · api-0 · busybox');
    });
  });
});

describe('the Shell menu', () => {
  it('opens on the chevron even with one container, and carries the debug form', async () => {
    stub(podPage([NGINX]));
    mountApp('/c/prod/pods/pay/api-0');
    await ready();
    fireEvent.click(shellMenu());
    await waitFor(() => {
      expect(document.querySelector('ul[aria-label="Container"]')?.textContent).toContain('web');
    });
    const section = document.querySelector('[data-debug-in-menu]');
    expect(section?.textContent).toContain('Debug container');
    expect(section?.querySelector('[data-debug-form]')).not.toBeNull();
  });

  it('starts netshoot with no target', async () => {
    stub(podPage([NGINX, ENVOY]));
    mountApp('/c/prod/pods/pay/api-0');
    await ready();
    fireEvent.click(shellMenu());
    await waitFor(() => {
      expect(document.querySelector('[data-debug-form]')).not.toBeNull();
    });
    press(form(), 'netshoot');
    press(form(), 'none');
    press(form(), 'Start');
    await agree();
    expect(previews).toEqual([{ namespace: 'pay', pod: 'api-0', image: 'nicolaka/netshoot:v0.13' }]);
    const url = await debugSocket();
    expect(Object.fromEntries(url.searchParams)).toEqual({ token: 'plan-debug-1' });
  });

  it('takes a free reference under Other, and refuses one with a space', async () => {
    stub(podPage([NGINX, ENVOY]));
    mountApp('/c/prod/pods/pay/api-0');
    await ready();
    fireEvent.click(shellMenu());
    await waitFor(() => {
      expect(document.querySelector('[data-debug-form]')).not.toBeNull();
    });
    press(form(), 'Other');
    const start = [...form().querySelectorAll('button')].find((one) => one.textContent?.trim() === 'Start');
    expect(start?.disabled).toBe(true);
    const input = form().querySelector('input') as HTMLInputElement;
    fireEvent.change(input, { target: { value: 'alpine 3.20' } });
    expect(start?.disabled).toBe(true);
    expect(input.getAttribute('aria-invalid')).toBe('true');
    fireEvent.change(input, { target: { value: 'alpine:3.20' } });
    expect(start?.disabled).toBe(false);
    press(form(), 'envoy');
    press(form(), 'Start');
    await agree();
    expect(previews).toEqual([{ namespace: 'pay', pod: 'api-0', image: 'alpine:3.20', target: 'envoy' }]);
    await debugSocket();
  });
});

describe('the page decides whether Debug is offered', () => {
  it('grays the control and the menu section with the server\'s sentence where it is refused', async () => {
    stub(
      podPage([DISTROLESS], {
        debug: { permitted: false, reason: { code: 'verb_denied', message: 'prod is marked read-only' } },
      }),
    );
    mountApp('/c/prod/pods/pay/api-0');
    await ready();
    await waitFor(() => {
      expect(debugButton()).not.toBeNull();
    });
    expect(debugButton()?.disabled).toBe(true);
    expect(debugButton()?.title).toBe('prod is marked read-only');

    fireEvent.click(shellMenu());
    await waitFor(() => {
      expect(document.querySelector('[data-debug-in-menu] fieldset')).not.toBeNull();
    });
    const fieldset = document.querySelector<HTMLFieldSetElement>('[data-debug-in-menu] fieldset');
    expect(fieldset?.disabled).toBe(true);
    expect(fieldset?.title).toBe('prod is marked read-only');
  });

  it('draws nothing of Debug where the page withholds it', async () => {
    stub(podPage([DISTROLESS], {}));
    mountApp('/c/prod/pods/pay/api-0');
    await ready();
    expect(debugButton()).toBeNull();
    // Nor the Shell menu control: without a debug container its menu would
    // hold nothing Shell's own click does not.
    expect(document.querySelector('[data-shell-menu]')).toBeNull();
    expect(document.querySelector('[data-debug-in-menu]')).toBeNull();
  });

  it('follows the page under the server profile, beside Shell\'s own offer', async () => {
    stub(podPage([DISTROLESS], { shell: { permitted: true }, debug: { permitted: true } }), capabilities('shared'));
    mountApp('/c/prod/pods/pay/api-0');
    await ready();
    await waitFor(() => {
      expect(debugButton()?.disabled).toBe(false);
    });
  });

  it('draws nothing where the build cannot open a shell in a pod', async () => {
    stub(podPage([DISTROLESS]), capabilities('desktop', false));
    mountApp('/c/prod/pods/pay/api-0');
    await waitFor(() => {
      expect(document.querySelector('[data-object-controls]')).not.toBeNull();
    });
    expect(document.querySelector('button[data-debug-entry]')).toBeNull();
    expect(document.querySelector('button[aria-label="Shell menu"]')).toBeNull();
  });
});

describe('the plan a Start asks for', () => {
  /** Opens the debug form on the container with no shell, and presses Start. */
  async function start(): Promise<void> {
    await ready();
    await waitFor(() => {
      expect(debugButton()).not.toBeNull();
    });
    fireEvent.click(debugButton() as HTMLButtonElement);
    press(form(), 'Start');
  }

  function dialogButton(name: string): HTMLButtonElement | undefined {
    return [...document.querySelectorAll<HTMLButtonElement>('[role="dialog"] button')].find(
      (one) => one.textContent?.trim() === name,
    );
  }

  it('asks again on a second Start after a refused preview', async () => {
    stub(podPage([DISTROLESS]), capabilities(), {
      status: 403,
      contentType: 'application/problem+json',
      body: { status: 403, title: 'Forbidden', code: 'verb_denied', detail: 'not allowed to add a debug container' },
    });
    mountApp('/c/prod/pods/pay/api-0');
    await start();
    await waitFor(() => {
      expect(previews).toHaveLength(1);
    });
    await waitFor(() => {
      expect(document.body.textContent).toContain('not allowed to add a debug container');
    });
    // The form closed with the Start; open it again and press Start once more.
    if (document.querySelector('[data-debug-form]') === null) fireEvent.click(debugButton() as HTMLButtonElement);
    press(form(), 'Start');
    await waitFor(() => {
      expect(previews).toHaveLength(2);
    });
  });

  it('opens no socket on Cancel', async () => {
    stub(podPage([DISTROLESS]));
    mountApp('/c/prod/pods/pay/api-0');
    await start();
    await waitFor(() => {
      expect(dialogButton('Cancel')).toBeDefined();
    });
    fireEvent.click(dialogButton('Cancel') as HTMLButtonElement);
    await waitFor(() => {
      expect(document.querySelector('[role="dialog"]')).toBeNull();
    });
    expect(sockets.some((one) => one.includes('/ws/debug'))).toBe(false);
  });

  it('says an expired plan in the tab its Apply opened, and asks again in its place', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    // The terminal's code held on the wire, so the socket is asked for only
    // once the plan's life has passed - a laptop asleep between the two.
    let release = (): void => {};
    const held = new Promise<void>((resolve) => {
      release = resolve;
    });
    const load = terminalChunk.load;
    terminalChunk.load = () => held.then(() => terminalChunk.real());
    try {
      stub(podPage([DISTROLESS]));
      mountApp('/c/prod/pods/pay/api-0');
      await start();
      await agree();
      vi.setSystemTime(Date.now() + 121_000);
      release();
      const socket = await debugSocketFor('plan-debug-1');
      // The server refuses a spent plan with a 403 the browser never shows: the
      // socket closes before any answer.
      act(() => {
        socket.onclose?.();
      });
      await waitFor(() => {
        expect(document.querySelector('#dock')?.textContent).toContain('plan expired');
      });
      expect(document.querySelector('#dock')?.textContent).not.toContain('not opened');
      const again = document.querySelector<HTMLButtonElement>('#dock button[data-ask-again]');
      if (again === null) throw new Error('no Ask again in the tab');
      fireEvent.click(again);
      await waitFor(() => {
        expect(previews).toHaveLength(2);
      });
      await agree(1);
      await debugSocketFor('plan-debug-2');
      // The fresh tab took the expired one's place.
      await waitFor(() => {
        expect(document.querySelectorAll('#dock [role="tab"]')).toHaveLength(1);
      });
      expect(document.querySelector('#dock')?.textContent).not.toContain('plan expired');
    } finally {
      terminalChunk.load = load;
    }
  });

  it('says not opened where the socket was asked for while the plan was live and closed after', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    stub(podPage([DISTROLESS]));
    mountApp('/c/prod/pods/pay/api-0');
    await start();
    await agree();
    const socket = await debugSocketFor('plan-debug-1');
    // Refused for something else, and the answer arrived past the plan's life.
    vi.setSystemTime(Date.now() + 121_000);
    act(() => {
      socket.onclose?.();
    });
    await waitFor(() => {
      expect(document.querySelector('#dock')?.textContent).toContain('not opened');
    });
    expect(document.querySelector('#dock')?.textContent).not.toContain('plan expired');
    expect(document.querySelector('#dock button[data-ask-again]')).toBeNull();
  });

  it('says not opened, and offers nothing to ask, where the plan was still live', async () => {
    stub(podPage([DISTROLESS]));
    mountApp('/c/prod/pods/pay/api-0');
    await start();
    await agree();
    const socket = await waitFor(() => {
      const found = opened.find((one) => one.url.includes('/ws/debug'));
      if (found === undefined) throw new Error('no debug socket yet');
      return found;
    });
    act(() => {
      socket.onclose?.();
    });
    await waitFor(() => {
      expect(document.querySelector('#dock')?.textContent).toContain('not opened');
    });
    expect(document.querySelector('#dock button[data-ask-again]')).toBeNull();
  });

  it('asks for a fresh plan, and opens no tab, once the plan has expired', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    stub(podPage([DISTROLESS]));
    mountApp('/c/prod/pods/pay/api-0');
    await start();
    await waitFor(() => {
      expect(dialogButton('Apply')).toBeDefined();
    });
    act(() => {
      // The plan's own life, 120 s, less the margin.
      vi.advanceTimersByTime(120_000 - PLAN_MARGIN_MS);
    });
    await waitFor(() => {
      expect(dialogButton('Ask again')).toBeDefined();
    });
    expect(dialogButton('Apply')).toBeUndefined();
    fireEvent.click(dialogButton('Ask again') as HTMLButtonElement);
    await waitFor(() => {
      expect(previews).toHaveLength(2);
    });
    expect(sockets.some((one) => one.includes('/ws/debug'))).toBe(false);
    vi.useRealTimers();
  });
});
