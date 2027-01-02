import type { components } from '../ui/src/api/schema';
import { API_GROUPS, underTheWholeMenu } from './menu.fixture';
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
    entry('Pods', 'pods'),
    entry('Deployments', 'deployments'),
    entry('StatefulSets', 'statefulsets'),
    entry('DaemonSets', 'daemonsets'),
    entry('ReplicaSets', 'replicasets'),
    entry('Jobs', 'jobs'),
    entry('CronJobs', 'cronjobs'),
  ],
};

const kind = (total: number, more: Partial<Schemas['GroupKind']> = {}) => ({
  state: 'ok',
  data: { total, more: false, wrong: [], ...more } satisfies Schemas['GroupKind'],
});
const row = (what: string, slug: string, scope: string, name: string, detail: string, tone: 'bad' | 'warn' | 'muted', age?: string) => ({
  kind: { text: what },
  // The server's own dash for what is in no namespace.
  scope: scope === '' ? { text: '—' } : { text: scope, href: `${at('pods')}?namespace=${scope}` },
  object: { text: name, href: [at(slug), scope, name].filter((part) => part !== '').join('/'), hint: `Open ${name}` },
  detail,
  tone,
  // Kubernetes dates no Service's trouble, no Ingress's, no quota's and no binding's.
  ...(age === undefined ? {} : { age, since: '2026-12-24T08:00:00Z' }),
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
    replicasets: kind(1500, { more: true }),
    cronjobs: kind(22, { note: '2 suspended' }),
    pods: kind(1204, {
      wrong: [
        { count: 14, word: 'crash looping', tone: 'bad' },
        { count: 3, word: 'pending', tone: 'warn' },
      ],
      note: '1123 running · 64 completed',
    }),
  },
  partial: false,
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
    replicasets: kind(31),
    cronjobs: kind(1),
    pods: kind(37, { note: '37 running' }),
  },
  partial: false,
  trouble: { state: 'empty', items: [] },
});

/* The page of the Network heading, invented: Services with nothing behind them,
   an Ingress and two routes that lead nowhere, a load balancer still waiting. */
const GATEWAY = 'gateway.networking.k8s.io';
const wholeMenu = (group: string, page: unknown): Readonly<Record<string, unknown>> =>
  underTheWholeMenu({
    ...OVERVIEW_ANSWERS,
    [`/api/c/${CLUSTER}/namespaces`]: { state: 'ok', items: [{ name: 'shop' }, { name: 'billing' }] },
    [`/api/c/${CLUSTER}/groups/${group}`]: { state: 'ok', data: page },
  });

export const NETWORK_AT = at('group/network');

export const NETWORK_BUSY_ANSWERS = wholeMenu('network', {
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
      row('Service', 'services', 'shop', 'checkout-api', 'No ready endpoint · 0 of 6', 'bad'),
      row('Service', 'services', 'billing', 'invoice-render-with-a-name-longer-than-its-column-has-room-for', 'No ready endpoint · 0 of 2', 'bad'),
      row('Service', 'services', 'catalog', 'search-indexer', 'No ready endpoint · 0 of 3', 'bad'),
      row('Service', 'services', 'billing', 'legacy-reports', 'No pod selected', 'bad'),
      row('Ingress', 'ingresses', 'billing', 'pay', 'Service payments-v1 not found', 'bad'),
      row('Ingress', 'ingresses', 'ops', 'status-page', 'Port 8081 not on Service status', 'bad'),
      row('Service', 'services', 'ingress', 'edge-public', 'Load balancer pending', 'warn'),
      row('Service', 'services', 'reports', 'nightly-export', 'Stopped', 'muted'),
    ],
  },
});

