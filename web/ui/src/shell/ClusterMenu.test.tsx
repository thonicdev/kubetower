import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { resetKeyboardStack } from '../keyboard/stack';
import { mountApp, stubFetch, type StubReply } from '../testing/harness';
import { settleIcon } from './firstIcon';
import { resetViewMemory } from './viewMemory';

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  resetKeyboardStack();
  resetViewMemory();
  localStorage.clear();
});

const session = {
  body: { identity: 'alice', idleExpiresAt: '2999-01-01T00:00:00Z', absoluteExpiresAt: '2999-01-01T00:00:00Z' },
};
const methods = { body: { password: true, sso: { state: 'off' } } };

function capabilities(mode: 'desktop' | 'shared', preferences: boolean): StubReply {
  return {
    body: {
      mode,
      localShell: mode === 'desktop',
      podExec: true,
      nodeShell: false,
      assistant: false,
      portForward: mode === 'desktop',
      preferences,
      replicated: false,
      readOnly: { writesRefused: false, detailWritesRefused: false },
    },
  };
}

const disconnected = {
  code: 'cluster_disconnected',
  message: 'disconnected from this console: nothing is sent to it until it is connected again',
  retryable: false,
};
const down = { code: 'cluster_unreachable', message: 'dial tcp: i/o timeout', retryable: true };

type Entry = Record<string, unknown>;
const prod: Entry = { name: 'prod', label: 'prod', initials: 'P', colour: 'amber', state: 'ok', bar: 1, order: 0 };
const staging: Entry = {
  name: 'staging',
  label: 'staging',
  initials: 'S',
  colour: 'violet',
  state: 'unreachable',
  reason: down,
  bar: 1,
  order: 1,
};
const lab: Entry = {
  name: 'lab',
  label: 'lab',
  initials: 'L',
  colour: 'teal',
  state: 'unreachable',
  reason: disconnected,
  bar: 1,
  order: 2,
};

function mounted(
  mode: 'desktop' | 'shared' = 'desktop',
  preferences = true,
): { posted: string[]; bodies: unknown[]; routes: Record<string, StubReply> } {
  const routes: Record<string, StubReply> = {
    '/api/session': session,
    '/api/auth/methods': methods,
    '/api/capabilities': capabilities(mode, preferences),
    '/api/clusters': { body: { state: 'ok', items: [prod, staging, lab] } },
    '/api/preferences': {
      body: { rail: { barCount: 3, activeBar: 1, bars: [['prod', 'staging', 'lab']], hidden: [], nameplates: {} } },
    },
    '/api/preferences/rail/hide': { status: 204 },
    '/api/c/prod/disconnect': { body: { state: 'ok', data: { ...prod, state: 'unreachable', reason: disconnected } } },
    '/api/c/staging/connect': { body: { state: 'ok', data: { ...staging, state: 'ok', reason: undefined } } },
    '/api/c/staging/reconnect': { body: { state: 'ok', data: { ...staging, state: 'ok', reason: undefined } } },
    '/api/c/staging/disconnect': { body: { state: 'ok', data: { ...staging, reason: disconnected } } },
    '/api/c/lab/connect': { body: { state: 'ok', data: { ...lab, state: 'ok', reason: undefined } } },
    '/api/c/prod/reconnect': { body: { state: 'ok', data: prod } },
  };
  stubFetch(routes);
  settleIcon('prod');
  settleIcon('staging');
  settleIcon('lab');
  const posted: string[] = [];
  const bodies: unknown[] = [];
  const stubbed = globalThis.fetch;
  vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url);
    if (init?.method === 'POST') {
      posted.push(path);
      bodies.push(typeof init.body === 'string' ? JSON.parse(init.body) : undefined);
    }
    return stubbed(input, init);
  });
  mountApp('/');
  return { posted, bodies, routes };
}

function said(): string {
  return Array.from(document.querySelectorAll('[role="status"]'))
    .map((region) => region.textContent ?? '')
    .join(' ');
}

