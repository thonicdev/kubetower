import { cleanup, fireEvent, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { resetKeyboardStack } from '../keyboard/stack';
import { mountApp, type StubReply } from '../testing/harness';
import { resetKindsMemory } from './kindsMemory';
import { resetMenuMode, resetOpenGroups } from './menuMemory';
import { resetNavMemory } from './navMemory';

/**
 * The kinds holding nothing the person may see are
 * left out of the column by default, a button under the jump box lists them,
 * and a favorite is listed whatever it holds. `Menu.test.tsx` holds the
 * column's other behavior, every test there without an occupancy answer -
 * which is the case "nothing is hidden" below.
 */

function forgetEverything(): void {
  resetKeyboardStack();
  resetOpenGroups();
  resetMenuMode();
  resetNavMemory();
  resetKindsMemory();
  localStorage.clear();
}

beforeEach(forgetEverything);

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  forgetEverything();
});

const session = {
  body: { identity: 'alice', idleExpiresAt: '2999-01-01T00:00:00Z', absoluteExpiresAt: '2999-01-01T00:00:00Z' },
};
const clusters = { body: { state: 'ok', items: [{ name: 'prod', label: 'prod', state: 'ok' }] } };

const nav = {
  body: {
    state: 'ok',
    data: {
      groups: [
        {
          key: 'cluster',
          label: 'Cluster',
          deferred: false,
          items: [
            { text: 'Overview', href: '/c/prod' },
            { text: 'Nodes', href: '/c/prod/nodes' },
            { text: 'Helm', href: '/c/prod/helm' },
            { text: 'Port forwards', href: '/c/prod/port-forwards' },
            { text: 'An extra', href: '/c/prod/x/an-extra' },
          ],
        },
        {
          key: 'workloads',
          label: 'Workloads',
          deferred: false,
          items: [
            { text: 'Pods', href: '/c/prod/pods' },
            { text: 'Jobs', href: '/c/prod/jobs' },
            { text: 'Cron jobs', href: '/c/prod/cronjobs' },
            { text: 'Daemon sets', href: '/c/prod/daemonsets' },
          ],
        },
        {
          key: 'storage',
          label: 'Storage',
          deferred: false,
          items: [{ text: 'Persistent volume claims', href: '/c/prod/persistentvolumeclaims' }],
        },
        { key: 'custom-resources', label: 'Custom Resources', deferred: true, items: [] },
      ],
    },
  },
};

const custom = {
  body: {
    state: 'ok',
    data: {
      key: 'custom-resources',
      label: 'Custom Resources',
      deferred: false,
      items: [],
      groups: [
        {
          key: 'cert-manager.io',
          label: 'cert-manager.io',
          deferred: false,
          items: [{ text: 'Certificates', href: '/c/prod/certificates.cert-manager.io' }],
        },
      ],
    },
  },
};

/** Jobs and storage and the custom kind hold nothing; Cron jobs is unknown;
 *  Nodes and Daemon sets are not named. Helm is named `none` to prove a page
 *  that is not a kind is never left out, whatever the answer says. */
const occupancy = {
  body: {
    state: 'ok',
    data: {
      kinds: {
        pods: { state: 'some' },
        jobs: { state: 'none' },
        cronjobs: { state: 'unknown', reason: 'the list was refused' },
        persistentvolumeclaims: { state: 'none' },
        helm: { state: 'none' },
        'certificates.cert-manager.io': { state: 'none' },
      },
    },
  },
};

function toResponse(reply: StubReply): Response {
  const status = reply.status ?? 200;
  if (reply.body === undefined) return new Response(null, { status });
  return new Response(JSON.stringify(reply.body), {
    status,
    headers: { 'Content-Type': reply.contentType ?? 'application/json' },
  });
}

