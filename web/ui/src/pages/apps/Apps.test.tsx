import { cleanup, fireEvent, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { resetKeyboardStack } from '../../keyboard/stack';
import { resetNamespaceMemory } from '../../shell/namespaceMemory';
import { mountApp, renderInRouter, stubFetch, type StubRoutes } from '../../testing/harness';
import { AppCard } from './AppCard';
import { inFilter, type AppSummary } from './data';

/**
 * The Applications list: the four card states, the filters, the search box,
 * a partial read and the choose-namespace state.
 */

afterEach(() => {
  vi.unstubAllGlobals();
  resetKeyboardStack();
  resetNamespaceMemory();
});

const HEALTHY: AppSummary = {
  name: 'minigames', origin: 'part-of', namespace: 'games', namespaces: ['games'],
  health: 'healthy', workloads: 2, ready: 2, desired: 2,
  entry: { text: 'map.home.lan', href: 'https://map.home.lan', kind: 'Ingress', name: 'map' },
  cpu: '1.2', memory: '3.1 GiB', deployedAt: '2026-12-09T10:00:00Z', deployedAge: '3d', deployedBy: 'Deployment/server',
};
const DEGRADED: AppSummary = {
  name: 'shop', origin: 'argo', namespace: 'shop', namespaces: ['shop', 'shop-db'],
  health: 'degraded', workloads: 4, ready: 5, desired: 6,
};
const STOPPED: AppSummary = {
  name: 'valheim', origin: 'helm', namespace: 'games', namespaces: ['games'],
  health: 'stopped', workloads: 1, ready: 0, desired: 0,
  entry: { text: '10.0.40.12:2456', kind: 'Service', name: 'valheim' },
};
const UNREADABLE: AppSummary = {
  name: 'wiki', origin: 'instance', namespace: 'wiki', namespaces: ['wiki'],
  health: 'unknown', workloads: 1, ready: 1, desired: 1,
  unread: [{ kind: 'Pod', state: 'denied', note: 'pods is forbidden' }], entryUnread: true,
};

function card(app: AppSummary): HTMLElement {
  const { container } = renderInRouter(
    <ul>
      <AppCard app={app} cluster="prod" />
    </ul>,
  );
  const found = container.querySelector<HTMLElement>('[data-app]');
  if (found === null) throw new Error('no card');
  return found;
}

/** A fact as it is seen: a DetailTip's hidden description left out. */
function fact(el: HTMLElement, name: string): string {
  const shown = el.querySelector(`[data-fact="${name}"]`)?.cloneNode(true) as HTMLElement | undefined;
  shown?.querySelectorAll('[hidden]').forEach((hidden) => hidden.remove());
  return shown?.textContent ?? '';
}

/** The text a mark's DetailTip says, by tap or hover. */
function tipOf(mark: Element | null | undefined): string {
  return mark?.closest('[data-detail-tip]')?.querySelector('button')?.title ?? '';
}

describe('an application card', () => {
  it('draws a healthy application: solid green dot, its facts, no Stop', () => {
    const el = card(HEALTHY);
    const dot = el.querySelector('[data-dot]');
    expect(dot?.className).toContain('bg-ok');
    expect(dot?.className).not.toContain('border-dashed');
    expect(el.className).not.toContain('border-dashed');
    expect(el.textContent).toContain('part-of');
    expect(fact(el, 'workloads')).toBe('2 · 2/2');
    expect(fact(el, 'namespaces')).toBe('games');
    expect(el.querySelector('[data-fact="entry"] a')?.getAttribute('href')).toBe('https://map.home.lan');
    expect(el.querySelector('[data-app-link]')?.getAttribute('href')).toBe('/c/prod/apps/part-of/games/minigames');
    expect(fact(el, 'usage')).toBe('1.2 · 3.1 GiB');
    expect(fact(el, 'deployed')).toBe('3d');
    expect(el.querySelector('[data-partial]')).toBeNull();
    // Stop and Start are on the application's page, never on its card.
    expect(el.querySelector('button')).toBeNull();
  });

  it('draws a degraded application: warn dot and badge, both namespaces', () => {
    const el = card(DEGRADED);
    expect(el.querySelector('[data-dot]')?.className).toContain('bg-warn');
    expect(el.querySelector('[data-pill="warn"]')?.textContent).toBe('degraded');
    expect(fact(el, 'workloads')).toBe('4 · 5/6');
    expect(fact(el, 'namespaces')).toBe('shop, shop-db');
    // Its page reads it in both namespaces.
    expect(el.querySelector('[data-app-link]')?.getAttribute('href')).toBe('/c/prod/apps/argo/shop/shop?namespace=shop-db');
    expect(el.textContent).toContain('Namespaces');
    // Nothing measured: dashes, never a zero.
    expect(fact(el, 'usage')).toBe('— · —');
    expect(fact(el, 'entry')).toBe('—');
  });

  it('draws an application rolling out apart from a degraded one: accent dot and badge', () => {
    const el = card({ ...HEALTHY, health: 'progressing', ready: 1, desired: 2 });
    const dot = el.querySelector('[data-dot]');
    expect(dot?.className).toContain('bg-accent');
    expect(dot?.className).not.toContain('bg-warn');
    expect(el.querySelector('[data-pill="info"]')?.textContent).toBe('progressing');
    expect(el.querySelector('[data-pill="warn"]')).toBeNull();
  });

  it('says how many pods its usage was summed over where some were not measured', () => {
    const el = card({ ...HEALTHY, measured: 2, pods: 3 });
    expect(fact(el, 'usage')).toBe('1.2 · 3.1 GiB');
    expect(tipOf(el.querySelector('[data-usage-partial]'))).toBe('2 of 3 pods measured');
    expect(card(HEALTHY).querySelector('[data-usage-partial]')).toBeNull();
  });

  it('draws a stopped application: grey dot, stopped badge, no Start', () => {
    const el = card(STOPPED);
    expect(el.querySelector('[data-dot]')?.className).toContain('bg-muted');
    expect(el.textContent).toContain('stopped');
    expect(el.querySelector('button')).toBeNull();
    // A LoadBalancer's address is shown and opens nothing.
    expect(el.querySelector('[data-fact="entry"] a')).toBeNull();
    expect(fact(el, 'entry')).toBe('10.0.40.12:2456');
  });

  it('draws a health that could not be read apart from a healthy one', () => {
    const el = card(UNREADABLE);
    const dot = el.querySelector<HTMLElement>('[data-dot]');
    expect(dot?.className).toContain('border-dashed');
    expect(dot?.className).not.toContain('bg-ok');
    expect(el.className).toContain('border-dashed');
    expect(dot?.title).toContain('Pod: denied');
    // An entry point not known to be absent is not a dash.
    expect(el.querySelector('[data-entry="unread"]')).not.toBeNull();
  });

  it('keeps a degraded dot beside a part not read, and marks it partial', () => {
    const el = card({ ...DEGRADED, unread: [{ kind: 'Deployment', name: 'api' }] });
    expect(el.querySelector('[data-dot]')?.className).toContain('bg-warn');
    expect(tipOf(el.querySelector('[data-partial]'))).toContain('Deployment api');
  });

  it('says narrowed, not read, for a kind whose read left the namespace out', () => {
    const el = card({ ...DEGRADED, unread: [{ kind: 'ControllerRevision', state: 'narrowed' }, { kind: 'Pod', state: 'denied' }] });
    const title = tipOf(el.querySelector('[data-partial]'));
    expect(title).toContain('ControllerRevision: narrowed');
    expect(title).not.toContain(': read');
    expect(title).toContain('Pod: denied');
  });
});

const session = {
  body: { identity: 'alice', idleExpiresAt: '2999-01-01T00:00:00Z', absoluteExpiresAt: '2999-01-01T00:00:00Z' },
};

function shell(extra: StubRoutes): StubRoutes {
  return {
    '/api/session': session,
    '/api/clusters': { body: { state: 'ok', items: [{ name: 'prod', label: 'prod', state: 'ok' }] } },
    '/api/c/prod/nav': { body: { state: 'ok', data: { groups: [] } } },
    '/api/c/prod/extensions': { body: { state: 'empty', items: [] } },
    '/api/c/prod/namespaces': { body: { state: 'ok', items: [{ name: 'games' }, { name: 'shop' }] } },
    '/api/c/prod/settings/apps': { body: { enabled: true, writable: true } },
    ...extra,
  };
}

function page(): HTMLElement {
  const element = document.getElementById('page');
  if (element === null) throw new Error('#page is missing');
  return element;
}

function names(): string[] {
  return [...page().querySelectorAll('[data-app]')].map((el) => el.getAttribute('data-app') ?? '');
}

const listed = { body: { state: 'ok', items: [HEALTHY, DEGRADED, STOPPED, UNREADABLE] } };

describe('the filters', () => {
  it('counts an application rolling out as running, never as degraded', () => {
    const rolling: AppSummary = { ...HEALTHY, health: 'progressing' };
    expect(inFilter(rolling, 'running')).toBe(true);
    expect(inFilter(rolling, 'degraded')).toBe(false);
  });
});

describe('the applications list', () => {
  it('draws one card per application and counts each filter', async () => {
    stubFetch(shell({ '/api/c/prod/apps': listed }));
    mountApp('/c/prod/apps');
    await waitFor(() => {
      expect(names()).toHaveLength(4);
    });
    const count = (key: string) => page().querySelector(`[data-app-filter="${key}"]`)?.textContent;
    expect(count('all')).toBe('All4');
    expect(count('running')).toBe('Running1');
    expect(count('stopped')).toBe('Stopped1');
    expect(count('degraded')).toBe('Degraded1');
  });

  it('filters by state, running being healthy and an unread health under All alone', async () => {
    stubFetch(shell({ '/api/c/prod/apps': listed }));
    mountApp('/c/prod/apps');
    await waitFor(() => {
      expect(names()).toHaveLength(4);
    });
    const press = (key: string) => {
      const button = page().querySelector<HTMLButtonElement>(`[data-app-filter="${key}"]`);
      if (button === null) throw new Error(`no ${key} filter`);
      fireEvent.click(button);
    };
    press('running');
    await waitFor(() => {
      expect(names()).toEqual(['part-of/games/minigames']);
    });
    press('stopped');
    await waitFor(() => {
      expect(names()).toEqual(['helm/games/valheim']);
    });
    press('degraded');
    await waitFor(() => {
      expect(names()).toEqual(['argo/shop/shop']);
    });
    expect(page().querySelector('[data-app-filter="degraded"]')?.getAttribute('aria-pressed')).toBe('true');
    expect(names()).not.toContain('instance/wiki/wiki');
  });

  it('searches every word, and a key=value word in its own field', async () => {
    stubFetch(shell({ '/api/c/prod/apps': listed }));
    mountApp('/c/prod/apps?search=games');
    await waitFor(() => {
      expect(names()).toEqual(['part-of/games/minigames', 'helm/games/valheim']);
    });
  });

  it('reads a key that is no field of an application as a word, never as a property', async () => {
    for (const search of ['constructor=x', '__proto__=x', 'toString=x', 'hasOwnProperty=x']) {
      cleanup();
      stubFetch(shell({ '/api/c/prod/apps': listed }));
      mountApp(`/c/prod/apps?search=${encodeURIComponent(search)}`);
      await waitFor(() => {
        expect(page().textContent).toContain('No application matched');
      });
      expect(names()).toEqual([]);
    }
  });

  it('finds by origin with origin=helm', async () => {
    stubFetch(shell({ '/api/c/prod/apps': listed }));
    mountApp('/c/prod/apps?search=origin%3Dhelm');
    await waitFor(() => {
      expect(names()).toEqual(['helm/games/valheim']);
    });
  });

  it('marks a partial read in the head, the kinds on its hover', async () => {
    stubFetch(
      shell({
        '/api/c/prod/apps': {
          body: { ...listed.body, unread: [{ kind: 'Pod', state: 'denied' }], accessNote: 'You may not list pods.' },
        },
      }),
    );
    mountApp('/c/prod/apps');
    const mark = await waitFor(() => {
      const found = page().querySelector<HTMLElement>('[data-partial="list"]');
      if (found === null) throw new Error('no partial mark');
      return found;
    });
    expect(tipOf(mark)).toContain('Pod: denied');
    expect(tipOf(mark)).toContain('You may not list pods.');
  });

  it('draws a list whose every workload kind was refused as unreadable, never as no application', async () => {
    stubFetch(
      shell({
        '/api/c/prod/apps': {
          body: {
            state: 'unreadable',
            reason: { code: 'read_denied', message: 'you may not list Deployment, StatefulSet, DaemonSet, CronJob and Pod' },
          },
        },
      }),
    );
    mountApp('/c/prod/apps');
    await waitFor(() => {
      expect(page().textContent).toContain('you may not list Deployment');
    });
    expect(page().textContent).not.toContain('No application');
    expect(page().querySelector('[data-choose-namespace]')).toBeNull();
    expect(page().querySelector('[data-partial="list"]')).toBeNull();
  });

  it('asks for a namespace when the cluster is too large, and reads the one chosen', async () => {
    const asked: string[] = [];
    stubFetch(
      shell({
        '/api/c/prod/apps': {
          body: {
            state: 'unreadable',
            reason: { code: 'not_supported_here', message: 'choose a namespace: Pod across every namespace is more' },
          },
        },
      }),
    );
    const stubbed = globalThis.fetch;
    vi.stubGlobal('fetch', (input: RequestInfo | URL) => {
      asked.push(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url);
      return stubbed(input);
    });
    mountApp('/c/prod/apps');
    const choice = await waitFor(() => {
      const found = page().querySelector<HTMLButtonElement>('[data-choose-namespace] [data-namespace="games"]');
      if (found === null) throw new Error('no namespace offered');
      return found;
    });
    expect(names()).toEqual([]);
    fireEvent.click(choice);
    await waitFor(() => {
      expect(asked.some((url) => url.includes('/api/c/prod/apps?namespace=games'))).toBe(true);
    });
  });
});

describe('the applications page while it is off on the cluster', () => {
  it('draws one line and asks nothing of the cluster', async () => {
    const asked: string[] = [];
    stubFetch(
      shell({
        '/api/c/prod/settings/apps': { body: { enabled: false, writable: true } },
        '/api/c/prod/apps': listed,
      }),
    );
    const stubbed = globalThis.fetch;
    vi.stubGlobal('fetch', (input: RequestInfo | URL) => {
      asked.push(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url);
      return stubbed(input);
    });
    mountApp('/c/prod/apps');
    await waitFor(() => {
      expect(page().querySelector('[data-apps-off]')?.textContent).toBe('Not enabled');
    });
    expect(names()).toEqual([]);
    expect(asked.some((url) => url.split('?')[0] === '/api/c/prod/apps')).toBe(false);
  });

  it('says why it cannot be turned on where the person may not, as a badge', async () => {
    stubFetch(
      shell({
        '/api/c/prod/settings/apps': { body: { enabled: false, writable: false, locked: 'replicas' } },
        '/api/c/prod/apps': listed,
      }),
    );
    mountApp('/c/prod/apps');
    await waitFor(() => {
      expect(page().querySelector('[data-apps-off="replicas"]')?.textContent).toBe('Several replicas');
    });
    expect(page().querySelector('[data-apps-off] [data-pill]')?.getAttribute('data-tone')).toBe('warn');
  });
});