function tile(name: string): HTMLElement {
  const found = document.querySelector<HTMLElement>(`#rail [data-cluster="${name}"]`);
  if (found === null) throw new Error(`no tile for ${name}`);
  return found;
}

async function tilesDrawn(): Promise<void> {
  await waitFor(() => {
    expect(document.querySelectorAll('#rail [data-cluster]')).toHaveLength(3);
  });
}

/** The menu's item names, in order. */
async function menuOf(name: string): Promise<string[]> {
  fireEvent.contextMenu(tile(name), { clientX: 30, clientY: 40 });
  const menu = await screen.findByRole('menu', { name: `${name} menu` });
  return within(menu)
    .getAllByRole('menuitem')
    .map((item) => item.textContent);
}

describe('the rail tile menu', () => {
  it('offers only what would change something, by state', async () => {
    mounted();
    await tilesDrawn();
    // Wait for the capabilities: the acts are not drawn before them.
    await waitFor(async () => {
      expect(await menuOf('prod')).toContain('Disconnect');
    });
    expect(await menuOf('prod')).toEqual(['Disconnect', 'Reconnect', 'Change color and icon', 'Remove']);
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(await menuOf('staging')).toEqual(['Reconnect', 'Disconnect', 'Change color and icon', 'Remove']);
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(await menuOf('lab')).toEqual(['Connect', 'Change color and icon', 'Remove']);
  });

  it('draws a cluster that is down dark, with its red diamond, and a disconnected one apart', async () => {
    mounted();
    await tilesDrawn();
    expect(tile('staging').hasAttribute('data-down')).toBe(true);
    expect(tile('staging').hasAttribute('data-disconnected')).toBe(false);
    expect(tile('staging').querySelector('.grayscale')).not.toBeNull();
    expect(tile('staging').querySelector('[data-badge]')?.className).toContain('bg-bad');
    expect(tile('lab').hasAttribute('data-down')).toBe(false);
    expect(tile('lab').hasAttribute('data-disconnected')).toBe(true);
    expect(tile('lab').querySelector('[data-badge]')?.className).not.toContain('bg-bad');
    expect(tile('prod').hasAttribute('data-down')).toBe(false);
    expect(tile('prod').querySelector('.grayscale')).toBeNull();
  });

  it('says a reconnect that finds the cluster still down as down, not connected', async () => {
    const { posted, routes } = mounted();
    await tilesDrawn();
    await waitFor(async () => {
      expect(await menuOf('staging')).toContain('Reconnect');
    });
    routes['/api/c/staging/reconnect'] = { body: { state: 'ok', data: staging } };
    fireEvent.click(screen.getByRole('menuitem', { name: 'Reconnect' }));
    await waitFor(() => {
      expect(posted).toContain('/api/c/staging/reconnect');
    });
    await waitFor(() => {
      expect(said()).toContain('staging could not be reached: dial tcp: i/o timeout.');
    });
    expect(said()).not.toContain('staging connected');
  });

  it('closes on Escape and gives the keyboard back to the tile, and on a click outside', async () => {
    mounted();
    await tilesDrawn();
    await waitFor(async () => {
      expect(await menuOf('prod')).toContain('Disconnect');
    });
    // The keyboard is in the menu, on its first item.
    await waitFor(() => {
      expect(document.activeElement?.textContent).toBe('Disconnect');
    });
    fireEvent.keyDown(document.activeElement ?? window, { key: 'ArrowDown' });
    expect(document.activeElement?.textContent).toBe('Reconnect');
    fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => {
      expect(screen.queryByRole('menu')).toBeNull();
    });
    expect(document.activeElement).toBe(tile('prod'));

    await menuOf('prod');
    const scrim = document.querySelector('[data-menu-scrim]') ?? document.querySelector('.fixed.inset-0');
    expect(scrim).not.toBeNull();
    fireEvent.click(scrim as Element);
    await waitFor(() => {
      expect(screen.queryByRole('menu')).toBeNull();
    });
  });

  it('opens from the keyboard at the tile', async () => {
    mounted();
    await tilesDrawn();
    await waitFor(async () => {
      expect(await menuOf('prod')).toContain('Disconnect');
    });
    fireEvent.keyDown(window, { key: 'Escape' });
    // Shift+F10 and the menu key raise a contextmenu event with no point.
    fireEvent.contextMenu(tile('staging'));
    expect(await screen.findByRole('menu', { name: 'staging menu' })).toBeTruthy();
  });

  it('opens on a long press on a touch screen, and not on a press that moves', async () => {
    const { posted } = mounted();
    await tilesDrawn();
    await waitFor(async () => {
      expect(await menuOf('prod')).toContain('Disconnect');
    });
    fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => {
      expect(screen.queryByRole('menu')).toBeNull();
    });

    vi.useFakeTimers();
    fireEvent.pointerDown(tile('staging'), { pointerType: 'touch', clientX: 20, clientY: 20 });
    act(() => {
      vi.advanceTimersByTime(600);
    });
    vi.useRealTimers();
    expect(await screen.findByRole('menu', { name: 'staging menu' })).toBeTruthy();
    // Lifting the finger clicks whatever the menu drew under it: that click
    // chooses nothing, and the menu stays.
    fireEvent.pointerUp(tile('staging'), { pointerType: 'touch' });
    fireEvent.click(screen.getByRole('menuitem', { name: 'Disconnect' }));
    expect(screen.getByRole('menu', { name: 'staging menu' })).toBeTruthy();
    // The next click is a choice again.
    fireEvent.click(screen.getByRole('menuitem', { name: 'Disconnect' }));
    await waitFor(() => {
      expect(posted).toContain('/api/c/staging/disconnect');
    });

    // A release whose click never comes (the finger slid off) leaves nothing
    // armed past the next press: the tap after it chooses at once.
    await waitFor(() => {
      expect(screen.queryByRole('menu')).toBeNull();
    });
    vi.useFakeTimers();
    fireEvent.pointerDown(tile('lab'), { pointerType: 'touch', clientX: 20, clientY: 60 });
    act(() => {
      vi.advanceTimersByTime(600);
    });
    vi.useRealTimers();
    expect(await screen.findByRole('menu', { name: 'lab menu' })).toBeTruthy();
    fireEvent.pointerDown(screen.getByRole('menuitem', { name: 'Connect' }), { pointerType: 'touch' });
    fireEvent.click(screen.getByRole('menuitem', { name: 'Connect' }));
    await waitFor(() => {
      expect(posted).toContain('/api/c/lab/connect');
    });

    // A press that moves is a scroll, not a press.
    fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => {
      expect(screen.queryByRole('menu')).toBeNull();
    });
    vi.useFakeTimers();
    fireEvent.pointerDown(tile('prod'), { pointerType: 'touch', clientX: 20, clientY: 20 });
    fireEvent.pointerMove(tile('prod'), { pointerType: 'touch', clientX: 20, clientY: 60 });
    act(() => {
      vi.advanceTimersByTime(600);
    });
    vi.useRealTimers();
    expect(screen.queryByRole('menu')).toBeNull();
  });

  it('posts the act chosen and redraws the tile from the answer', async () => {
    const { posted, routes } = mounted();
    await tilesDrawn();
    await waitFor(async () => {
      expect(await menuOf('prod')).toContain('Disconnect');
    });
    // The list the rail reads next says what the server now holds.
    routes['/api/clusters'] = {
      body: { state: 'ok', items: [{ ...prod, state: 'unreachable', reason: disconnected }, staging, lab] },
    };
    fireEvent.click(screen.getByRole('menuitem', { name: 'Disconnect' }));
    await waitFor(() => {
      expect(posted).toContain('/api/c/prod/disconnect');
    });
    await waitFor(() => {
      expect(tile('prod').hasAttribute('data-disconnected')).toBe(true);
    });

    expect(await menuOf('staging')).toContain('Reconnect');
    fireEvent.click(screen.getByRole('menuitem', { name: 'Reconnect' }));
    await waitFor(() => {
      expect(posted).toContain('/api/c/staging/reconnect');
    });
  });

  it('says a refused act as refused, and runs acts on two clusters side by side', async () => {
    const { posted, routes } = mounted();
    await tilesDrawn();
    await waitFor(async () => {
      expect(await menuOf('prod')).toContain('Disconnect');
    });
    // The console's own refusal, in an ok envelope's failure arm.
    routes['/api/c/prod/disconnect'] = {
      body: { state: 'unreachable', reason: { code: 'cluster_unreachable', message: 'the console could not drop it' } },
    };
    // A staging act that does not answer yet.
    let release: () => void = () => undefined;
    const held = new Promise<void>((resolve) => {
      release = resolve;
    });
    const stubbed = globalThis.fetch;
    vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url);
      if (path === '/api/c/staging/reconnect') await held;
      return stubbed(input, init);
    });
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(await menuOf('staging')).toContain('Reconnect');
    fireEvent.click(screen.getByRole('menuitem', { name: 'Reconnect' }));
    await waitFor(() => {
      expect(tile('staging').getAttribute('aria-busy')).toBe('true');
    });
    // While it runs, staging's menu draws its acts and offers none.
    await menuOf('staging');
    expect(screen.getByRole('menuitem', { name: 'Reconnect' }).getAttribute('aria-disabled')).toBe('true');
    expect(screen.getByRole('menuitem', { name: 'Disconnect' }).getAttribute('aria-disabled')).toBe('true');
    expect(screen.getByRole('menuitem', { name: 'Remove' }).getAttribute('aria-disabled')).toBe('true');
    fireEvent.keyDown(window, { key: 'Escape' });
    // Staging's act is still running; prod's is sent all the same.
    await menuOf('prod');
    fireEvent.click(screen.getByRole('menuitem', { name: 'Disconnect' }));
    await waitFor(() => {
      expect(posted).toContain('/api/c/prod/disconnect');
    });
    await waitFor(() => {
      expect(said()).toContain('prod: the console could not drop it');
    });
    expect(said()).not.toContain('prod disconnected');
    release();
    await waitFor(() => {
      expect(tile('staging').hasAttribute('aria-busy')).toBe(false);
    });
  });

  it('asks before Remove, then hides the tile and disconnects it; Cancel changes nothing', async () => {
    const { posted, bodies } = mounted();
    await tilesDrawn();
    await waitFor(async () => {
      expect(await menuOf('staging')).toContain('Disconnect');
    });
    fireEvent.click(screen.getByRole('menuitem', { name: 'Remove' }));
    const ask = await screen.findByRole('dialog', { name: 'Remove staging?' });
    fireEvent.click(within(ask).getByRole('button', { name: 'Cancel' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(posted).toEqual([]);

    await menuOf('staging');
    fireEvent.click(screen.getByRole('menuitem', { name: 'Remove' }));
    const again = await screen.findByRole('dialog', { name: 'Remove staging?' });
    fireEvent.click(within(again).getByRole('button', { name: 'Remove' }));
    await waitFor(() => {
      expect(posted).toEqual(['/api/preferences/rail/hide', '/api/c/staging/disconnect']);
    });
    // Removed, not only hidden: the mark keeps it disconnected across a restart.
    expect(bodies[0]).toEqual({ cluster: 'staging', removed: true });
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
  });

  it('hides the tile when Remove\'s disconnect is refused, and says which half failed', async () => {
    const { posted, routes } = mounted();
    await tilesDrawn();
    await waitFor(async () => {
      expect(await menuOf('staging')).toContain('Disconnect');
    });
    routes['/api/c/staging/disconnect'] = {
      body: { state: 'unreachable', reason: { code: 'cluster_unreachable', message: 'the console could not drop it' } },
    };
    // What the server holds once the hide is stored.
    routes['/api/clusters'] = { body: { state: 'ok', items: [prod, { ...staging, hidden: true }, lab] } };
    routes['/api/preferences'] = {
      body: {
        rail: { barCount: 3, activeBar: 1, bars: [['prod', 'staging', 'lab']], hidden: ['staging'], nameplates: {} },
      },
    };
    fireEvent.click(screen.getByRole('menuitem', { name: 'Remove' }));
    const ask = await screen.findByRole('dialog', { name: 'Remove staging?' });
    // A press moves the focus to the button pressed; a synthetic click does not.
    const remove = within(ask).getByRole('button', { name: 'Remove' });
    remove.focus();
    fireEvent.click(remove);
    await waitFor(() => {
      expect(posted).toEqual(['/api/preferences/rail/hide', '/api/c/staging/disconnect']);
    });
    await waitFor(() => {
      expect(document.querySelector('#rail [data-cluster="staging"]')).toBeNull();
    });
    await waitFor(() => {
      expect(said()).toContain('Hidden, not disconnected: the console could not drop it');
    });
    // The tile is already hidden: no Remove to press again, only Close.
    expect(within(ask).queryByRole('button', { name: 'Remove' })).toBeNull();
    // Remove held the focus and is gone: Close takes it, not <body>.
    expect(document.activeElement).toBe(within(ask).getByRole('button', { name: 'Close' }));
    fireEvent.click(within(ask).getByRole('button', { name: 'Close' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
  });

  it('keeps Remove offered when the hide itself is refused, and disconnects nothing', async () => {
    const { posted, routes } = mounted();
    await tilesDrawn();
    await waitFor(async () => {
      expect(await menuOf('staging')).toContain('Disconnect');
    });
    // Nothing was hidden: the tile is still on the rail, so Remove is still
    // the answer to offer, not Close.
    routes['/api/preferences/rail/hide'] = {
      status: 500,
      contentType: 'application/problem+json',
      body: { status: 500, title: 'Internal Server Error', code: 'internal', detail: 'the preferences could not be written' },
    };
    fireEvent.click(screen.getByRole('menuitem', { name: 'Remove' }));
    const ask = await screen.findByRole('dialog', { name: 'Remove staging?' });
    const remove = within(ask).getByRole('button', { name: 'Remove' });
    remove.focus();
    fireEvent.click(remove);
    // Close takes the focus only on the turn to the hidden state, not on the
    // render that starts the request.
    expect(document.activeElement).toBe(remove);
    // A browser drops the focus of a button that turns disabled; jsdom keeps
    // it there, so the drop is made by hand, onto the rail behind.
    tile('staging').focus();
    expect(document.activeElement).toBe(tile('staging'));
    await waitFor(() => {
      expect(said()).toContain('the preferences could not be written');
    });
    expect(posted).toEqual(['/api/preferences/rail/hide']);
    const again = within(ask).getByRole('button', { name: 'Remove' });
    expect((again as HTMLButtonElement).disabled).toBe(false);
    // Offered again, Remove holds the focus: Close does not take it outside
    // the turn to the hidden state.
    expect(document.activeElement).toBe(again);
    expect(within(ask).getByRole('button', { name: 'Cancel' })).toBeDefined();
    expect(tile('staging')).toBeDefined();
  });

  it('draws a disconnected tile apart from a cluster that is down', async () => {
    mounted();
    await tilesDrawn();
    expect(tile('lab').hasAttribute('data-disconnected')).toBe(true);
    expect(tile('staging').hasAttribute('data-disconnected')).toBe(false);
    const badge = (name: string): string => tile(name).querySelector('[data-badge]')?.className ?? '';
    expect(badge('lab')).toContain('border-muted');
    expect(badge('staging')).toContain('bg-bad');
  });

  it('offers no menu under the server profile, which keeps no preferences and disconnects nothing', async () => {
    mounted('shared', false);
    await tilesDrawn();
    await waitFor(() => {
      expect(document.querySelector('#rail button[aria-label="Arrange"]')).toBeNull();
    });
    expect(fireEvent.contextMenu(tile('prod'))).toBe(true);
    expect(screen.queryByRole('menu')).toBeNull();
  });
});