/** `stubFetch`, plus what was `PUT` to `/api/me/kinds`, answered with itself. */
function stub(extra: Record<string, StubReply> = {}): unknown[] {
  const routes: Record<string, StubReply> = {
    '/api/session': session,
    '/api/clusters': clusters,
    '/api/c/prod/extensions': { body: { state: 'empty', items: [] } },
    '/api/c/prod/nav': nav,
    '/api/c/prod/nav/custom-resources': custom,
    '/api/c/prod/nav/occupancy': occupancy,
    ...extra,
  };
  const puts: unknown[] = [];
  vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
    const path = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
    const key = path.split('?')[0] ?? path;
    if (key === '/api/me/kinds' && init?.method === 'PUT') {
      const body: unknown = JSON.parse(String(init.body));
      puts.push(body);
      return Promise.resolve(toResponse({ body }));
    }
    const reply = routes[key];
    return Promise.resolve(
      toResponse(
        reply ?? {
          status: 404,
          contentType: 'application/problem+json',
          body: { status: 404, title: 'Not Found', code: 'not_found', detail: `no stub for ${key}` },
        },
      ),
    );
  });
  return puts;
}

function menu(): HTMLElement {
  const element = document.getElementById('menu');
  if (element === null) throw new Error('#menu is missing');
  return element;
}

function row(href: string): Element | null {
  return menu().querySelector(`a[href="${href}"]`);
}

function toggle(): HTMLButtonElement {
  const element = menu().querySelector<HTMLButtonElement>('button[data-unused-toggle]');
  if (element === null) throw new Error('no Show unused kinds button');
  return element;
}

function star(slug: string): HTMLButtonElement {
  const element = menu().querySelector<HTMLButtonElement>(`button[data-favourite="${slug}"]`);
  if (element === null) throw new Error(`no star on ${slug}`);
  return element;
}

/** Mounted, with the occupancy answered and the choice read: the toggle is
 *  drawn only then. */
async function arrived(at = '/c/prod'): Promise<void> {
  mountApp(at);
  await waitFor(() => {
    expect(menu().querySelector('button[data-unused-toggle]')).not.toBeNull();
  });
}

describe('kinds holding nothing are left out by default', () => {
  it('hides a kind the answer names none, and keeps some, unknown and unnamed ones', async () => {
    stub();
    await arrived();

    expect(row('/c/prod/jobs')).toBeNull();
    expect(row('/c/prod/pods')).not.toBeNull();
    // Unknown is never zero, and a kind the answer does not name is unknown.
    expect(row('/c/prod/cronjobs')).not.toBeNull();
    expect(row('/c/prod/nodes')).not.toBeNull();
    expect(row('/c/prod/daemonsets')).not.toBeNull();
  });

  it('never leaves out Overview, Helm, port-forwards or an extension page', async () => {
    stub();
    await arrived();

    expect(row('/c/prod')).not.toBeNull();
    expect(row('/c/prod/helm')).not.toBeNull();
    expect(row('/c/prod/port-forwards')).not.toBeNull();
    // Not kinds, so no star either.
    expect(menu().querySelector('button[data-favourite="helm"]')).toBeNull();
    expect(menu().querySelector('button[data-favourite="port-forwards"]')).toBeNull();
    expect(menu().querySelector('button[data-favourite="x"]')).toBeNull();
  });

  it('does not draw a group the filter emptied', async () => {
    stub();
    await arrived();

    expect(menu().querySelector('[data-group="storage"]')).toBeNull();
    expect(menu().querySelector('[data-group="workloads"]')).not.toBeNull();
  });

  it('hides nothing while the answer is pending', async () => {
    stub();
    // A read that never settles is the pending case, held for the whole test.
    const answering = globalThis.fetch;
    vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
      const path = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
      if (path.startsWith('/api/c/prod/nav/occupancy')) return new Promise<Response>(() => undefined);
      return answering(input, init);
    });
    mountApp('/c/prod');

    await waitFor(() => {
      expect(row('/c/prod/pods')).not.toBeNull();
    });
    expect(row('/c/prod/jobs')).not.toBeNull();
    expect(menu().querySelector('[data-group="storage"]')).not.toBeNull();
    expect(menu().querySelector('button[data-unused-toggle]')).toBeNull();
  });

  it('hides nothing when the answer failed', async () => {
    stub({
      '/api/c/prod/nav/occupancy': {
        body: { state: 'forbidden', reason: { code: 'verb_denied', message: 'refused' } },
      },
    });
    mountApp('/c/prod');

    await waitFor(() => {
      expect(row('/c/prod/pods')).not.toBeNull();
    });
    // Let the answer land before reading what it changed.
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(row('/c/prod/jobs')).not.toBeNull();
    expect(menu().querySelector('button[data-unused-toggle]')).toBeNull();
  });

  it('keeps the kind on screen, even holding nothing', async () => {
    stub();
    await arrived('/c/prod/jobs');

    expect(row('/c/prod/jobs')).not.toBeNull();
  });

  it('lets the jump box reach a hidden kind', async () => {
    stub();
    await arrived();

    const box = menu().querySelector<HTMLInputElement>('#menu-jump');
    if (box === null) throw new Error('no jump box');
    fireEvent.change(box, { target: { value: 'jobs' } });

    await waitFor(() => {
      expect(menu().querySelector('a[data-kind="jobs"]')).not.toBeNull();
    });
    fireEvent.change(box, { target: { value: 'persistent' } });
    await waitFor(() => {
      expect(row('/c/prod/persistentvolumeclaims')).not.toBeNull();
    });
  });

  it('filters the custom resources once they are loaded, and says why the heading is empty', async () => {
    stub();
    await arrived();

    const summary = menu().querySelector('[data-group="custom-resources"] [data-group-toggle]');
    if (summary === null) throw new Error('no custom resources heading');
    fireEvent.click(summary);

    await waitFor(() => {
      expect(menu().querySelector('[data-note="all-unused"]')).not.toBeNull();
    });
    expect(row('/c/prod/certificates.cert-manager.io')).toBeNull();
    expect(menu().querySelector('details[data-group="cert-manager.io"]')).toBeNull();

    fireEvent.click(toggle());
    await waitFor(() => {
      expect(row('/c/prod/certificates.cert-manager.io')).not.toBeNull();
    });
    expect(menu().querySelector('[data-note="all-unused"]')).toBeNull();
  });
});

