import type { components } from '../ui/src/api/schema';
import { OVERVIEW_ANSWERS, OVERVIEW_CLUSTER as CLUSTER } from './overview.fixture';

type Schemas = components['schemas'];

/* The page of the Workloads heading, invented: two workloads down, one short, a
   kind refused, and a name longer than its column. */

const at = (slug: string) => `/c/${CLUSTER}/${slug}`;
const entry = (text: string, slug: string) => ({ text, href: at(slug), namespaced: true });
const nav = OVERVIEW_ANSWERS[`/api/c/${CLUSTER}/nav`] as { data: { groups: readonly { key: string }[] } };
const WORKLOADS = {
  key: 'workloads',
  label: 'Workloads',
  deferred: false,
  items: [
    entry('Deployments', 'deployments'),
    entry('StatefulSets', 'statefulsets'),
    entry('DaemonSets', 'daemonsets'),
    entry('Jobs', 'jobs'),
    entry('CronJobs', 'cronjobs'),
    entry('Pods', 'pods'),
  ],
};

const kind = (total: number, more: Partial<Schemas['GroupKind']> = {}) => ({
  state: 'ok',
  data: { total, more: false, wrong: [], ...more } satisfies Schemas['GroupKind'],
});
const row = (what: string, slug: string, scope: string, name: string, detail: string, tone: 'bad' | 'warn', age: string) => ({
  kind: { text: what },
  scope: { text: scope, href: `${at('pods')}?namespace=${scope}` },
  object: { text: name, href: `${at(slug)}/${scope}/${name}`, hint: `Open ${name}` },
  detail,
  tone,
  age,
  since: '2026-12-24T08:00:00Z',
});

const answers = (page: unknown): Readonly<Record<string, unknown>> => ({
  ...OVERVIEW_ANSWERS,
  [`/api/c/${CLUSTER}/nav`]: {
    ...nav,
    data: { ...nav.data, groups: nav.data.groups.map((one) => (one.key === 'workloads' ? WORKLOADS : one)) },
  },
  [`/api/c/${CLUSTER}/namespaces`]: { state: 'ok', items: [{ name: 'shop' }, { name: 'billing' }] },
  [`/api/c/${CLUSTER}/groups/workloads`]: { state: 'ok', data: page },
});

export const GROUP_AT = at('group/workloads');

export const GROUP_BUSY_ANSWERS = answers({
  collectedAt: '2026-12-28T08:00:00Z',
  kinds: {
    deployments: kind(148, { wrong: [{ count: 3, word: 'not ready', tone: 'bad' }] }),
    statefulsets: { state: 'forbidden', reason: { code: 'forbidden', message: 'You may not list statefulsets.' } },
    daemonsets: kind(11, { wrong: [{ count: 1, word: 'not on every node', tone: 'bad' }] }),
    jobs: kind(64, { wrong: [{ count: 9, word: 'failed', tone: 'bad' }] }),
    cronjobs: kind(22, { wrong: [{ count: 2, word: 'suspended', tone: 'warn' }] }),
    pods: kind(1204, {
      wrong: [
        { count: 14, word: 'crash looping', tone: 'bad' },
        { count: 3, word: 'pending', tone: 'warn' },
      ],
      note: '1123 running · 64 completed',
    }),
  },
  trouble: {
    state: 'ok',
    items: [
      row('Deployment', 'deployments', 'shop', 'checkout-api', '0 of 1 replicas ready · CrashLoopBackOff', 'bad', '3d'),
      row('Deployment', 'deployments', 'billing', 'invoice-render-with-a-name-longer-than-its-column-has-room-for', '0 of 4 replicas ready · ImagePullBackOff', 'bad', '6h'),
      ...Array.from({ length: 9 }, (_, i) => row('Job', 'jobs', 'reports', `nightly-export-${String(i + 1)}`, 'failed: BackoffLimitExceeded', 'bad', '2d')),
      row('Deployment', 'deployments', 'shop', 'search', '2 of 3 replicas ready', 'warn', '12m'),
      row('Pod', 'pods', 'tools', 'one-off-shell', 'Pending', 'warn', '4m'),
    ],
  },
});

export const GROUP_FINE_ANSWERS = answers({
  collectedAt: '2026-12-28T08:00:00Z',
  kinds: {
    deployments: kind(12),
    statefulsets: kind(3),
    daemonsets: kind(4),
    jobs: kind(0),
    cronjobs: kind(1),
    pods: kind(37, { note: '37 running' }),
  },
  trouble: { state: 'empty', items: [] },
});

