import { waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { resetKeyboardStack } from '../../keyboard/stack';
import { setKindsMemory } from '../../shell/kindsMemory';
import { resetNamespaceMemory } from '../../shell/namespaceMemory';
import { resetNavMemory } from '../../shell/navMemory';
import { mountApp, stubFetch } from '../../testing/harness';
import type { GroupKind } from './data';

afterEach(() => {
  vi.unstubAllGlobals();
  resetKeyboardStack();
  resetNamespaceMemory();
  resetNavMemory();
  setKindsMemory({ showUnused: false, favourites: {} });
  localStorage.clear();
});

const reason = (message: string) => ({ code: 'forbidden', message });
const kind = (total: number, more: Partial<GroupKind> = {}) => ({
  state: 'ok',
  data: { total, more: false, wrong: [], ...more } satisfies GroupKind,
});
const entry = (text: string, slug: string) => ({ text, href: `/c/prod/${slug}`, namespaced: true });
const down = {
  kind: { text: 'Deployment' },
  scope: { text: 'shop' },
  object: { text: 'checkout', href: '/c/prod/deployments/shop/checkout' },
  detail: '0 of 1 replicas ready · CrashLoopBackOff',
  tone: 'bad',
  age: '3d',
};

function cluster(page: Record<string, unknown>, occupancy: Record<string, { state: string }> = {}) {
  return {
    '/api/session': { body: { identity: 'alice', idleExpiresAt: '2999-01-01T00:00:00Z', absoluteExpiresAt: '2999-01-01T00:00:00Z' } },
    '/api/clusters': { body: { state: 'ok', items: [{ name: 'prod', label: 'prod', state: 'ok' }] } },
    '/api/c/prod/extensions': { body: { state: 'empty', items: [] } },
    '/api/c/prod/nav': {
      body: {
        state: 'ok',
        data: {
          groups: [
            {
              key: 'workloads',
              label: 'Workloads',
              deferred: false,
              items: [entry('Deployments', 'deployments'), entry('Jobs', 'jobs'), entry('Pods', 'pods')],
            },
          ],
        },
      },
    },
    '/api/c/prod/nav/occupancy': { body: { state: 'ok', data: { kinds: occupancy } } },
    '/api/c/prod/namespaces': { body: { state: 'ok', items: [{ name: 'shop' }, { name: 'web' }] } },
    '/api/c/prod/groups/workloads': {
      body: { state: 'ok', data: { collectedAt: '2026-12-28T00:00:00Z', trouble: { state: 'empty', items: [] }, partial: false, ...page } },
    },
  };
}

async function open(
  routes: ReturnType<typeof cluster>,
  at = '/c/prod/group/workloads',
  asked: string[] = [],
): Promise<HTMLElement> {
  stubFetch(routes);
  const answer = globalThis.fetch;
  vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
    asked.push(input);
    return answer(input, init);
  });
  mountApp(at);
  return waitFor(() => {
    const page = document.querySelector<HTMLElement>('[data-group-page]');
    if (page?.querySelector('[data-kind-tile]') == null) throw new Error('no tile yet');
    return page;
  });
}

const tile = (page: HTMLElement, slug: string) => page.querySelector(`[data-kind-tile="${slug}"]`);
const fine = (page: HTMLElement) => page.querySelector('[data-group-fine]');