describe('the Show unused kinds button', () => {
  it('lists them, says how many, and keeps the choice in this browser', async () => {
    const puts = stub();
    await arrived();

    const button = toggle();
    // The label carries the state: no aria-pressed besides it.
    expect(button.hasAttribute('aria-pressed')).toBe(false);
    // jobs, persistentvolumeclaims, helm and the certificate: what the answer
    // names none, custom resources included.
    expect(button.textContent).toContain('Show unused kinds');
    expect(button.textContent).toContain('4');

    fireEvent.click(button);
    await waitFor(() => {
      expect(row('/c/prod/jobs')).not.toBeNull();
    });
    expect(toggle().hasAttribute('aria-pressed')).toBe(false);
    // The label says what the next press does.
    expect(toggle().textContent).toContain('Hide unused kinds');
    expect(toggle().textContent).not.toContain('Show unused kinds');
    expect(menu().querySelector('[data-group="storage"]')).not.toBeNull();
    expect(JSON.parse(localStorage.getItem('kubetower.kinds') ?? 'null')).toEqual({
      showUnused: true,
      favourites: {},
    });
    expect(puts).toEqual([]);

    // A fresh mount reads it back.
    cleanup();
    await arrived();
    expect(row('/c/prod/jobs')).not.toBeNull();
    expect(toggle().textContent).toContain('Hide unused kinds');
  });

  it('keeps the choice on the server where the server keeps it', async () => {
    localStorage.setItem('kubetower.kinds', JSON.stringify({ showUnused: true, favourites: {} }));
    const puts = stub({
      '/api/capabilities': { body: { kindPreferences: true } },
      '/api/me/kinds': { body: { showUnused: false, favourites: { prod: ['pods'] } } },
    });
    await arrived();

    // The server's copy wins over what this browser held.
    expect(row('/c/prod/jobs')).toBeNull();
    expect(star('pods').getAttribute('aria-pressed')).toBe('true');

    fireEvent.click(toggle());
    await waitFor(() => {
      expect(puts).toEqual([{ showUnused: true, favourites: { prod: ['pods'] } }]);
    });
    await waitFor(() => {
      expect(row('/c/prod/jobs')).not.toBeNull();
    });
    // The browser's copy is left alone.
    expect(JSON.parse(localStorage.getItem('kubetower.kinds') ?? 'null')).toEqual({
      showUnused: true,
      favourites: {},
    });
  });
});