/* The page of the Network heading, invented: Services with nothing behind them,
   an Ingress and two routes that lead nowhere, a load balancer still waiting. */
const GATEWAY = 'gateway.networking.k8s.io';
const NETWORK = {
  key: 'network',
  label: 'Network',
  deferred: false,
  items: [
    entry('Services', 'services'),
    entry('Ingresses', 'ingresses'),
    entry('EndpointSlices', 'endpointslices'),
    { ...entry('IngressClasses', 'ingressclasses'), namespaced: false },
    entry('NetworkPolicies', 'networkpolicies'),
    entry('Gateways', `gateways.${GATEWAY}`),
    entry('HTTPRoutes', `httproutes.${GATEWAY}`),
  ],
};
const undated = (what: string, slug: string, scope: string, name: string, detail: string, tone: 'bad' | 'warn') => {
  const { age: _age, since: _since, ...rest } = row(what, slug, scope, name, detail, tone, '');
  return rest;
};
const network = (page: unknown): Readonly<Record<string, unknown>> => ({
  ...OVERVIEW_ANSWERS,
  [`/api/c/${CLUSTER}/nav`]: { ...nav, data: { ...nav.data, groups: nav.data.groups.map((one) => (one.key === 'network' ? NETWORK : one)) } },
  [`/api/c/${CLUSTER}/namespaces`]: { state: 'ok', items: [{ name: 'shop' }, { name: 'billing' }] },
  [`/api/c/${CLUSTER}/groups/network`]: { state: 'ok', data: page },
});

export const NETWORK_AT = at('group/network');

export const NETWORK_BUSY_ANSWERS = network({
  collectedAt: '2026-12-28T08:00:00Z',
  kinds: {
    services: kind(318, {
      wrong: [
        { count: 4, word: 'no endpoint', tone: 'bad' },
        { count: 1, word: 'no address', tone: 'warn' },
      ],
    }),
    ingresses: kind(96, { wrong: [{ count: 2, word: 'no backend', tone: 'bad' }] }),
    endpointslices: kind(342),
    ingressclasses: kind(2),
    networkpolicies: kind(500, { more: true }),
    [`gateways.${GATEWAY}`]: kind(3),
    [`httproutes.${GATEWAY}`]: kind(41, {
      wrong: [
        { count: 1, word: 'no backend', tone: 'bad' },
        { count: 1, word: 'not accepted', tone: 'bad' },
      ],
    }),
  },
  trouble: {
    state: 'ok',
    items: [
      row('HTTPRoute', `httproutes.${GATEWAY}`, 'media', 'media-upload', 'NotAllowedByListeners', 'bad', '4h'),
      row('HTTPRoute', `httproutes.${GATEWAY}`, 'media', 'media-preview', 'BackendNotFound', 'bad', '4h'),
      undated('Service', 'services', 'shop', 'checkout-api', 'No ready endpoint · 0 of 6', 'bad'),
      undated('Service', 'services', 'billing', 'invoice-render-with-a-name-longer-than-its-column-has-room-for', 'No ready endpoint · 0 of 2', 'bad'),
      undated('Service', 'services', 'catalog', 'search-indexer', 'No ready endpoint · 0 of 3', 'bad'),
      undated('Service', 'services', 'billing', 'legacy-reports', 'No pod selected', 'bad'),
      undated('Ingress', 'ingresses', 'billing', 'pay', 'Service payments-v1 not found', 'bad'),
      undated('Ingress', 'ingresses', 'ops', 'status-page', 'Port 8081 not on Service status', 'bad'),
      undated('Service', 'services', 'ingress', 'edge-public', 'Load balancer pending', 'warn'),
    ],
  },
});

export const NETWORK_FINE_ANSWERS = network({
  collectedAt: '2026-12-28T08:00:00Z',
  kinds: {
    services: kind(24, { note: '2 load balancers' }),
    ingresses: kind(9, { note: '11 hosts' }),
    endpointslices: kind(26),
    ingressclasses: kind(1),
    networkpolicies: kind(3),
    [`gateways.${GATEWAY}`]: kind(1),
    [`httproutes.${GATEWAY}`]: kind(4),
  },
  trouble: { state: 'empty', items: [] },
});