describe("the page of one of the menu's headings", () => {
  it('gives each kind its count and what is wrong with it', async () => {
    const page = await open(
      cluster({
        kinds: { deployments: kind(12, { wrong: [{ count: 2, word: 'not ready', tone: 'bad' }] }), jobs: kind(3), pods: kind(1500, { more: true }) },
        trouble: { state: 'ok', items: [down] },
      }),
    );
    expect(tile(page, 'deployments')?.textContent).toBe('Deployments12Failing2 not ready');
    expect(tile(page, 'pods')?.textContent).toBe('Pods≥ 1,500');
    expect(page.textContent).toContain('0 of 1 replicas ready · CrashLoopBackOff');
    // The list has the page to itself: the kind and the namespace are columns.
    expect([...page.querySelectorAll('th')].map((one) => one.textContent)).toEqual(['State', 'Namespace', 'Name', 'Kind', 'Namespace', 'What', 'Since']);
    expect(fine(page)).toBeNull();
  });

  it('says a refused kind is refused, never zero, and does not call the group well', async () => {
    const page = await open(
      cluster({ partial: true, kinds: { deployments: { state: 'forbidden', reason: reason('no list on deployments') }, jobs: kind(0), pods: kind(4) } }),
    );
    expect(tile(page, 'deployments')?.textContent).toBe('DeploymentsRefused');
    expect(tile(page, 'deployments')?.querySelector('[title="no list on deployments"]')).not.toBeNull();
    expect(tile(page, 'jobs')?.textContent).toBe('Jobs0');
    expect(fine(page)).toBeNull();
  });

  it('says nothing is in trouble only of a page read whole', async () => {
    const kinds = { deployments: kind(2), jobs: kind(0), pods: kind(4) };
    expect(fine(await open(cluster({ kinds })))).not.toBeNull();
    document.body.replaceChildren();
    expect(fine(await open(cluster({ kinds, accessNote: 'Only the namespaces you may read.' })))).toBeNull();
  });

  it('says a suspension in gray, with no dot', async () => {
    const page = await open(cluster({ kinds: { deployments: kind(2), jobs: kind(6, { note: '1 suspended' }), pods: kind(4) } }));
    expect(tile(page, 'jobs')?.textContent).toBe('Jobs61 suspended');
    expect(tile(page, 'jobs')?.querySelector('[data-tone]')).toBeNull();
    expect(fine(page)).not.toBeNull();
  });

  it('draws the Network page with the kinds a cluster adds to its heading, and dates only what has a date', async () => {
    const routes = 'httproutes.gateway.networking.k8s.io';
    const base = cluster({ kinds: {} });
    const page = await open(
      {
        ...base,
        '/api/c/prod/nav': {
          body: { state: 'ok', data: { groups: [{ key: 'network', label: 'Network', deferred: false, items: [entry('Services', 'services'), entry('HTTPRoutes', routes)] }] } },
        },
        '/api/c/prod/groups/network': {
          body: {
            state: 'ok',
            data: {
              collectedAt: '2026-12-28T00:00:00Z',
              kinds: { services: kind(3, { wrong: [{ count: 1, word: 'no endpoint', tone: 'bad' }] }), [routes]: kind(2) },
              trouble: {
                state: 'ok',
                items: [
                  { kind: { text: 'HTTPRoute' }, scope: { text: 'media' }, object: { text: 'upload' }, detail: 'BackendNotFound', tone: 'bad', age: '4h', since: '2026-12-27T20:00:00Z' },
                  { kind: { text: 'Service' }, scope: { text: 'shop' }, object: { text: 'checkout', href: '/c/prod/services/shop/checkout' }, detail: 'No pod selected', tone: 'bad' },
                ],
              },
            },
          },
        },
      } as unknown as ReturnType<typeof cluster>,
      '/c/prod/group/network',
    );
    expect(tile(page, routes)?.textContent).toBe('HTTPRoutes2');
    expect(tile(page, 'services')?.textContent).toBe('Services3Failing1 no endpoint');
    const cells = [...page.querySelectorAll('tbody td')];
    expect(cells.at(-1)?.textContent).toBe('—');
    expect(page.querySelector('table')?.getAttribute('aria-label')).toBe('What is not in the state it should be in');
  });

  it('draws the Access Control page with a binding that is in no namespace', async () => {
    const base = cluster({ kinds: {} });
    const page = await open(
      {
        ...base,
        '/api/c/prod/nav': {
          body: { state: 'ok', data: { groups: [{ key: 'access-control', label: 'Access Control', deferred: false, items: [entry('ClusterRoleBindings', 'clusterrolebindings')] }] } },
        },
        '/api/c/prod/groups/access-control': {
          body: {
            state: 'ok',
            data: {
              collectedAt: '2026-12-28T00:00:00Z',
              kinds: { clusterrolebindings: kind(4, { note: '1 to cluster-admin' }) },
              trouble: {
                state: 'ok',
                items: [
                  {
                    kind: { text: 'ClusterRoleBinding' },
                    scope: { text: '—' },
                    object: { text: 'legacy', href: '/c/prod/clusterrolebindings/legacy' },
                    detail: 'ClusterRole metrics-v1 not found',
                    tone: 'warn',
                  },
                ],
              },
            },
          },
        },
      } as unknown as ReturnType<typeof cluster>,
      '/c/prod/group/access-control',
    );
    expect(tile(page, 'clusterrolebindings')?.textContent).toBe('ClusterRoleBindings41 to cluster-admin');
    expect(page.querySelector('[data-kind-column]')?.textContent).toBe('ClusterRoleBinding');
    expect(page.querySelector('tbody a[href="/c/prod/clusterrolebindings/legacy"]')?.textContent).toBe('legacy');
    expect(page.querySelector('[data-why]')?.textContent).toBe('ClusterRole metrics-v1 not found');
    // No row has a date nor a namespace, so there is no column of dashes for
    // either; the first `Namespace` is a phone's.
    expect([...page.querySelectorAll('th')].map((one) => one.textContent)).toEqual(['State', 'Namespace', 'Name', 'Kind', 'What']);
    // Nor a dash on a phone, before what is wrong: it is only heard.
    const phone = [...page.querySelectorAll('tbody td.md\\:hidden')];
    expect(phone.map((one) => [one.textContent, one.classList.contains('max-md:sr-only')])).toEqual([['—', true]]);
  });

  const apiGroups = (page: string, data: unknown, menu: Record<string, unknown> = {}, occupancy: Record<string, { state: string }> = {}) => {
    const base = cluster({ kinds: {} }, occupancy);
    const custom = { key: 'custom-resources', label: 'Custom Resources', deferred: true, items: [] };
    return {
      ...base,
      '/api/c/prod/nav': { body: { state: 'ok', data: { groups: [custom] } } },
      '/api/c/prod/nav/custom-resources': {
        body: {
          state: 'ok',
          data: {
            ...custom,
            ...menu,
            deferred: false,
            groups: [
              { key: 'cert-manager.io', label: 'cert-manager.io', deferred: false, items: [entry('Certificates', 'certificates.cert-manager.io')] },
              { key: 'keda.sh', label: 'keda.sh', deferred: false, items: [entry('ScaledObjects', 'scaledobjects.keda.sh'), entry('ScaledJobs', 'scaledjobs.keda.sh')] },
            ],
          },
        },
      },
      [`/api/c/prod/groups/${page}`]: { body: { state: 'ok', data } },
    } as unknown as ReturnType<typeof cluster>;
  };
  const fineTrouble = { collectedAt: '2026-12-28T00:00:00Z', trouble: { state: 'empty', items: [] }, partial: false };

  it('draws a tile per API group on Custom Resources, each opening its own page', async () => {
    const page = await open(apiGroups('custom-resources', { ...fineTrouble, kinds: { 'cert-manager.io': kind(1), 'keda.sh': kind(2) } }), '/c/prod/group/custom-resources');
    expect(tile(page, 'cert-manager.io')?.textContent).toBe('cert-manager.io1 kind');
    expect(tile(page, 'keda.sh')?.textContent).toBe('keda.sh2 kinds');
    expect(tile(page, 'keda.sh')?.querySelector('a')?.getAttribute('href')).toBe('/c/prod/group/keda.sh');
    // Definitions are in no namespace: there is none to choose.
    expect(page.textContent).not.toContain('All namespaces');
    // The objects are counted and not judged: only the definitions are well.
    expect(fine(page)?.textContent).toContain('No definition in trouble');
  });

  it.each([
    ['the menu leaves kinds out', { accessNote: 'Only the kinds you may list.' }, false],
    ['the page may hold more', {}, true],
  ])('does not call the definitions well where %s', async (_, menu, partial) => {
    const kinds = { 'cert-manager.io': kind(1), 'keda.sh': kind(2) };
    const page = await open(apiGroups('custom-resources', { ...fineTrouble, partial, kinds }, menu), '/c/prod/group/custom-resources');
    expect(tile(page, 'keda.sh')).not.toBeNull();
    expect(fine(page)).toBeNull();
  });

  it('says the note of the heading', async () => {
    const page = await open(apiGroups('custom-resources', { ...fineTrouble, kinds: { 'keda.sh': kind(2) } }, { note: 'Two groups did not answer.' }), '/c/prod/group/custom-resources');
    expect(page.textContent).toContain('Two groups did not answer.');
  });

  it('leaves out the kinds and the groups the menu leaves out', async () => {
    const none = { 'certificates.cert-manager.io': { state: 'none' }, 'scaledjobs.keda.sh': { state: 'none' }, 'scaledobjects.keda.sh': { state: 'some' } };
    const groups = await open(apiGroups('custom-resources', { ...fineTrouble, kinds: { 'cert-manager.io': kind(1), 'keda.sh': kind(2) } }, {}, none), '/c/prod/group/custom-resources');
    await waitFor(() => expect(tile(groups, 'cert-manager.io')).toBeNull());
    expect(tile(groups, 'keda.sh')).not.toBeNull();
    document.body.replaceChildren();
    const kinds = await open(apiGroups('keda.sh', { ...fineTrouble, kinds: { 'scaledobjects.keda.sh': kind(7), 'scaledjobs.keda.sh': kind(0) } }, {}, none), '/c/prod/group/keda.sh');
    await waitFor(() => expect(tile(kinds, 'scaledjobs.keda.sh')).toBeNull());
    expect(tile(kinds, 'scaledobjects.keda.sh')).not.toBeNull();
  });

  it('breaks the long name of a definition after a dot on a phone, and cuts no other', async () => {
    const row = (name: string) => ({ kind: { text: 'CustomResourceDefinition' }, scope: { text: '—' }, object: { text: name }, detail: 'Deleting', tone: 'warn', age: '6h' });
    const trouble = { state: 'ok', items: [row('kafkarebalances.kafka.strimzi.io'), row('widgets.example.com')] };
    const page = await open(apiGroups('custom-resources', { ...fineTrouble, trouble, kinds: { 'keda.sh': kind(2) } }), '/c/prod/group/custom-resources');
    const names = [...page.querySelectorAll('tbody tr')].map((line) => line.querySelector('[title*="CustomResourceDefinition "]'));
    expect(names.map((one) => one?.textContent)).toEqual(['kafkarebalances.kafka.strimzi.io', 'widgets.example.com']);
    expect(names.map((one) => one?.querySelectorAll('wbr').length)).toEqual([3, 0]);
    expect(names.map((one) => one?.classList.contains('truncate'))).toEqual([false, true]);
  });

  it('draws the kinds of one API group, under Custom Resources in the menu', async () => {
    const asked: string[] = [];
    const page = await open(
      apiGroups('keda.sh', { ...fineTrouble, kinds: { 'scaledobjects.keda.sh': kind(7), 'scaledjobs.keda.sh': kind(1) } }),
      '/c/prod/group/keda.sh?namespace=shop',
      asked,
    );
    expect(page.querySelector('h1')?.textContent).toBe('keda.sh');
    expect(tile(page, 'scaledobjects.keda.sh')?.textContent).toBe('ScaledObjects7');
    expect(tile(page, 'certificates.cert-manager.io')).toBeNull();
    expect(fine(page)?.textContent).toContain('No definition in trouble');
    expect(asked.filter((one) => one.includes('/groups/'))).toEqual(['/api/c/prod/groups/keda.sh']);
    const link = document.querySelector('#menu [data-group="custom-resources"] [data-group-link]');
    expect(link?.parentElement?.parentElement?.className).toContain('border-accent');
  });

  it('is opened from the menu by the headings Configuration and Access Control', async () => {
    const base = cluster({ kinds: {} });
    const headings = [
      { key: 'configuration', label: 'Configuration', deferred: false, items: [entry('Secrets', 'secrets')] },
      { key: 'access-control', label: 'Access Control', deferred: false, items: [entry('Roles', 'roles')] },
    ];
    await open({
      ...base,
      '/api/c/prod/nav': { body: { state: 'ok', data: { groups: [...base['/api/c/prod/nav'].body.data.groups, ...headings] } } },
    });
    for (const { key } of headings) {
      expect(document.querySelector(`[data-group="${key}"] [data-group-link]`)?.getAttribute('href')).toBe(`/c/prod/group/${key}`);
    }
  });

  it('keeps the column of dates where the only one with a date is a page further', async () => {
    const undated = (n: number) => ({ ...down, object: { text: `checkout-${String(n)}` }, age: undefined });
    const items = [...Array.from({ length: 10 }, (_, n) => undated(n)), down];
    const page = await open(cluster({ kinds: { deployments: kind(20) }, trouble: { state: 'ok', items } }));
    expect(page.querySelectorAll('tbody tr')).toHaveLength(10);
    expect([...page.querySelectorAll('th')].at(-1)?.textContent).toBe('Since');
    // A dash in each row, or the cells would be one column to the left.
    expect([...page.querySelectorAll('tbody tr')].map((row) => row.lastElementChild?.textContent)).toEqual(items.slice(0, 10).map(() => '—'));
  });

  it('leaves out the kinds the menu leaves out', async () => {
    const page = await open(
      cluster({ kinds: { deployments: kind(2), jobs: kind(0), pods: kind(4) } }, { jobs: { state: 'none' }, pods: { state: 'some' } }),
    );
    await waitFor(() => expect(tile(page, 'jobs')).toBeNull());
    expect(tile(page, 'pods')).not.toBeNull();
  });

  it('asks for the namespaces of the address, and its tiles keep them', async () => {
    const asked: string[] = [];
    const page = await open(
      cluster({ kinds: { deployments: kind(1), jobs: kind(0), pods: kind(1) } }),
      '/c/prod/group/workloads?namespace=shop',
      asked,
    );
    expect(asked.filter((one) => one.includes('/groups/'))).toEqual(['/api/c/prod/groups/workloads?namespace=shop']);
    expect(tile(page, 'pods')?.querySelector('a')?.getAttribute('href')).toBe('/c/prod/pods?namespace=shop');
  });

  it('says a kind that failed was not read, and why on hover', async () => {
    const page = await open(
      cluster({ kinds: { deployments: kind(2), jobs: { state: 'unreachable', reason: { code: 'unreachable', message: 'no answer in 5s' } }, pods: kind(4) } }),
    );
    expect(tile(page, 'jobs')?.textContent).toBe('JobsNot read');
    expect(tile(page, 'jobs')?.querySelector('[title="no answer in 5s"]')).not.toBeNull();
    expect(fine(page)).toBeNull();
  });

  it('says in gray what was stopped on purpose, and does not count it', async () => {
    const stopped = { ...down, detail: 'Stopped', tone: 'muted' };
    const kinds = { deployments: kind(2), jobs: kind(0), pods: kind(4) };
    const both = await open(cluster({ kinds, trouble: { state: 'ok', items: [down, stopped] } }));
    expect(both.textContent).toMatch(/Not in the state it should be in\s*1(?!\d)/);
    expect(fine(both)).toBeNull();
    expect([...both.querySelectorAll('tbody [data-tone]')].map((one) => one.getAttribute('data-tone'))).toEqual(['bad', 'muted']);
    expect([...both.querySelectorAll('[data-why]')].map((one) => one.classList.contains('text-muted'))).toEqual([false, true]);
    document.body.replaceChildren();

    const alone = await open(cluster({ kinds, trouble: { state: 'ok', items: [stopped, stopped] } }));
    expect(alone.textContent).toMatch(/Stopped\s*2(?!\d)/);
    expect(alone.textContent).not.toContain('Not in the state it should be in');
    expect(fine(alone)).not.toBeNull();
  });

  it('names the list for who hears it, by what it holds', async () => {
    const stopped = { kind: { text: 'Service' }, scope: { text: 'shop' }, object: { text: 'web' }, detail: 'Stopped', tone: 'muted' };
    const base = cluster({ kinds: {} });
    const named = async (items: unknown[]) => {
      document.body.replaceChildren();
      const page = await open(
        {
          ...base,
          '/api/c/prod/nav': { body: { state: 'ok', data: { groups: [{ key: 'network', label: 'Network', deferred: false, items: [entry('Services', 'services')] }] } } },
          '/api/c/prod/groups/network': {
            body: { state: 'ok', data: { collectedAt: '2026-12-28T00:00:00Z', partial: false, kinds: { services: kind(3) }, trouble: { state: 'ok', items } } },
          },
        } as unknown as ReturnType<typeof cluster>,
        '/c/prod/group/network',
      );
      return page.querySelector('table')?.getAttribute('aria-label');
    };
    expect(await named([stopped])).toBe('What is stopped');
    expect(await named([{ ...stopped, detail: 'No pod selected', tone: 'bad' }, stopped])).toBe('What is not in the state it should be in');
  });

  it('counts at least what is in trouble only where a kind it comes from is missing', async () => {
    const kinds = { deployments: kind(2), jobs: { state: 'forbidden', reason: reason('no') }, pods: kind(4) };
    const trouble = { state: 'ok', items: [down] };
    const count = (page: HTMLElement) =>
      [...page.querySelectorAll('section')].find((one) => one.textContent.includes('Not in the state'))?.textContent ?? '';
    expect(count(await open(cluster({ kinds, trouble, partial: true })))).toContain('≥ 1');
    document.body.replaceChildren();
    const page = await open(cluster({ kinds, trouble }));
    expect(count(page)).toContain('checkout');
    expect(count(page)).not.toContain('≥');
  });

  it('puts the namespace and the kind of a row in their columns', async () => {
    const page = await open(cluster({ kinds: { deployments: kind(2) }, trouble: { state: 'ok', items: [down] } }));
    const cells = [...page.querySelectorAll('tbody tr:first-child > *')].map((one) => one.textContent);
    expect(cells[3]).toBe('Deployment');
    expect(cells[4]).toBe('shop');
  });

  it('marks a page that holds only what the person may list', async () => {
    const page = await open(cluster({ kinds: { deployments: kind(2) }, accessNote: 'Counted where you may.' }));
    expect(page.querySelector('[title="Counted where you may."]')?.textContent).toBe('Your namespaces');
  });

  it('keeps an unused kind that is a favorite, or that the person asked to see', async () => {
    const kinds = { deployments: kind(2), jobs: kind(0), pods: kind(0) };
    const unused = { jobs: { state: 'none' }, pods: { state: 'none' } };
    const drawn = async (choice: object) => {
      setKindsMemory({ showUnused: false, favourites: {}, ...choice });
      document.body.replaceChildren();
      const page = await open(cluster({ kinds }, unused));
      const seen = () => ['jobs', 'pods'].filter((slug) => tile(page, slug) !== null);
      return { seen };
    };
    const none = await drawn({});
    await waitFor(() => expect(none.seen()).toEqual([]));
    const favorite = await drawn({ favourites: { prod: ['pods'] } });
    await waitFor(() => expect(favorite.seen()).toEqual(['pods']));
    // The kinds held are read by then: with the choice off, both are gone.
    const all = await drawn({ showUnused: true });
    await new Promise((done) => setTimeout(done, 50));
    expect(all.seen()).toEqual(['jobs', 'pods']);
  });

  it('says why it has no tiles where the menu could not be read', async () => {
    const routes = {
      ...cluster({ kinds: { deployments: kind(2) } }),
      '/api/c/prod/nav': { body: { state: 'unreachable', reason: { code: 'unreachable', message: 'the menu did not answer' } } },
    };
    stubFetch(routes);
    mountApp('/c/prod/group/workloads');
    await waitFor(() => expect(document.querySelector('[data-group-page]')?.textContent).toContain('the menu did not answer'));
  });

  it('reads the page again every 15 seconds', async () => {
    const asked: string[] = [];
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      await open(cluster({ kinds: { deployments: kind(2) } }), undefined, asked);
      const reads = () => asked.filter((one) => one.includes('/groups/')).length;
      expect(reads()).toBe(1);
      await vi.advanceTimersByTimeAsync(15_100);
      expect(reads()).toBe(2);
    } finally {
      vi.useRealTimers();
    }
  });
});