describe('a favorite is listed whatever it holds', () => {
  it('keeps a starred kind holding nothing, per cluster, in this browser', async () => {
    localStorage.setItem('kubetower.kinds', JSON.stringify({ showUnused: true, favourites: {} }));
    stub();
    await arrived();

    const jobs = star('jobs');
    expect(jobs.getAttribute('aria-pressed')).toBe('false');
    expect(jobs.getAttribute('aria-label')).toBe('Favorite: Jobs');
    fireEvent.click(jobs);
    await waitFor(() => {
      expect(star('jobs').getAttribute('aria-pressed')).toBe('true');
    });

    // Unused kinds hidden again: the favorite stays, the other goes.
    fireEvent.click(toggle());
    await waitFor(() => {
      expect(menu().querySelector('[data-group="storage"]')).toBeNull();
    });
    expect(row('/c/prod/jobs')).not.toBeNull();
    expect(JSON.parse(localStorage.getItem('kubetower.kinds') ?? 'null')).toEqual({
      showUnused: false,
      favourites: { prod: ['jobs'] },
    });
    // It is not counted among the hidden.
    expect(toggle().textContent).toContain('3');
  });

  it('lists favorites first, in the order marked, and keeps them in their groups', async () => {
    localStorage.setItem('kubetower.kinds', JSON.stringify({ showUnused: true, favourites: {} }));
    stub();
    await arrived();
    const section = (): Element | null => menu().querySelector('section[data-group="favourites"]');

    // None: the section is absent.
    expect(section()).toBeNull();

    fireEvent.click(star('jobs'));
    await waitFor(() => {
      expect(section()).not.toBeNull();
    });
    fireEvent.click(star('pods'));
    await waitFor(() => {
      expect(section()?.querySelectorAll('[data-favourite-row] a').length).toBe(2);
    });

    // The first section of the column, headed Favorites, in marked order.
    const first = menu().querySelector('section, details');
    expect(first).toBe(section());
    expect(section()?.querySelector('h2')?.textContent).toBe('Favorites');
    expect([...(section()?.querySelectorAll('[data-favourite-row] a') ?? [])].map((a) => a.getAttribute('href'))).toEqual([
      '/c/prod/jobs',
      '/c/prod/pods',
    ]);
    // And still in its own group.
    expect(menu().querySelector('[data-group="workloads"] a[href="/c/prod/pods"]')).not.toBeNull();

    // Unmarking removes it from the section, and the last one removes the section.
    fireEvent.click(section()?.querySelector('button[data-favourite="jobs"]') as Element);
    await waitFor(() => {
      expect(section()?.querySelectorAll('[data-favourite-row] a').length).toBe(1);
    });

    // It folds, and stays folded.
    const toggle = section()?.querySelector('[data-group-toggle]');
    if (toggle == null) throw new Error('Favorites cannot be folded');
    fireEvent.click(toggle);
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    expect(localStorage.getItem('kubetower.menu.favourites')).toBe('folded');
    fireEvent.click(section()?.querySelector('button[data-favourite="pods"]') as Element);
    await waitFor(() => {
      expect(section()).toBeNull();
    });
    expect(menu().querySelector('[data-group="workloads"] a[href="/c/prod/pods"]')).not.toBeNull();
  });

  it('are still folded on the next visit, with their rows hidden until they are opened', async () => {
    localStorage.setItem('kubetower.kinds', JSON.stringify({ showUnused: false, favourites: { prod: ['pods'] } }));
    localStorage.setItem('kubetower.menu.favourites', 'folded');
    stub();
    await arrived();
    const section = () => menu().querySelector('section[data-group="favourites"]');
    await waitFor(() => {
      expect(section()).not.toBeNull();
    });
    const toggle = section()?.querySelector('[data-group-toggle]') as Element;
    const row = () => section()?.querySelector('a[href="/c/prod/pods"]');
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    expect(row()?.closest('[hidden]')).not.toBeNull();

    fireEvent.click(toggle);
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    expect(row()?.closest('[hidden]')).toBeNull();
  });

  it('writes a favorite to the server where the server keeps them', async () => {
    const puts = stub({
      '/api/capabilities': { body: { kindPreferences: true } },
      '/api/me/kinds': { body: { showUnused: false, favourites: { staging: ['pods'] } } },
    });
    await arrived();

    fireEvent.click(star('pods'));
    await waitFor(() => {
      expect(puts).toEqual([{ showUnused: false, favourites: { staging: ['pods'], prod: ['pods'] } }]);
    });
    await waitFor(() => {
      expect(star('pods').getAttribute('aria-pressed')).toBe('true');
    });
    expect(localStorage.getItem('kubetower.kinds')).toBeNull();
  });
});

