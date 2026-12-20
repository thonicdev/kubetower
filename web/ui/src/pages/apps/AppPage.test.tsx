import { fireEvent, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { resetKeyboardStack } from '../../keyboard/stack';
import { resetNamespaceMemory } from '../../shell/namespaceMemory';
import { mountApp, stubFetch, type StubRoutes } from '../../testing/harness';
import { appPath, pageHealth, partState, type AppCheck, type AppDetail } from './data';

/**
 * The page of one application: its health aggregated over its parts, a part
 * not read drawn as unreadable, its components linking to their own pages,
 * and an address that survives any name.
 */

afterEach(() => {
  vi.unstubAllGlobals();
  resetKeyboardStack();
  resetNamespaceMemory();
});

const pods = (health: NonNullable<AppCheck['health']>, unread: AppCheck['unread'] = undefined): AppCheck => ({
  part: 'pods',
  health,
  items: [{ kind: 'Deployment', namespace: 'shop', name: 'web', state: 'ok', text: '2/2' }],
  ...(unread === undefined ? {} : { unread }),
});
const part = (name: AppCheck['part'], states: AppCheck['items'][number]['state'][], unread = false): AppCheck => ({
  part: name,
  items: states.map((state, i) => ({ kind: 'Certificate', namespace: 'shop', name: `c${String(i)}`, state })),
  ...(unread ? { unread: [{ kind: 'Certificate', state: 'denied' as const }] } : {}),
});

describe('the health of one part', () => {
  it('reads the pods as the card does', () => {
    expect(partState(pods('healthy'))).toBe('ok');
    expect(partState(pods('progressing'))).toBe('progressing');
    expect(partState(pods('degraded'))).toBe('failing');
    expect(partState(pods('stopped'))).toBe('stopped');
    expect(partState(pods('unknown', [{ kind: 'Pod', state: 'denied' }]))).toBe('unreadable');
  });

  it('is ok, progressing, failing or none from its items', () => {
    expect(partState(part('certificates', ['ok', 'ok']))).toBe('ok');
    expect(partState(part('rollouts', ['ok', 'progressing']))).toBe('progressing');
    expect(partState(part('databases', ['ok', 'progressing', 'failing']))).toBe('failing');
    expect(partState(part('certificates', []))).toBe('none');
  });

  it('is unreadable where a kind it is read from was not read, never ok and never none', () => {
    expect(partState(part('certificates', [], true))).toBe('unreadable');
    expect(partState(part('certificates', ['ok'], true))).toBe('unreadable');
    expect(partState(part('rollouts', ['progressing'], true))).toBe('unreadable');
  });

  it('keeps a known failure beside a kind not read', () => {
    expect(partState(part('certificates', ['failing'], true))).toBe('failing');
  });
});

describe('the health of the application', () => {
  const healthy = [pods('healthy'), part('rollouts', ['ok']), part('certificates', ['ok']), part('databases', [])];

  it('is healthy where every part is ok or has nothing', () => {
    expect(pageHealth(healthy)).toBe('healthy');
  });

  it('is progressing during a rollout, never degraded: on its way is no fault', () => {
    expect(pageHealth([pods('healthy'), part('rollouts', ['progressing'])])).toBe('progressing');
    // Pods short mid-rollout: the server reads them progressing.
    expect(pageHealth([pods('progressing'), part('rollouts', ['progressing'])])).toBe('progressing');
  });

  it('is degraded where a rollout meets a real fault', () => {
    expect(pageHealth([pods('progressing'), part('rollouts', ['failing'])])).toBe('degraded');
    expect(pageHealth([pods('degraded'), part('rollouts', ['progressing'])])).toBe('degraded');
  });

  it('is unknown before progressing: a part not read may hide a fault', () => {
    expect(pageHealth([pods('progressing'), part('certificates', [], true)])).toBe('unknown');
  });

  it('is degraded where any part fails, whatever else is unread or stopped', () => {
    expect(pageHealth([pods('healthy'), part('certificates', ['failing'])])).toBe('degraded');
    expect(pageHealth([pods('degraded'), part('certificates', [], true)])).toBe('degraded');
    expect(pageHealth([pods('stopped'), part('databases', ['failing'])])).toBe('degraded');
  });

  it('is unknown where a part could not be read and none fails', () => {
    expect(pageHealth([pods('healthy'), part('certificates', [], true)])).toBe('unknown');
    expect(pageHealth([pods('unknown', [{ kind: 'Pod', state: 'denied' }]), part('rollouts', ['ok'])])).toBe('unknown');
  });

  it('is stopped where its pods are, and nothing fails', () => {
    expect(pageHealth([pods('stopped'), part('rollouts', ['ok'])])).toBe('stopped');
  });
});

describe("an application's address", () => {
  it('keeps a name with a slash, a space and a percent sign one segment', () => {
    expect(appPath('prod', { origin: 'argo', namespace: 'games', name: 'team/shop 100%' })).toBe(
      '/c/prod/apps/argo/games/team%2Fshop%20100%25',
    );
  });

  it('carries the namespaces beyond the one that scopes its name', () => {
    expect(appPath('prod', { origin: 'helm', namespace: 'shop', name: 'shop' }, ['shop', 'shop-db'])).toBe(
      '/c/prod/apps/helm/shop/shop?namespace=shop-db',
    );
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
    '/api/c/prod/namespaces': { body: { state: 'ok', items: [{ name: 'games' }] } },
    '/api/c/prod/settings/apps': { body: { enabled: true, writable: true } },
    ...extra,
  };
}

const NAME = 'team/shop 1';
const API = '/api/c/prod/apps/part-of/games/team%2Fshop%201';
const PAGE = '/c/prod/apps/part-of/games/team%2Fshop%201';

const DETAIL: AppDetail = {
  app: {
    name: NAME, origin: 'part-of', namespace: 'games', namespaces: ['games'], health: 'healthy',
    workloads: 1, ready: 2, desired: 2, cpu: '250m', memory: '512 MiB', deployedAge: '3d',
  },
  components: [
    { kind: 'Service', namespace: 'games', name: 'web', resource: 'services', via: 'selector', state: 'LoadBalancer' },
    {
      kind: 'Deployment', namespace: 'games', name: 'web', resource: 'deployments', via: 'claim', ready: 2, desired: 2,
      images: ['ghcr.io/shop/web:1.4'], chart: 'shop-1.4.2',
      check: { kind: 'Deployment', namespace: 'games', name: 'web', state: 'ok' },
    },
    { kind: 'Secret', namespace: 'games', name: 'web-creds', resource: 'secrets', via: 'reference' },
    {
      kind: 'Certificate', namespace: 'games', name: 'web', resource: 'certificates.cert-manager.io', via: 'reference',
      state: 'Ready', check: { kind: 'Certificate', namespace: 'games', name: 'web', state: 'ok', text: 'Ready' },
    },
    { kind: 'Cluster', namespace: 'games', name: 'op', via: 'namespace', ready: 1, desired: 1 },
  ],
  health: [
    { part: 'pods', health: 'healthy', items: [{ kind: 'Deployment', namespace: 'games', name: 'web', state: 'ok', text: '2/2' }] },
    { part: 'rollouts', items: [{ kind: 'Deployment', namespace: 'games', name: 'web', state: 'ok' }] },
    { part: 'certificates', items: [{ kind: 'Certificate', namespace: 'games', name: 'web', state: 'ok', text: 'Ready' }] },
    { part: 'databases', items: [] },
  ],
  entries: [
    { text: 'shop.example.com', href: 'https://shop.example.com', kind: 'Ingress', name: 'web' },
    { text: '10.0.40.11:443', kind: 'Service', name: 'web' },
  ],
};

/** The same application, its Certificates and NetworkPolicies withheld from
 *  the person. */
const WITHHELD: AppDetail = {
  ...DETAIL,
  components: DETAIL.components.filter((c) => c.kind !== 'Certificate'),
  health: DETAIL.health.map((check) =>
    check.part === 'certificates'
      ? { part: 'certificates', items: [], unread: [{ kind: 'Certificate', state: 'denied', note: 'certificates is forbidden' }] }
      : check,
  ),
  unread: [
    { kind: 'NetworkPolicy', state: 'denied', note: 'networkpolicies is forbidden' },
    { kind: 'Certificate', state: 'denied', note: 'certificates is forbidden' },
  ],
};

function page(): HTMLElement {
  const element = document.getElementById('page');
  if (element === null) throw new Error('#page is missing');
  return element;
}

function asked(): string[] {
  const urls: string[] = [];
  const stubbed = globalThis.fetch;
  vi.stubGlobal('fetch', (input: RequestInfo | URL) => {
    urls.push(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url);
    return stubbed(input);
  });
  return urls;
}

describe('the page of one application', () => {
  it('reads the application its address names, a slash and a space in the name kept', async () => {
    stubFetch(shell({ [API]: { body: { state: 'ok', data: DETAIL } } }));
    const urls = asked();
    mountApp(PAGE);
    await waitFor(() => {
      expect(page().querySelector('[data-component]')).not.toBeNull();
    });
    expect(urls).toContain(API);
    expect(page().querySelector('[data-page-header] h1')?.textContent).toContain(NAME);
  });

  it('links each component to its own page, and draws a Secret by name alone', async () => {
    stubFetch(shell({ [API]: { body: { state: 'ok', data: DETAIL } } }));
    mountApp(PAGE);
    const rows = await waitFor(() => {
      const found = [...page().querySelectorAll<HTMLElement>('[data-component]')];
      if (found.length === 0) throw new Error('no component');
      return found;
    });
    // Workloads first, then what reaches them, what they keep and guard.
    expect(rows.map((row) => row.dataset['component'])).toEqual([
      'Deployment/games/web',
      'Cluster/games/op',
      'Service/games/web',
      'Secret/games/web-creds',
      'Certificate/games/web',
    ]);
    const link = (id: string) => page().querySelector(`[data-component="${id}"] [data-component-link]`)?.getAttribute('href');
    expect(link('Deployment/games/web')).toBe('/c/prod/deployments/games/web');
    expect(link('Certificate/games/web')).toBe('/c/prod/certificates.cert-manager.io/games/web');
    // A controller the console has no page for: its name, no link.
    expect(link('Cluster/games/op')).toBeUndefined();
    const secret = page().querySelector('[data-component="Secret/games/web-creds"]');
    expect(secret?.querySelector('[data-component-status]')?.textContent).toBe('—');
    expect(page().querySelector('[data-image="ghcr.io/shop/web:1.4"]')).not.toBeNull();
    expect(page().querySelector('[data-chart="shop-1.4.2"]')).not.toBeNull();
    expect(page().querySelector('[data-usage="cpu"]')?.textContent).toBe('250m');
    expect(page().querySelector('[data-entry="Ingress"] a')?.getAttribute('href')).toBe('https://shop.example.com');
    expect(page().querySelector('[data-entry="Service"] a')).toBeNull();
    expect(page().querySelector('[data-app-health]')?.getAttribute('data-app-health')).toBe('healthy');
    // No verb offered: no control drawn.
    expect(page().querySelector('[data-app-actions]')).toBeNull();
  });

  it('draws a part the person may not read as unreadable, apart from healthy and from failing', async () => {
    stubFetch(shell({ [API]: { body: { state: 'ok', data: WITHHELD } } }));
    mountApp(PAGE);
    const certificates = await waitFor(() => {
      const found = page().querySelector<HTMLElement>('[data-part="certificates"]');
      if (found === null) throw new Error('no certificates part');
      return found;
    });
    expect(certificates.dataset['partState']).toBe('unreadable');
    expect(certificates.textContent).toContain('unreadable');
    expect(certificates.querySelector('[role="img"]')?.className).toContain('border-dashed');
    expect(certificates.querySelector('[role="img"]')?.className).not.toContain('bg-ok');
    expect(certificates.querySelector('[role="img"]')?.className).not.toContain('bg-bad');
    expect(certificates.querySelector('dd')?.getAttribute('title')).toContain('Certificate: denied');
    expect(page().querySelector('[data-part="databases"]')?.getAttribute('data-part-state')).toBe('none');
    expect(page().querySelector('[data-app-health]')?.getAttribute('data-app-health')).toBe('unknown');
    // A kind not read is a row of its own, never missing in silence.
    const policy = page().querySelector('[data-component-unread="NetworkPolicy"] [data-unreadable]');
    expect(policy?.getAttribute('title')).toContain('NetworkPolicy: denied');
    expect(page().querySelector('[data-partial="page"]')).not.toBeNull();
  });

  it('draws a failing part as degraded', async () => {
    const failing: AppDetail = {
      ...DETAIL,
      health: DETAIL.health.map((check) =>
        check.part === 'certificates'
          ? { ...check, items: [{ kind: 'Certificate', namespace: 'games', name: 'web', state: 'failing', text: 'Not ready' }] }
          : check,
      ),
    };
    stubFetch(shell({ [API]: { body: { state: 'ok', data: failing } } }));
    mountApp(PAGE);
    await waitFor(() => {
      expect(page().querySelector('[data-app-health]')?.getAttribute('data-app-health')).toBe('degraded');
    });
    expect(page().querySelector('[data-part="certificates"]')?.getAttribute('data-part-state')).toBe('failing');
  });

  it('draws pods short mid-rollout as progressing, the page too, and says how few pods were measured', async () => {
    const rolling: AppDetail = {
      ...DETAIL,
      app: { ...DETAIL.app, health: 'progressing', ready: 1, measured: 1, pods: 2 },
      components: DETAIL.components.map((c) =>
        c.kind === 'Deployment'
          ? { ...c, ready: 1, pods: 'progressing', check: { kind: 'Deployment', namespace: 'games', name: 'web', state: 'progressing', text: '1/2 updated' } }
          : c,
      ),
      health: DETAIL.health.map((check) =>
        check.part === 'pods'
          ? { ...check, health: 'progressing', items: [{ kind: 'Deployment', namespace: 'games', name: 'web', state: 'progressing', text: '1/2' }] }
          : check.part === 'rollouts'
            ? { ...check, items: [{ kind: 'Deployment', namespace: 'games', name: 'web', state: 'progressing', text: '1/2 updated' }] }
            : check,
      ),
    };
    stubFetch(shell({ [API]: { body: { state: 'ok', data: rolling } } }));
    mountApp(PAGE);
    await waitFor(() => {
      expect(page().querySelector('[data-app-health]')?.getAttribute('data-app-health')).toBe('progressing');
    });
    expect(page().querySelector('[data-part="pods"]')?.getAttribute('data-part-state')).toBe('progressing');
    expect(page().querySelector('[data-part="pods"] [role="img"]')?.className).toContain('bg-accent');
    const status = page().querySelector('[data-component="Deployment/games/web"] [data-component-status]');
    expect(status?.firstElementChild?.className).toContain('text-accent');
    const usage = page().querySelector('[data-usage="cpu"] [data-usage-partial]');
    expect(usage?.closest('[data-detail-tip]')?.querySelector('button')?.title).toBe('1 of 2 pods measured');
  });

  it('says an application that is not there is not there', async () => {
    stubFetch(
      shell({
        [API]: { body: { state: 'absent', reason: { code: 'no_such_object', message: 'no application team/shop 1' } } },
      }),
    );
    mountApp(PAGE);
    await waitFor(() => {
      expect(page().textContent).toContain('no application team/shop 1');
    });
    expect(page().querySelector('[data-component]')).toBeNull();
  });
});

describe('the page of an address no application has', () => {
  it('draws no such application at once, never a read that does not end', async () => {
    stubFetch(shell({}));
    const urls = asked();
    mountApp('/c/prod/apps/bogus/default/web');
    await waitFor(() => {
      expect(page().querySelector('[data-state="absent"]')?.textContent).toContain('No such application');
    });
    expect(page().textContent).not.toContain('Reading');
    expect(urls.some((url) => url.startsWith('/api/c/prod/apps/'))).toBe(false);
  });
});

describe('the page of one application while Applications is off', () => {
  it('draws one line and asks nothing of the cluster', async () => {
    stubFetch(
      shell({
        '/api/c/prod/settings/apps': { body: { enabled: false, writable: true } },
        [API]: { body: { state: 'ok', data: DETAIL } },
      }),
    );
    const urls = asked();
    mountApp(PAGE);
    await waitFor(() => {
      expect(page().querySelector('[data-apps-off]')?.textContent).toBe('Not enabled');
    });
    expect(urls.some((url) => url.startsWith('/api/c/prod/apps'))).toBe(false);
  });
});

const STOP_PLAN = {
  token: 'tok-1',
  expiresAt: '2999-01-01T00:00:00Z',
  expiresIn: 120,
  facts: {
    verb: 'stop',
    count: 2,
    destructive: true,
    button: 'Stop 2',
    confirmation: { kind: 'acknowledge' },
    precondition: '0123456789abcdef',
    targets: [
      { kind: 'Deployment', namespace: 'games', name: 'web', before: '3', after: '0' },
      { kind: 'CronJob', namespace: 'games', name: 'backup', before: 'active', after: 'suspended' },
      {
        kind: 'DaemonSet', namespace: 'games', name: 'exporter', before: '2/2', after: 'left running', left: true,
        note: 'a DaemonSet has no replica count: it runs one pod per node',
      },
    ],
  },
};

const PARTIAL = {
  succeeded: 1,
  failed: 1,
  summary: 'Stopped 1 of 2: partial.',
  results: [
    { target: { kind: 'Deployment', namespace: 'games', name: 'web' }, ok: true },
    {
      target: { kind: 'CronJob', namespace: 'games', name: 'backup' }, ok: false,
      reason: { code: 'no_such_object', message: 'this cronjob no longer exists' },
    },
  ],
};

describe("an application's Stop and Start", () => {
  const offered: AppDetail = {
    ...DETAIL,
    actions: [{ verb: 'stop', label: 'Stop', permitted: true, destructive: true, irreversible: false }],
  };

  it('confirms every object with its before and after, then reports a partial result as partial', async () => {
    stubFetch(
      shell({
        [API]: { body: { state: 'ok', data: offered } },
        [`${API}/preview`]: { body: STOP_PLAN },
        [`${API}/act`]: { body: PARTIAL },
      }),
    );
    const urls = asked();
    mountApp(PAGE);
    const stop = await waitFor(() => {
      const found = page().querySelector<HTMLButtonElement>('[data-app-switch="stop"] button');
      if (found === null) throw new Error('no Stop');
      return found;
    });
    fireEvent.click(stop);
    const table = await waitFor(() => {
      const found = document.querySelector('[data-plan-changes]');
      if (found === null) throw new Error('no plan');
      return found;
    });
    const rows = [...table.querySelectorAll<HTMLElement>('tbody tr')];
    expect(rows.map((row) => row.textContent)).toEqual([
      'Deployment web3 → 0',
      'CronJob backupactive → suspended',
      'DaemonSet exporter2/2 · left running',
    ]);
    expect(rows[2]?.dataset['change']).toBe('left');
    expect(rows[2]?.title).toContain('one pod per node');
    expect(urls).toContain(`${API}/preview`);

    const commit = [...document.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent === 'Stop 2');
    expect(commit).toBeDefined();
    if (commit !== undefined) fireEvent.click(commit);
    await waitFor(() => {
      expect(document.body.textContent).toContain('Stopped 1 of 2: partial.');
    });
    expect(urls).toContain(`${API}/act`);
    expect(document.querySelector('[data-refusal="no_such_object"]')).not.toBeNull();
  });

  it('draws a refused Stop disabled with its reason, and a press asks the server nothing', async () => {
    const refused: AppDetail = {
      ...DETAIL,
      actions: [
        {
          verb: 'stop', label: 'Stop', permitted: false, destructive: true, irreversible: false,
          reason: { code: 'not_supported_here', message: 'Argo CD Application argocd/shop has selfHeal: it would put Deployment web back' },
        },
      ],
    };
    stubFetch(shell({ [API]: { body: { state: 'ok', data: refused } } }));
    const urls = asked();
    mountApp(PAGE);
    const stop = await waitFor(() => {
      const found = page().querySelector<HTMLButtonElement>('[data-app-switch="stop"] button');
      if (found === null) throw new Error('no Stop');
      return found;
    });
    expect(stop.getAttribute('aria-disabled')).toBe('true');
    fireEvent.click(stop);
    expect(page().querySelector('[data-app-reason]')?.textContent).toContain('selfHeal');
    expect(page().querySelector('[data-app-reason]')?.className).not.toContain('sr-only');
    // A preview would be asked on the next turn of the event loop: wait for it.
    await new Promise((resolve) => setTimeout(resolve, 100));
    expect(urls.some((url) => url.endsWith('/preview'))).toBe(false);
  });
});