export const NETWORK_FINE_ANSWERS = wholeMenu('network', {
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

/* Nothing wrong, and two Services whose workloads were scaled to zero. */
export const NETWORK_STOPPED_ANSWERS = wholeMenu('network', {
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
  trouble: {
    state: 'ok',
    items: [row('Service', 'services', 'reports', 'nightly-export', 'Stopped', 'muted'), row('Service', 'services', 'shop', 'summer-sale', 'Stopped', 'muted')],
  },
});

/* The page of the Configuration heading, invented: quotas used up, autoscalers
   stuck or out of room, budgets that hold a drain back, and Secrets refused. */
export const CONFIGURATION_AT = at('group/configuration');

export const CONFIGURATION_BUSY_ANSWERS = wholeMenu('configuration', {
  collectedAt: '2026-12-28T08:00:00Z',
  partial: false,
  kinds: {
    configmaps: kind(500, { more: true }),
    secrets: { state: 'forbidden', reason: { code: 'forbidden', message: 'You may not list secrets.' } },
    resourcequotas: kind(18, { wrong: [{ count: 2, word: 'full', tone: 'bad' }] }),
    limitranges: kind(12),
    horizontalpodautoscalers: kind(64, {
      wrong: [
        { count: 2, word: 'not scaling', tone: 'bad' },
        { count: 3, word: 'at maximum', tone: 'warn' },
      ],
    }),
    poddisruptionbudgets: kind(71, { wrong: [{ count: 4, word: 'allow none', tone: 'warn' }] }),
    priorityclasses: kind(6),
    leases: kind(143),
  },
  trouble: {
    state: 'ok',
    items: [
      row('HorizontalPodAutoscaler', 'horizontalpodautoscalers', 'media', 'media-preview', 'FailedGetScale', 'bad', '4h'),
      row('HorizontalPodAutoscaler', 'horizontalpodautoscalers', 'catalog', 'search-indexer', 'FailedGetResourceMetric', 'bad', '1h'),
      row('ResourceQuota', 'resourcequotas', 'billing', 'team-billing', 'requests.memory · 64 of 64 GiB', 'bad'),
      row('ResourceQuota', 'resourcequotas', 'media', 'team-media', 'pods · 80 of 80, and 1 more', 'bad'),
      row('HorizontalPodAutoscaler', 'horizontalpodautoscalers', 'catalog', 'recommendations', '5 of 5 replicas · memory 88 of 80 %', 'warn', '2h'),
      row('PodDisruptionBudget', 'poddisruptionbudgets', 'billing', 'invoice-render', '0 healthy, 1 required', 'warn', '48m'),
      row('HorizontalPodAutoscaler', 'horizontalpodautoscalers', 'shop', 'storefront-web', '12 of 12 replicas · CPU 81 of 70 %', 'warn', '38m'),
      row('PodDisruptionBudget', 'poddisruptionbudgets', 'shop', 'session-cache', '1 healthy, 1 required', 'warn', '37m'),
      row('HorizontalPodAutoscaler', 'horizontalpodautoscalers', 'shop', 'checkout-api', '6 of 6 replicas · CPU 94 of 70 %', 'warn', '12m'),
      row('PodDisruptionBudget', 'poddisruptionbudgets', 'shop', 'orders-db', '2 healthy, 2 required', 'warn', '9m'),
      row('PodDisruptionBudget', 'poddisruptionbudgets', 'catalog', 'search-cluster-with-a-name-longer-than-its-column', '3 healthy, 3 required', 'warn', '5m'),
    ],
  },
});

export const CONFIGURATION_FINE_ANSWERS = wholeMenu('configuration', {
  collectedAt: '2026-12-28T08:00:00Z',
  partial: false,
  kinds: {
    configmaps: kind(61),
    secrets: kind(44),
    resourcequotas: kind(1),
    limitranges: kind(1),
    horizontalpodautoscalers: kind(2),
    poddisruptionbudgets: kind(5),
    priorityclasses: kind(2),
    leases: kind(12),
  },
  trouble: { state: 'empty', items: [] },
});

/* The page of the Access Control heading, invented: bindings that lead to
   nothing. */
export const ACCESS_AT = at('group/access-control');

export const ACCESS_BUSY_ANSWERS = wholeMenu('access-control', {
  collectedAt: '2026-12-28T08:00:00Z',
  partial: false,
  kinds: {
    serviceaccounts: kind(486),
    clusterroles: kind(231),
    clusterrolebindings: kind(188, { wrong: [{ count: 1, word: 'no role', tone: 'warn' }] }),
    roles: kind(94),
    rolebindings: kind(167, {
      wrong: [
        { count: 3, word: 'no account', tone: 'warn' },
        { count: 1, word: 'no role', tone: 'warn' },
      ],
    }),
  },
  trouble: {
    state: 'ok',
    items: [
      row('ClusterRoleBinding', 'clusterrolebindings', '', 'legacy-metrics-reader', 'ClusterRole metrics-reader-v1 not found', 'warn'),
      row('RoleBinding', 'rolebindings', 'billing', 'deploy-bot', 'Role deployer not found', 'warn'),
      row('RoleBinding', 'rolebindings', 'catalog', 'preview-admin', 'ServiceAccount preview not found', 'warn'),
      row('RoleBinding', 'rolebindings', 'media', 'ci-runner', 'ServiceAccount ci/runner not found', 'warn'),
      row('RoleBinding', 'rolebindings', 'shop', 'backup-writer', 'ServiceAccount backup not found', 'warn'),
    ],
  },
});

export const ACCESS_FINE_ANSWERS = wholeMenu('access-control', {
  collectedAt: '2026-12-28T08:00:00Z',
  partial: false,
  kinds: {
    serviceaccounts: kind(53),
    clusterroles: kind(88),
    clusterrolebindings: kind(67, { note: '2 to cluster-admin' }),
    roles: kind(19),
    rolebindings: kind(21),
  },
  trouble: { state: 'empty', items: [] },
});

/* The page of the Storage heading, invented: a claim lost, others that something
   waits for, and volumes nothing can claim. */
export const STORAGE_AT = at('group/storage');

export const STORAGE_BUSY_ANSWERS = wholeMenu('storage', {
  collectedAt: '2026-12-28T08:00:00Z',
  partial: false,
  kinds: {
    persistentvolumeclaims: kind(214, {
      wrong: [
        { count: 1, word: 'lost', tone: 'bad' },
        { count: 4, word: 'pending', tone: 'warn' },
      ],
    }),
    persistentvolumes: kind(221, {
      wrong: [
        { count: 1, word: 'failed', tone: 'bad' },
        { count: 2, word: 'released', tone: 'warn' },
      ],
    }),
    storageclasses: kind(4, { note: 'standard-ssd by default' }),
  },
  trouble: {
    state: 'ok',
    items: [
      row('PersistentVolume', 'persistentvolumes', '', 'pv-0b61', 'Failed · VolumeFailedDelete', 'bad', '3d'),
      row('PersistentVolumeClaim', 'persistentvolumeclaims', 'billing', 'data-legacy-reports-0', 'Lost · its volume is gone', 'bad'),
      row('PersistentVolume', 'persistentvolumes', '', 'pv-9e02', 'Released · 20 GiB kept', 'warn', '40d'),
      row('PersistentVolume', 'persistentvolumes', '', 'pv-4c17', 'Released · 100 GiB kept', 'warn', '12d'),
      row('PersistentVolumeClaim', 'persistentvolumeclaims', 'media', 'thumbnails-scratch', 'Pending · class fast-nvme not found', 'warn', '5h'),
      row('PersistentVolumeClaim', 'persistentvolumeclaims', 'billing', 'archive-2025', 'Pending · volume pv-archive-2025 is kept for another claim', 'warn', '2h'),
      row('PersistentVolumeClaim', 'persistentvolumeclaims', 'catalog', 'search-index-3', 'Pending · WaitForFirstConsumer', 'warn', '1h'),
      row('PersistentVolumeClaim', 'persistentvolumeclaims', 'shop', 'data-orders-db-2', 'Pending · ProvisioningFailed', 'warn', '9m'),
    ],
  },
});

export const STORAGE_FINE_ANSWERS = wholeMenu('storage', {
  collectedAt: '2026-12-28T08:00:00Z',
  partial: false,
  kinds: { persistentvolumeclaims: kind(9, { note: '9 bound · 214 GiB' }), persistentvolumes: kind(9, { note: '9 bound' }), storageclasses: kind(2, { note: 'local-path by default' }) },
  trouble: { state: 'empty', items: [] },
});

/* The page of Custom Resources, a tile per API group, and the page of one. */
export const CUSTOM_AT = at('group/custom-resources');
export const API_GROUP_AT = at('group/cert-manager.io');

const DEFINITIONS = 'customresourcedefinitions.apiextensions.k8s.io';
const wrongIn: Readonly<Record<string, Schemas['WrongCount']>> = {
  'kafka.strimzi.io': { count: 1, word: 'not established', tone: 'bad' },
  'example.com': { count: 1, word: 'being deleted', tone: 'warn' },
};
export const CUSTOM_BUSY_ANSWERS = wholeMenu('custom-resources', {
  collectedAt: '2026-12-28T08:00:00Z',
  partial: false,
  kinds: Object.fromEntries(
    API_GROUPS.map((one) => {
      const wrong = wrongIn[one.key];
      return [one.key, kind(one.items.length, wrong === undefined ? {} : { wrong: [wrong] })];
    }),
  ),
  trouble: {
    state: 'ok',
    items: [
      row('CustomResourceDefinition', DEFINITIONS, '', 'kafkarebalances.kafka.strimzi.io', 'NamesAccepted: KindConflict', 'bad', '2d'),
      row('CustomResourceDefinition', DEFINITIONS, '', 'widgets.example.com', 'Deleting', 'warn', '6h'),
    ],
  },
});

export const API_GROUP_ANSWERS = wholeMenu('cert-manager.io', {
  collectedAt: '2026-12-28T08:00:00Z',
  partial: false,
  kinds: {
    'certificates.cert-manager.io': kind(58),
    'certificaterequests.cert-manager.io': kind(212),
    'clusterissuers.cert-manager.io': kind(2),
    'issuers.cert-manager.io': kind(6),
  },
  trouble: { state: 'empty', items: [] },
});

/* The longest names a cluster gives these pages: a definition's, an API group's
   and a default class's. */
const LONG_GROUP = 'configuration.konghq.gateway-operator.example';
export const LONG_GROUP_AT = at(`group/${LONG_GROUP}`);
const longTrouble = {
  state: 'ok',
  items: [
    row('CustomResourceDefinition', DEFINITIONS, '', 'ciliumclusterwidenetworkpolicies.cilium.io', 'NamesAccepted: ShortNamesConflict', 'warn', '2d'),
    row('CustomResourceDefinition', DEFINITIONS, '', 'verylongclusterwideauthorizationpolicies.x', 'Deleting', 'warn', '360d'),
  ],
};
export const LONG_GROUP_ANSWERS = wholeMenu(LONG_GROUP, { collectedAt: '2026-12-28T08:00:00Z', partial: false, kinds: {}, trouble: longTrouble });
export const STORAGE_LONG_ANSWERS = wholeMenu('storage', {
  collectedAt: '2026-12-28T08:00:00Z',
  partial: false,
  kinds: {
    persistentvolumeclaims: kind(9, { note: '9 bound · 214 GiB' }),
    persistentvolumes: kind(9, { wrong: [{ count: 1, word: 'released', tone: 'warn' }] }),
    storageclasses: kind(2, { note: 'encryptedreplicated.europewest3.blockstorage.csi.provider.example.com by default' }),
  },
  trouble: { state: 'ok', items: [row('PersistentVolume', 'persistentvolumes', '', 'pv-9e02', 'Released · 20 GiB kept', 'warn', '40d')] },
});

/* The page of the favorites the whole menu starts with, two extras among them. */
export const FAVOURITES_AT = at('group/favourites');
export const FAVOURITES_ANSWERS: Readonly<Record<string, unknown>> = {
  ...wholeMenu('favourites', {}),
  [`/api/c/${CLUSTER}/figures`]: {
    state: 'ok',
    data: {
      collectedAt: '2026-12-28T08:00:00Z',
      kinds: {
        pods: kind(1284, {
          wrong: [
            { count: 14, word: 'crash looping', tone: 'bad' },
            { count: 9, word: 'pending', tone: 'warn' },
          ],
        }),
        deployments: kind(212, {
          wrong: [
            { count: 3, word: 'unavailable', tone: 'bad' },
            { count: 4, word: 'degraded', tone: 'warn' },
          ],
        }),
        ingresses: kind(96, { wrong: [{ count: 2, word: 'no backend', tone: 'bad' }] }),
        secrets: { state: 'forbidden', reason: { code: 'forbidden', message: 'You may not list secrets.' } },
      },
    },
  },
};

/* The same favorites where nothing is wrong. */
export const FAVOURITES_FINE_ANSWERS: Readonly<Record<string, unknown>> = {
  ...FAVOURITES_ANSWERS,
  [`/api/c/${CLUSTER}/figures`]: {
    state: 'ok',
    data: {
      collectedAt: '2026-12-28T08:00:00Z',
      kinds: { pods: kind(38, { note: '35 running · 3 completed' }), deployments: kind(12), ingresses: kind(9, { note: '11 hosts' }), secrets: kind(41) },
    },
  },
};