describe('a favourite extra (#111)', () => {
  const section = (): Element | null => menu().querySelector('section[data-group="favourites"]');
  const hrefs = (): (string | null)[] => [...(section()?.querySelectorAll('[data-favourite-row] a') ?? [])].map((a) => a.getAttribute('href'));

  it('carries the star, joins Favorites in the order marked beside the kinds, and stays in its own group', async () => {
    localStorage.setItem('kubetower.kinds', JSON.stringify({ showUnused: true, favourites: {} }));
    stub();
    await arrived();
    expect(star('extra:an-extra').getAttribute('aria-pressed')).toBe('false');

    fireEvent.click(star('jobs'));
    fireEvent.click(star('extra:an-extra'));
    await waitFor(() => {
      expect(hrefs()).toEqual(['/c/prod/jobs', '/c/prod/x/an-extra']);
    });
    expect(star('extra:an-extra').getAttribute('aria-pressed')).toBe('true');
    expect(menu().querySelector('[data-group="cluster"] a[href="/c/prod/x/an-extra"]')).not.toBeNull();
    // Kept in this browser, with the kinds, per cluster.
    expect(JSON.parse(localStorage.getItem('kubetower.kinds') ?? '{}')).toMatchObject({ favourites: { prod: ['jobs', 'extra:an-extra'] } });

    fireEvent.click(section()?.querySelector('button[data-favourite="extra:an-extra"]') as Element);
    await waitFor(() => {
      expect(hrefs()).toEqual(['/c/prod/jobs']);
    });
  });

  it('is read back on the next visit', async () => {
    localStorage.setItem('kubetower.kinds', JSON.stringify({ showUnused: true, favourites: { prod: ['extra:an-extra', 'pods'] } }));
    stub();
    await arrived();
    await waitFor(() => {
      expect(hrefs()).toEqual(['/c/prod/x/an-extra', '/c/prod/pods']);
    });
  });

  it('is written to the server where the server keeps the favourites', async () => {
    const puts = stub({
      '/api/capabilities': { body: { kindPreferences: true } },
      '/api/me/kinds': { body: { showUnused: false, favourites: {} } },
    });
    await arrived();
    fireEvent.click(star('extra:an-extra'));
    await waitFor(() => {
      expect(puts).toEqual([{ showUnused: false, favourites: { prod: ['extra:an-extra'] } }]);
    });
    expect(localStorage.getItem('kubetower.kinds')).toBeNull();
  });
});

describe('the favorites are put in order from the keyboard (#471)', () => {
  const section = (): Element | null => menu().querySelector('section[data-group="favourites"]');
  const hrefs = (): (string | null)[] => [...(section()?.querySelectorAll('[data-favourite-row] a') ?? [])].map((a) => a.getAttribute('href'));
  const link = (href: string): HTMLAnchorElement => {
    const element = section()?.querySelector<HTMLAnchorElement>(`a[href="${href}"]`);
    if (element === null || element === undefined) throw new Error(`no favorite ${href}`);
    return element;
  };
  const said = (): string => document.querySelector('[role="status"][aria-live="polite"]')?.textContent ?? '';

  it('moves a kind past an extra with Alt+Up and Alt+Down, keeps it in this browser, and keeps the focus on it', async () => {
    // The custom resource is a favorite the column cannot draw until its
    // heading is opened: it keeps its place at the end.
    localStorage.setItem(
      'kubetower.kinds',
      JSON.stringify({
        showUnused: true,
        favourites: { prod: ['jobs', 'extra:an-extra', 'pods', 'certificates.cert-manager.io'], staging: ['jobs', 'pods'] },
      }),
    );
    stub();
    await arrived();
    await waitFor(() => {
      expect(hrefs()).toEqual(['/c/prod/jobs', '/c/prod/x/an-extra', '/c/prod/pods']);
    });
    expect(link('/c/prod/pods').getAttribute('aria-keyshortcuts')).toBe('Alt+ArrowUp Alt+ArrowDown');

    link('/c/prod/pods').focus();
    fireEvent.keyDown(document.activeElement as Element, { key: 'ArrowUp', altKey: true });
    await waitFor(() => {
      expect(hrefs()).toEqual(['/c/prod/jobs', '/c/prod/pods', '/c/prod/x/an-extra']);
    });
    expect(document.activeElement).toBe(link('/c/prod/pods'));
    expect(JSON.parse(localStorage.getItem('kubetower.kinds') ?? '{}')).toEqual({
      showUnused: true,
      favourites: { prod: ['jobs', 'pods', 'extra:an-extra', 'certificates.cert-manager.io'], staging: ['jobs', 'pods'] },
    });
    await waitFor(() => {
      expect(said()).toBe('Pods: 2 of 3');
    });

    fireEvent.keyDown(document.activeElement as Element, { key: 'ArrowUp', altKey: true });
    await waitFor(() => {
      expect(hrefs()).toEqual(['/c/prod/pods', '/c/prod/jobs', '/c/prod/x/an-extra']);
    });
    expect(document.activeElement).toBe(link('/c/prod/pods'));

    // At the top, Alt+Up moves nothing, and the focus does not walk either.
    fireEvent.keyDown(document.activeElement as Element, { key: 'ArrowUp', altKey: true });
    expect(hrefs()).toEqual(['/c/prod/pods', '/c/prod/jobs', '/c/prod/x/an-extra']);
    expect(document.activeElement).toBe(link('/c/prod/pods'));

    // At the bottom, Alt+Down moves nothing.
    link('/c/prod/x/an-extra').focus();
    fireEvent.keyDown(document.activeElement as Element, { key: 'ArrowDown', altKey: true });
    expect(hrefs()).toEqual(['/c/prod/pods', '/c/prod/jobs', '/c/prod/x/an-extra']);

    // Alt+Up from the extra's star: the extra moves, the star keeps the focus.
    const extraStar = section()?.querySelector<HTMLButtonElement>('button[data-favourite="extra:an-extra"]');
    if (extraStar === null || extraStar === undefined) throw new Error('no star on the extra');
    extraStar.focus();
    fireEvent.keyDown(extraStar, { key: 'ArrowUp', altKey: true });
    await waitFor(() => {
      expect(hrefs()).toEqual(['/c/prod/pods', '/c/prod/x/an-extra', '/c/prod/jobs']);
    });
    expect(document.activeElement).toBe(extraStar);
    expect(JSON.parse(localStorage.getItem('kubetower.kinds') ?? '{}')).toMatchObject({
      favourites: { prod: ['pods', 'extra:an-extra', 'jobs', 'certificates.cert-manager.io'] },
    });
  });

  it('moves among the drawn rows when a favorite the column cannot draw sits between them', async () => {
    // The custom resource is kept between Jobs and the extra, and not drawn: its
    // heading was never opened. The move is written against the drawn
    // neighbor, so it lands where the person saw it land.
    localStorage.setItem(
      'kubetower.kinds',
      JSON.stringify({ showUnused: true, favourites: { prod: ['jobs', 'certificates.cert-manager.io', 'extra:an-extra', 'pods'] } }),
    );
    stub();
    await arrived();
    await waitFor(() => {
      expect(hrefs()).toEqual(['/c/prod/jobs', '/c/prod/x/an-extra', '/c/prod/pods']);
    });

    link('/c/prod/jobs').focus();
    fireEvent.keyDown(document.activeElement as Element, { key: 'ArrowDown', altKey: true });
    await waitFor(() => {
      expect(hrefs()).toEqual(['/c/prod/x/an-extra', '/c/prod/jobs', '/c/prod/pods']);
    });
    expect(JSON.parse(localStorage.getItem('kubetower.kinds') ?? '{}')).toMatchObject({
      favourites: { prod: ['certificates.cert-manager.io', 'extra:an-extra', 'jobs', 'pods'] },
    });

    fireEvent.keyDown(document.activeElement as Element, { key: 'ArrowDown', altKey: true });
    await waitFor(() => {
      expect(hrefs()).toEqual(['/c/prod/x/an-extra', '/c/prod/pods', '/c/prod/jobs']);
    });
    expect(document.activeElement).toBe(link('/c/prod/jobs'));
  });

  it('says so when the server refuses the new order, which goes back', async () => {
    stub({
      '/api/capabilities': { body: { kindPreferences: true } },
      '/api/me/kinds': { body: { showUnused: false, favourites: { prod: ['pods', 'cronjobs'] } } },
    });
    const answering = globalThis.fetch;
    vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
      const path = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
      if (path.startsWith('/api/me/kinds') && init?.method === 'PUT') {
        return Promise.resolve(
          new Response(JSON.stringify({ status: 500, title: 'Internal Server Error', code: 'internal', detail: 'refused' }), {
            status: 500,
            headers: { 'Content-Type': 'application/problem+json' },
          }),
        );
      }
      return answering(input, init);
    });
    await arrived();
    await waitFor(() => {
      expect(hrefs()).toEqual(['/c/prod/pods', '/c/prod/cronjobs']);
    });

    link('/c/prod/pods').focus();
    fireEvent.keyDown(document.activeElement as Element, { key: 'ArrowDown', altKey: true });
    await waitFor(() => {
      expect(said()).toBe('Favorites order not saved');
    });
    await waitFor(() => {
      expect(hrefs()).toEqual(['/c/prod/pods', '/c/prod/cronjobs']);
    });
  });

  it('writes the new order to the server where the server keeps them', async () => {
    const puts = stub({
      '/api/capabilities': { body: { kindPreferences: true } },
      '/api/me/kinds': { body: { showUnused: false, favourites: { prod: ['pods', 'extra:an-extra', 'cronjobs'] } } },
    });
    await arrived();
    await waitFor(() => {
      expect(hrefs()).toEqual(['/c/prod/pods', '/c/prod/x/an-extra', '/c/prod/cronjobs']);
    });

    link('/c/prod/pods').focus();
    fireEvent.keyDown(document.activeElement as Element, { key: 'ArrowDown', altKey: true });
    await waitFor(() => {
      expect(puts).toEqual([{ showUnused: false, favourites: { prod: ['extra:an-extra', 'pods', 'cronjobs'] } }]);
    });
    await waitFor(() => {
      expect(hrefs()).toEqual(['/c/prod/x/an-extra', '/c/prod/pods', '/c/prod/cronjobs']);
    });
    expect(document.activeElement).toBe(link('/c/prod/pods'));
    expect(localStorage.getItem('kubetower.kinds')).toBeNull();
  });

  it('leaves Down and Up without Alt to walking the rows', async () => {
    localStorage.setItem('kubetower.kinds', JSON.stringify({ showUnused: true, favourites: { prod: ['jobs', 'pods'] } }));
    stub();
    await arrived();
    await waitFor(() => {
      expect(hrefs()).toEqual(['/c/prod/jobs', '/c/prod/pods']);
    });
    link('/c/prod/jobs').focus();
    fireEvent.keyDown(document.activeElement as Element, { key: 'ArrowDown' });
    expect(document.activeElement).toBe(link('/c/prod/pods'));
    expect(hrefs()).toEqual(['/c/prod/jobs', '/c/prod/pods']);
  });
});
