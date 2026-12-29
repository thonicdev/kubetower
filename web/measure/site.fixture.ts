import type { Answer } from './answer';
import { clusterSegment } from '../ui/src/clusters/clusterPath';
import type { Cell, Column } from '../ui/src/api';
import { menuOf } from './menu.fixture';
import { OVERVIEW_ANSWERS, OVERVIEW_CLUSTER } from './overview.fixture';
import type { LogFixture, LogLine, Transcripts } from './sockets';

/**
 * The website's pictures that no other scene draws: the cluster picker, an
 * EKS cluster's nodes, a Helm release, the Pods page with a shell or a log in
 * the dock, and the Clusters page with one cluster down. `shot-site.mjs`
 * photographs them, with the existing scenes, into `site-shots/`.
 *
 * **Made up, every one**: the contexts, the account numbers (AWS's own
 * documentation examples), the nodes, the addresses (private ranges), the
 * pods and every line printed in a terminal. Nothing here is copied from a
 * cluster anybody runs.
 *
 * **A copy of the wire shape, and copies drift** (limit 1 in `main.tsx`): the
 * list columns are `internal/resources/kinds.go`'s Pods and Nodes descriptors,
 * the Helm release is `api/openapi.yaml`'s `HelmReleaseDetail`.
 *
 * Every time is a fixed offset from the overview fixture's instant,
 * `2026-09-18T09:14:20Z`, at which `shot-site.mjs` freezes the clock.
 */

const PROD = OVERVIEW_CLUSTER;
const NOW = Date.parse('2026-09-18T09:14:20Z');

/** The instant `minutes` before the fixture's now. */
function ago(minutes: number): string {
  return new Date(NOW - minutes * 60_000).toISOString();
}

const EKS_PROD = 'arn:aws:eks:eu-west-1:111122223333:cluster/payments-prod';
const EKS_STAGING = 'arn:aws:eks:eu-west-1:111122223333:cluster/payments-staging';
const EKS_DATA = 'arn:aws:eks:us-east-1:444455556666:cluster/data-platform';

/* -------------------------------------------------------------------------- */
/* The clusters                                                               */
/* -------------------------------------------------------------------------- */

interface Fleet {
  readonly name: string;
  readonly label: string;
  readonly initials: string;
  readonly colour: string;
  readonly version: string;
  readonly nodes: number;
  /** CPU: allocatable cores, used now, and the line's shape (cores). */
  readonly cores: number;
  readonly cpu: readonly number[];
  /** Memory: allocatable GiB and used GiB. */
  readonly memory: readonly [number, number];
  readonly pods: number;
}

const FLEET: readonly Fleet[] = [
  { name: PROD, label: 'Prod EU West', initials: 'PE', colour: 'violet', version: 'v1.31.4', nodes: 3, cores: 48, cpu: [11.2, 11.9, 11.4, 12.3, 13.1, 12.6, 12.2, 13.4, 14.6, 14.1, 13.3, 12.8, 13.5, 14.0, 13.7, 13.9, 15.2, 16.1, 15.4, 14.2, 13.8, 13.6, 13.9, 13.9], memory: [188, 92.1], pods: 187 },
  { name: 'prod-us-east', label: 'Prod US East', initials: 'PU', colour: 'blue', version: 'v1.31.4', nodes: 4, cores: 64, cpu: [13.8, 14.2, 13.9, 14.6, 15.1, 15.8, 16.2, 16.4, 16.1, 17.2, 17.9, 17.4, 16.8, 16.5, 16.9, 17.3, 18.8, 19.8, 19.1, 18.2, 17.4, 17.2, 17.5, 17.3], memory: [256, 115.2], pods: 241 },
  { name: EKS_PROD, label: EKS_PROD, initials: 'PP', colour: 'pink', version: 'v1.32.3-eks-4096722', nodes: 6, cores: 96, cpu: [18.6, 19.1, 19.4, 19.9, 20.6, 21.8, 22.4, 22.1, 21.5, 21.9, 22.7, 23.4, 23.1, 22.6, 23.2, 24.1, 25.4, 26.8, 25.6, 24.2, 23.6, 23.4, 23.2, 23.0], memory: [384, 157.4], pods: 312 },
  { name: EKS_STAGING, label: EKS_STAGING, initials: 'PS', colour: 'teal', version: 'v1.32.3-eks-4096722', nodes: 3, cores: 24, cpu: [5.4, 5.6, 5.9, 6.2, 6.0, 6.4, 6.9, 7.2, 7.1, 6.8, 6.6, 6.7, 6.9, 7.0, 6.8, 6.9, 7.1, 7.0, 6.8, 6.6, 6.5, 6.6, 6.7, 6.6], memory: [96, 38.9], pods: 96 },
  { name: EKS_DATA, label: EKS_DATA, initials: 'DP', colour: 'orange', version: 'v1.31.7-eks-1a2b3c4', nodes: 9, cores: 144, cpu: [38.0, 39.4, 41.2, 40.6, 42.8, 44.1, 46.5, 45.2, 44.9, 47.3, 49.8, 48.2, 47.1, 49.6, 52.4, 54.5, 53.1, 50.8, 49.2, 48.6, 50.1, 51.3, 49.9, 49.4], memory: [576, 368.6], pods: 428 },
  { name: 'staging', label: 'Staging', initials: 'ST', colour: 'green-pale', version: 'v1.31.4', nodes: 2, cores: 16, cpu: [5.7, 5.8, 6.1, 6.4, 6.9, 7.4, 7.8, 8.0, 7.6, 7.1, 6.8, 6.6, 6.9, 7.3, 7.7, 7.9, 7.5, 7.0, 6.6, 6.3, 6.2, 6.4, 6.5, 6.4], memory: [64, 26.2], pods: 58 },
];

const BASE = OVERVIEW_ANSWERS[`/api/c/${PROD}/overview`] as { state: string; data: Record<string, unknown> };

function round(n: number): number {
  return Math.round(n * 10) / 10;
}

/** One cluster's overview, as the picker reads it: its version, its CPU line,
 *  CPU and memory used against what is allocatable, and its nodes. */
function overviewOf(cluster: Fleet): unknown {
  const used = cluster.cpu[cluster.cpu.length - 1] ?? 0;
  const [memory, memoryUsed] = cluster.memory;
  const reading = (value: number, unit: string) => ({ value, trustworthy: true, text: `${String(value)} ${unit}` });
  return {
    state: 'ok',
    data: {
      ...BASE.data,
      cluster: cluster.name,
      version: cluster.version,
      nodesSummary: { text: `${String(cluster.nodes)} of ${String(cluster.nodes)} nodes ready`, href: `/c/${clusterSegment(cluster.name)}/nodes` },
      nodesTone: 'ok',
      workloadsSummary: { text: `${String(cluster.pods)} pods`, href: `/c/${clusterSegment(cluster.name)}/pods` },
      capacity: {
        state: 'ok',
        items: [
          { label: 'CPU', requested: reading(round(cluster.cores * 0.55), 'cores'), capacity: reading(cluster.cores, 'cores'), used: reading(used, 'cores'), tone: 'ok' },
          { label: 'Memory', requested: reading(round(memory * 0.7), 'GiB'), capacity: reading(memory, 'GiB'), used: reading(memoryUsed, 'GiB'), tone: 'ok' },
          { label: 'Pods', requested: reading(cluster.pods, 'pods'), capacity: reading(cluster.nodes * 110, 'pods'), tone: 'ok' },
        ],
      },
      history: {
        state: 'ok',
        data: {
          source: 'prometheus',
          caption: 'Cluster totals over the last 6 hours, from Prometheus, one sample a minute.',
          zoomable: false,
          series: [
            {
              key: 'cpu',
              label: 'CPU used',
              unit: 'cores',
              data: { startedAt: ago(15 * (cluster.cpu.length - 1)), stepSeconds: 900, values: cluster.cpu, trustworthy: true },
            },
          ],
        },
      },
      alerts: { state: 'empty', items: [] },
    },
  };
}

function railEntry(cluster: Fleet, order: number) {
  return { name: cluster.name, label: cluster.label, initials: cluster.initials, colour: cluster.colour, state: 'ok', order, bar: 1, checkedAt: ago(0.2) };
}

/** The menu with every heading, as the server sends it: the Helm releases with the cluster's own kinds. */
function navOf(cluster: string): unknown {
  const helm = { text: 'Helm releases', href: `/c/${clusterSegment(cluster)}/helm`, namespaced: true };
  return { state: 'ok', data: { groups: menuOf(cluster).map((one) => (one.key === 'cluster' ? { ...one, items: [...one.items, helm] } : one)) } };
}

/** A scene's answers under that menu, with these favorites on the cluster. */
export function underTheSiteMenu(answers: Readonly<Record<string, unknown>>, cluster: string, favourites: readonly string[]): Readonly<Record<string, unknown>> {
  return {
    ...answers,
    '/api/capabilities': { ...(answers['/api/capabilities'] as object), kindPreferences: true },
    '/api/me/kinds': { showUnused: false, favourites: { [cluster]: favourites } },
    [`/api/c/${cluster}/nav`]: navOf(cluster),
  };
}

/** Three of them, and one where the menu has six more rows to show in a short picture. */
export const SITE_FAVOURITES = ['ingresses', 'secrets', 'extra:argocd'];
const FEW_FAVOURITES = ['extra:argocd'];

/** Marks a route answered with an empty 204, as the server answers a write. */
export const NO_CONTENT = Symbol('no content');

/** The clusters of a scene, each on the first bar: a rail whose preferences name
 *  a bar draws no cluster that is on none. */
export function onTheFirstBar(answers: Readonly<Record<string, unknown>>): Readonly<Record<string, unknown>> {
  const clusters = answers['/api/clusters'] as { items: readonly object[] };
  return { '/api/clusters': { ...clusters, items: clusters.items.map((one) => ({ ...one, bar: 1 })) }, '/api/preferences/rail/nameplate': NO_CONTENT };
}

/** Settings as a desktop install reads them, with no update to offer. */
const SETTINGS = {
  general: { archiveEnabled: true, captureLogs: false, retentionDays: 7 },
  retentionChoices: [
    { days: 1, label: '1 day' },
    { days: 7, label: '7 days' },
    { days: 30, label: '30 days' },
  ],
  archive: { state: 'ok', data: { path: '/state/archive', bytes: 4194304, days: 6, writesRefused: false, note: '' } },
  nodeShell: { enabled: true, available: true, image: 'alpine:3.24', defaultImage: 'alpine:3.24' },
  info: {
    statePath: '/home/user/.local/state/kubetower',
    statePersistent: true,
    kubeconfigFiles: ['/home/user/.kube/config'],
    listenAddress: '127.0.0.1:5823',
    withoutPassword: true,
    version: 'kubetower 0.4.0 (2026-09-15, linux/amd64)',
    development: false,
    repositoryUrl: 'https://github.com/thonicdev/kubetower',
    documentationUrl: 'https://thonicdev.github.io/kubetower-site/docs/',
  },
} satisfies Answer<'/api/settings'>;

/** Every kind in the menu holds something but the ReplicaSets, which it hides. */
const OCCUPANCY = {
  state: 'ok',
  data: {
    kinds: {
      replicasets: { state: 'none' },
      ...Object.fromEntries(
        ['pods', 'deployments', 'statefulsets', 'daemonsets', 'jobs', 'cronjobs', 'services', 'ingresses', 'configmaps', 'secrets', 'nodes', 'namespaces', 'events'].map(
          (slug) => [slug, { state: 'some' }],
        ),
      ),
    },
  },
};

const NAMESPACES = {
  state: 'ok',
  items: ['checkout', 'data', 'observability', 'payments', 'reporting', 'search'].map((name) => ({ name })),
};

/**
 * The reads the shell makes around any page, which the older scenes leave
 * unanswered: the settings, the first icon written back, and per cluster the
 * menu's occupancy, the namespace list and the extras it suggests (none).
 */
export function shellReads(clusters: readonly string[]): Record<string, unknown> {
  const answers: Record<string, unknown> = {
    '/api/settings': SETTINGS,
    '/api/preferences/rail/nameplate': NO_CONTENT,
  };
  for (const cluster of clusters) {
    answers[`/api/c/${cluster}/nav/occupancy`] = OCCUPANCY;
    answers[`/api/c/${cluster}/namespaces`] = NAMESPACES;
    answers[`/api/c/${cluster}/extensions/suggestions`] = { state: 'empty', items: [] };
  }
  return answers;
}

/** What every scene of the fleet answers: the shell's reads, each cluster's
 *  menu, extras and overview, and the rail holding all six in one bar. */
function fleetAnswers(clusters: readonly unknown[]): Record<string, unknown> {
  const answers: Record<string, unknown> = {
    ...OVERVIEW_ANSWERS,
    '/api/capabilities': { ...(OVERVIEW_ANSWERS['/api/capabilities'] as object), localShell: true },
    '/api/clusters': { state: 'ok', items: clusters },
    '/api/preferences': {
      rail: { barCount: 1, activeBar: 1, bars: [FLEET.map((cluster) => cluster.name)], hidden: [] },
      columns: { kinds: {} },
    } satisfies Answer<'/api/preferences'>,
    // The home reads the machine's notices from here; none.
    '/api/health': { state: 'ok', data: { checks: [] } } satisfies Answer<'/api/health'>,
    ...shellReads(FLEET.map((cluster) => cluster.name)),
  };
  for (const cluster of FLEET) {
    answers[`/api/c/${cluster.name}/overview`] = overviewOf(cluster);
    answers[`/api/c/${cluster.name}/nav`] = navOf(cluster.name);
    answers[`/api/c/${cluster.name}/extensions`] = { state: 'empty', items: [] };
  }
  return answers;
}

const ALL_REACHABLE = FLEET.map(railEntry);

/** The Clusters page: six contexts, three of them EKS, each with its CPU line
 *  and how much of its CPU and memory is used. */
export const SITE_CLUSTERS_ANSWERS: Readonly<Record<string, unknown>> = fleetAnswers(ALL_REACHABLE);

/**
 * The Clusters page as a reachability check: every context probed a moment
 * ago, one of them behind a VPN that is not up, with the dial error and who
 * can fix it. Second in the list, so the picture shows it.
 */
const DOWN = {
  name: 'edge-lab',
  label: 'edge-lab',
  initials: 'EL',
  colour: 'lime',
  state: 'unreachable',
  order: 1,
  bar: 1,
  checkedAt: ago(0.2),
  reason: { code: 'cluster_unreachable', message: 'dial tcp 10.40.0.12:6443: i/o timeout' },
  remedy: {
    who: 'Whoever runs the network',
    what: 'Nothing answered in time: a VPN, a firewall, or the cluster is genuinely down.',
  },
};

export const SITE_REACHABILITY_ANSWERS: Readonly<Record<string, unknown>> = fleetAnswers([
  ...ALL_REACHABLE.slice(0, 1),
  DOWN,
  ...ALL_REACHABLE.slice(1).map((cluster) => ({ ...cluster, order: cluster.order + 1 })),
]);

/* -------------------------------------------------------------------------- */
/* Lists                                                                      */
/* -------------------------------------------------------------------------- */

function column(label: string, order: number, extra: Partial<Column> = {}): Column {
  return {
    key: `${label.toLowerCase().replace(/ /g, '-')}-${String(order)}`,
    label,
    visible: true,
    order,
    sortable: true,
    secondary: false,
    gauged: false,
    copyable: false,
    prose: false,
    filterable: false,
    role: order === 0 ? 'name' : order === 1 ? 'namespace' : 'other',
    ...extra,
  };
}

const END: Partial<Column> = { align: 'end' };

type Tone = 'ok' | 'warn' | 'bad';

/** A gauge cell, or a dash where nothing was measured. */
function gauge(percent: number | undefined): Cell {
  if (percent === undefined) return { text: '—' };
  return { text: `${String(percent)}%`, gauge: { percent, tone: percent >= 90 ? 'bad' : percent >= 80 ? 'warn' : 'ok' } };
}

/* ---- the Pods page on prod-eu-west ---------------------------------------- */

const POD_COLUMNS = [
  column('Name', 0),
  column('Namespace', 1),
  column('Ready', 2, END),
  column('Status', 3, { filterable: true, filterValues: ['CrashLoopBackOff', 'ImagePullBackOff', 'Pending', 'Running'] }),
  column('Restarts', 4, END),
  column('CPU', 5, { ...END, gauged: true }),
  column('Memory', 6, { ...END, gauged: true }),
  column('Containers', 7, END),
  column('Controlled by', 8, { visible: false, secondary: true }),
  column('Node', 9, { filterable: true }),
  column('QoS', 10, { filterable: true, filterValues: ['BestEffort', 'Burstable', 'Guaranteed'] }),
  column('Age', 11, END),
];

/** Stored widths, as a person who dragged the columns leaves them. */
const POD_WIDTHS: Readonly<Record<string, number>> = {
  'name-0': 270,
  'namespace-1': 110,
  'ready-2': 56,
  'status-3': 140,
  'restarts-4': 64,
  'cpu-5': 120,
  'memory-6': 120,
  'containers-7': 56,
  'node-9': 250,
  'qos-10': 96,
  'age-11': 56,
};

const NODE_A = 'ip-10-0-12-41.eu-west-1.compute.internal';
const NODE_B = 'ip-10-0-47-118.eu-west-1.compute.internal';
const NODE_C = 'ip-10-0-81-9.eu-west-1.compute.internal';

interface Pod {
  readonly name: string;
  readonly namespace: string;
  readonly ready: string;
  readonly status: string;
  readonly restarts: number;
  readonly cpu?: number;
  readonly memory?: number;
  readonly containers: readonly string[];
  readonly owner: string;
  readonly node: string;
  readonly qos: string;
  readonly age: string;
}

const PODS: readonly Pod[] = [
  { name: 'checkout-api-7c9d5f8b6-2xk4p', namespace: 'checkout', ready: '1/1', status: 'Running', restarts: 0, cpu: 36, memory: 52, containers: ['api'], owner: 'ReplicaSet/checkout-api-7c9d5f8b6', node: NODE_A, qos: 'Burstable', age: '2d' },
  { name: 'checkout-api-7c9d5f8b6-9fqzt', namespace: 'checkout', ready: '1/1', status: 'Running', restarts: 0, cpu: 33, memory: 50, containers: ['api'], owner: 'ReplicaSet/checkout-api-7c9d5f8b6', node: NODE_B, qos: 'Burstable', age: '2d' },
  { name: 'checkout-web-5d8f9c7b4-lm2xr', namespace: 'checkout', ready: '2/2', status: 'Running', restarts: 0, cpu: 21, memory: 45, containers: ['web', 'envoy'], owner: 'ReplicaSet/checkout-web-5d8f9c7b4', node: NODE_C, qos: 'Burstable', age: '6h' },
  { name: 'ledger-api-7d9f8b6c4-x2k9p', namespace: 'payments', ready: '0/1', status: 'ImagePullBackOff', restarts: 0, containers: ['ledger'], owner: 'ReplicaSet/ledger-api-7d9f8b6c4', node: NODE_B, qos: 'Guaranteed', age: '33m' },
  { name: 'ledger-api-6b7c8d9e5-jj7lp', namespace: 'payments', ready: '1/1', status: 'Running', restarts: 2, cpu: 48, memory: 69, containers: ['ledger'], owner: 'ReplicaSet/ledger-api-6b7c8d9e5', node: NODE_A, qos: 'Guaranteed', age: '3d' },
  { name: 'payments-gateway-84f6d9c7b-qw4tz', namespace: 'payments', ready: '1/1', status: 'Running', restarts: 0, cpu: 19, memory: 61, containers: ['gateway'], owner: 'ReplicaSet/payments-gateway-84f6d9c7b', node: NODE_C, qos: 'Guaranteed', age: '3d' },
  { name: 'indexer-5b7c9d-8fh2m', namespace: 'search', ready: '1/1', status: 'Running', restarts: 0, cpu: 89, memory: 78, containers: ['indexer'], owner: 'ReplicaSet/indexer-5b7c9d', node: NODE_B, qos: 'Burstable', age: '5h' },
  { name: 'indexer-5b7c9d-qw4tz', namespace: 'search', ready: '0/1', status: 'Pending', restarts: 0, containers: ['indexer'], owner: 'ReplicaSet/indexer-5b7c9d', node: '—', qos: 'Burstable', age: '12m' },
  { name: 'opensearch-0', namespace: 'search', ready: '1/1', status: 'Running', restarts: 0, cpu: 64, memory: 84, containers: ['opensearch'], owner: 'StatefulSet/opensearch', node: NODE_A, qos: 'Guaranteed', age: '18d' },
  { name: 'prometheus-0', namespace: 'observability', ready: '2/2', status: 'Running', restarts: 1, cpu: 53, memory: 74, containers: ['prometheus', 'config-reloader'], owner: 'StatefulSet/prometheus', node: NODE_C, qos: 'Burstable', age: '12d' },
  { name: 'nightly-export-29281-7xk2p', namespace: 'reporting', ready: '0/1', status: 'CrashLoopBackOff', restarts: 14, containers: ['export'], owner: 'Job/nightly-export-29281', node: NODE_B, qos: 'BestEffort', age: '5h' },
  { name: 'redis-0', namespace: 'data', ready: '1/1', status: 'Running', restarts: 0, cpu: 8, memory: 62, containers: ['redis'], owner: 'StatefulSet/redis', node: NODE_A, qos: 'Burstable', age: '41d' },
  { name: 'postgres-primary-0', namespace: 'data', ready: '1/1', status: 'Running', restarts: 0, cpu: 31, memory: 71, containers: ['postgres'], owner: 'StatefulSet/postgres-primary', node: NODE_C, qos: 'Guaranteed', age: '41d' },
];

function statusTone(status: string): Tone {
  if (status === 'Running') return 'ok';
  if (status === 'Pending') return 'warn';
  return 'bad';
}

function podRow(pod: Pod) {
  const keys = POD_COLUMNS.map((one) => one.key);
  const texts: readonly Cell[] = [
    { text: pod.name },
    { text: pod.namespace },
    { text: pod.ready },
    { text: pod.status, tone: statusTone(pod.status) },
    { text: String(pod.restarts) },
    gauge(pod.cpu),
    gauge(pod.memory),
    { text: String(pod.containers.length) },
    { text: pod.owner },
    { text: pod.node },
    { text: pod.qos },
    { text: pod.age },
  ];
  const cells = cellsOf(keys, texts);
  return { id: `${pod.namespace}/${pod.name}`, name: pod.name, namespace: pod.namespace, cells };
}

const PODS_PAGE = {
  state: 'ok',
  data: {
    kind: 'pods',
    label: 'Pods',
    namespaced: true,
    columns: POD_COLUMNS.map((one) => {
      const width = POD_WIDTHS[one.key];
      return width === undefined ? one : { ...one, width };
    }),
    rows: PODS.map(podRow),
    bulk: {
      scope: `${PROD}|pods`,
      verbs: [
        { verb: 'evict', label: 'Evict', permitted: true, destructive: true },
        { verb: 'delete', label: 'Delete', permitted: true, destructive: true },
      ],
    },
  },
} satisfies Answer<'/api/c/{cluster}/r/{kind}'>;

/** Each pod's own read, which a row's `⋯` asks for its verbs and its shells. */
const POD_DETAILS = Object.fromEntries(
  PODS.map((pod) => [
    `/api/c/${PROD}/r/pods/${pod.namespace}/${pod.name}`,
    {
      state: 'ok',
      data: {
        kind: 'pods',
        namespace: pod.namespace,
        name: pod.name,
        title: 'Pod',
        tabs: [],
        sections: [],
        containers: pod.containers.map((name) => ({
          name,
          image: `registry.example.com/${pod.namespace}/${name}:2.41.0`,
          init: false,
          probes: [],
          status: pod.status === 'Running' ? { state: 'running', ready: true, restarts: pod.restarts } : { state: 'waiting', ready: false, restarts: pod.restarts, reason: pod.status },
        })),
        actions: [
          { verb: 'evict', label: 'Evict', permitted: true, destructive: true },
          { verb: 'delete', label: 'Delete', permitted: true, destructive: true, irreversible: true },
        ],
      },
    },
  ]),
);

const PODS_ANSWERS: Readonly<Record<string, unknown>> = {
  ...fleetAnswers(ALL_REACHABLE.slice(0, 4)),
  '/api/preferences': {
    rail: { barCount: 1, activeBar: 1, bars: [FLEET.slice(0, 4).map((cluster) => cluster.name)], hidden: [] },
    columns: { kinds: {} },
  } satisfies Answer<'/api/preferences'>,
  [`/api/c/${PROD}/r/pods`]: PODS_PAGE,
  [`/api/c/${PROD}/namespaces`]: {
    state: 'ok',
    items: ['checkout', 'data', 'observability', 'payments', 'reporting', 'search'].map((name) => ({ name })),
  } satisfies Answer<'/api/c/{cluster}/namespaces'>,
  ...POD_DETAILS,
};

export const SITE_PODS_PATH = `/c/${PROD}/pods`;

/** The Pods page across every namespace, columns arranged. */
export const SITE_PODS_ANSWERS = underTheSiteMenu(PODS_ANSWERS, PROD, FEW_FAVOURITES);

/** The pod a shell and a log are opened on, and the row its `⋯` is on. */
export const SITE_POD = PODS[0] as Pod;

/** What the log of `SITE_POD` follows: a JSON access log, one request a line. */
const SITE_LOG_LINES: readonly LogLine[] = Array.from({ length: 60 }, (_, at) => {
  const paths = ['/api/cart', '/api/cart/items', '/healthz', '/api/checkout', '/api/cart', '/api/shipping/quote'];
  const status = at % 17 === 9 ? 502 : at % 11 === 4 ? 404 : 200;
  const when = new Date(NOW - (60 - at) * 4_000).toISOString();
  const path = paths[at % paths.length] ?? '/';
  const ms = 4 + ((at * 37) % 90);
  const level = status >= 500 ? 'error' : 'info';
  return {
    at: when,
    text: `{"time":"${when}","level":"${level}","method":"${path === '/healthz' ? 'GET' : at % 3 === 0 ? 'POST' : 'GET'}","path":"${path}","status":${String(status)},"duration_ms":${String(ms)},"trace_id":"4bf92f35${String(at).padStart(4, '0')}77b34da6"}`,
  };
});

export const SITE_LOG: LogFixture = {
  cluster: PROD,
  kind: 'pods',
  namespace: SITE_POD.namespace,
  name: SITE_POD.name,
  container: SITE_POD.containers[0] ?? '',
  lines: SITE_LOG_LINES,
};

export const SITE_LOG_ANSWERS: Readonly<Record<string, unknown>> = {
  ...underTheSiteMenu(PODS_ANSWERS, PROD, SITE_FAVOURITES),
  '/api/logs/containers': { state: 'ok', items: [{ name: 'api', init: false, ready: true, restarts: 0 }] } satisfies Answer<'/api/logs/containers'>,
};

/* ---- what a terminal prints ------------------------------------------------ */

const BOLD = '\u001b[1m';
const DIM = '\u001b[2m';
const RED = '\u001b[31m';
const GREEN = '\u001b[32m';
const CYAN = '\u001b[36m';
const RESET = '\u001b[0m';

function lines(...text: string[]): string {
  return text.join('\r\n');
}

/**
 * The cluster's shell, with an assistant started in it and asked why a pod is
 * not ready. A plain terminal tab: the assistant's own mark is nowhere on it.
 */
const ASSISTANT = lines(
  `${DIM}~${RESET} ${CYAN}(${PROD})${RESET} ${GREEN}❯${RESET} claude`,
  '',
  `${BOLD}>${RESET} why is ledger-api in payments not ready?`,
  '',
  `${GREEN}●${RESET} ${BOLD}Bash${RESET}(kubectl -n payments get pods -l app.kubernetes.io/name=ledger-api)`,
  `  ⎿  NAME                         READY   STATUS             RESTARTS   AGE`,
  `     ledger-api-6b7c8d9e5-jj7lp   1/1     Running            2          3d`,
  `     ledger-api-7d9f8b6c4-x2k9p   0/1     ${RED}ImagePullBackOff${RESET}   0          33m`,
  '',
  `${GREEN}●${RESET} ${BOLD}Bash${RESET}(kubectl -n payments get events --field-selector involvedObject.name=ledger-api-7d9f8b6c4-x2k9p)`,
  `  ⎿  LAST SEEN   TYPE      REASON    MESSAGE`,
  `     30s         Warning   BackOff   Back-off pulling image "registry.example.com/payments/ledger:2.14.1"`,
  '',
  `${GREEN}●${RESET} The new ReplicaSet points at ${BOLD}ledger:2.14.1${RESET}, a tag the registry does not have, so its pod`,
  `  cannot start. The old ReplicaSet is still serving on 1 of 1 pods. Push the 2.14.1 tag, or roll back:`,
  '',
  `    kubectl -n payments rollout undo deployment/ledger-api`,
  '',
  `${BOLD}>${RESET} `,
);

/** A shell in the checkout API's container. */
const POD_SHELL = lines(
  `${CYAN}/app${RESET} $ hostname`,
  SITE_POD.name,
  `${CYAN}/app${RESET} $ env | grep ^CHECKOUT_`,
  'CHECKOUT_PAYMENTS_URL=http://payments-gateway.payments.svc:8080',
  'CHECKOUT_CART_TTL=30m',
  'CHECKOUT_LOG_FORMAT=json',
  `${CYAN}/app${RESET} $ wget -qO- localhost:8080/healthz`,
  '{"status":"ok","version":"2.41.0","uptime":"51h12m"}',
  `${CYAN}/app${RESET} $ nslookup payments-gateway.payments.svc | tail -2`,
  'Name:   payments-gateway.payments.svc.cluster.local',
  'Address: 10.96.142.18',
  `${CYAN}/app${RESET} $ `,
);

export const SITE_ASSISTANT_TERMINALS: Transcripts = { terminal: ASSISTANT };
export const SITE_POD_SHELL_TERMINALS: Transcripts = { exec: POD_SHELL };

/* ---- the Nodes page of an EKS cluster ------------------------------------- */

const NODE_COLUMNS = [
  column('Name', 0),
  column('Status', 1, { filterable: true, filterValues: ['Ready', 'Ready,SchedulingDisabled'] }),
  column('Taints', 2, END),
  column('CPU', 3, { ...END, gauged: true }),
  column('Memory', 4, { ...END, gauged: true }),
  column('Disk', 5, { ...END, gauged: true }),
  column('Version', 6, { filterable: true, filterValues: ['v1.32.3-eks-4096722'] }),
  column('Internal IP', 7, { copyable: true }),
  column('Instance type', 8, { filterable: true, filterValues: ['m6i.2xlarge', 'm7g.xlarge', 'r6i.2xlarge'] }),
  column('Age', 9, END),
].map((one): Column => ({ ...one, role: one.order === 0 ? 'name' : 'other' }));

// Address, instance type, taints, CPU, memory, disk, age.
const NODES: readonly (readonly [string, string, number, number, number, number, string])[] = [
  ['10.0.12.41', 'm6i.2xlarge', 0, 46, 61, 38, '41d'],
  ['10.0.21.177', 'm6i.2xlarge', 0, 52, 66, 41, '41d'],
  ['10.0.47.118', 'm6i.2xlarge', 0, 71, 83, 47, '18d'],
  ['10.0.58.203', 'r6i.2xlarge', 1, 23, 44, 29, '18d'],
  ['10.0.81.9', 'm7g.xlarge', 0, 38, 57, 33, '6d'],
  ['10.0.93.62', 'm7g.xlarge', 1, 12, 21, 26, '6d'],
  ['10.0.104.25', 'm6i.2xlarge', 0, 58, 69, 36, '6d'],
  ['10.0.117.88', 'm6i.2xlarge', 0, 63, 72, 44, '3d'],
  ['10.0.129.14', 'r6i.2xlarge', 1, 31, 52, 31, '3d'],
  ['10.0.140.201', 'm7g.xlarge', 0, 44, 58, 35, '2d'],
  ['10.0.152.73', 'm7g.xlarge', 0, 27, 39, 22, '19h'],
  ['10.0.166.130', 'm7g.xlarge', 0, 9, 18, 14, '4h'],
];

/** The one node being drained: cordoned, still Ready. */
const CORDONED = '10.0.93.62';

/** A row's cells, one per key, in the columns' order. */
function cellsOf(keys: readonly string[], texts: readonly Cell[]): Record<string, Cell> {
  const cells: Record<string, Cell> = {};
  keys.forEach((key, at) => {
    const cell = texts[at];
    if (cell !== undefined) cells[key] = cell;
  });
  return cells;
}

function nodeRow([ip, type, taints, cpu, memory, disk, age]: (typeof NODES)[number]) {
  const name = `ip-${ip.replace(/\./g, '-')}.eu-west-1.compute.internal`;
  const status = ip === CORDONED ? 'Ready,SchedulingDisabled' : 'Ready';
  const keys = NODE_COLUMNS.map((one) => one.key);
  const texts: readonly Cell[] = [
    { text: name },
    { text: status, tone: ip === CORDONED ? 'warn' : 'ok' },
    { text: String(taints) },
    gauge(cpu),
    gauge(memory),
    gauge(disk),
    { text: 'v1.32.3-eks-4096722' },
    { text: ip, copy: ip },
    { text: type },
    { text: age },
  ];
  return { id: name, name, cells: cellsOf(keys, texts) };
}

export const SITE_EKS_NODES_PATH = `/c/${clusterSegment(EKS_PROD)}/nodes`;

export const SITE_EKS_NODES_ANSWERS: Readonly<Record<string, unknown>> = {
  ...underTheSiteMenu(fleetAnswers(ALL_REACHABLE), EKS_PROD, SITE_FAVOURITES),
  [`/api/c/${EKS_PROD}/r/nodes`]: {
    state: 'ok',
    data: { kind: 'nodes', label: 'Nodes', namespaced: false, columns: NODE_COLUMNS, rows: NODES.map(nodeRow), bulk: { scope: `${EKS_PROD}|nodes`, verbs: [] } },
  } satisfies Answer<'/api/c/{cluster}/r/{kind}'>,
};

/* ---- a Helm release -------------------------------------------------------- */

interface Revision {
  readonly revision: number;
  readonly status: string;
  readonly tone: Tone | 'muted';
  readonly minutes: number;
  readonly chart: string;
  readonly app: string;
  readonly description: string;
  readonly mark?: 'current' | 'deployed' | 'current-and-deployed';
}

const REVISIONS: readonly Revision[] = [
  { revision: 14, status: 'deployed', tone: 'ok', minutes: 52, chart: '3.8.2', app: '2.41.0', description: 'Upgrade complete', mark: 'current-and-deployed' },
  { revision: 13, status: 'superseded', tone: 'muted', minutes: 26 * 60, chart: '3.8.1', app: '2.40.3', description: 'Upgrade complete' },
  { revision: 12, status: 'superseded', tone: 'muted', minutes: 3 * 24 * 60, chart: '3.8.0', app: '2.40.0', description: 'Rollback to 10' },
  { revision: 11, status: 'failed', tone: 'bad', minutes: 3 * 24 * 60 + 25, chart: '3.8.0', app: '2.40.0', description: 'Upgrade "checkout" failed: context deadline exceeded' },
  { revision: 10, status: 'superseded', tone: 'muted', minutes: 9 * 24 * 60, chart: '3.7.4', app: '2.39.1', description: 'Upgrade complete' },
  { revision: 9, status: 'superseded', tone: 'muted', minutes: 16 * 24 * 60, chart: '3.7.2', app: '2.38.0', description: 'Upgrade complete' },
];

export const SITE_HELM_PATH = `/c/${PROD}/helm/checkout/checkout`;

export const SITE_HELM_ANSWERS: Readonly<Record<string, unknown>> = {
  ...underTheSiteMenu(PODS_ANSWERS, PROD, SITE_FAVOURITES),
  [`/api/c/${PROD}/helm/checkout/checkout`]: {
    state: 'ok',
    data: {
      release: {
        name: 'checkout',
        namespace: 'checkout',
        revision: 14,
        deployedRevision: 14,
        chart: 'checkout',
        chartVersion: '3.8.2',
        appVersion: '2.41.0',
        description: 'Upgrade complete',
        status: 'deployed',
        updatedAt: ago(52),
        age: '52m',
        state: 'ok',
      },
      revisions: REVISIONS.map((one) => ({
        revision: one.revision,
        status: one.status,
        tone: one.tone,
        updatedAt: ago(one.minutes),
        chartVersion: one.chart,
        appVersion: one.app,
        description: one.description,
        ...(one.mark === undefined ? {} : { mark: one.mark }),
      })),
      historyMax: 10,
      valuesSupplied: true,
      notesRendered: true,
    },
  } satisfies Answer<'/api/c/{cluster}/helm/{namespace}/{name}'>,
};

/* ---- a Deployment's drawer -------------------------------------------------- */

const DEPLOYMENT_COLUMNS = [
  column('Name', 0),
  column('Namespace', 1),
  column('Ready', 2, END),
  column('Up-to-date', 3, END),
  column('Available', 4, END),
  column('Age', 5, END),
];

// Name, namespace, ready, wanted, age.
const DEPLOYMENTS: readonly (readonly [string, string, number, number, string])[] = [
  ['checkout-api', 'checkout', 2, 2, '41d'],
  ['checkout-web', 'checkout', 3, 3, '41d'],
  ['coredns', 'kube-system', 2, 2, '120d'],
  ['fraud-scoring', 'payments', 2, 2, '18d'],
  ['grafana', 'observability', 1, 1, '96d'],
  ['indexer', 'search', 1, 2, '27d'],
  ['ingress-nginx-controller', 'ingress', 3, 3, '120d'],
  ['kube-state-metrics', 'observability', 1, 1, '96d'],
  ['ledger-api', 'payments', 1, 2, '3d'],
  ['metrics-server', 'kube-system', 1, 1, '120d'],
  ['notifications', 'shop', 2, 2, '33d'],
  ['payments-gateway', 'payments', 3, 3, '64d'],
  ['recommendations', 'shop', 2, 2, '12d'],
  ['search-api', 'search', 2, 2, '27d'],
  ['shipping-quotes', 'shop', 2, 2, '9d'],
  ['storefront', 'shop', 4, 4, '64d'],
  ['tax-rates', 'payments', 1, 1, '51d'],
  ['webhooks', 'platform', 1, 1, '88d'],
];

function deploymentRow([name, namespace, ready, wanted, age]: (typeof DEPLOYMENTS)[number]) {
  const keys = DEPLOYMENT_COLUMNS.map((one) => one.key);
  const texts: readonly Cell[] = [
    { text: name },
    { text: namespace },
    { text: `${String(ready)}/${String(wanted)}`, tone: ready === wanted ? 'ok' : 'warn' },
    { text: String(wanted) },
    { text: String(ready) },
    { text: age },
  ];
  return { id: `${namespace}/${name}`, name, namespace, cells: cellsOf(keys, texts) };
}

const OPENED = { namespace: 'checkout', name: 'checkout-api' };

function fact(label: string, value: string, extra: Record<string, unknown> = {}) {
  return { label, value, prose: false, pill: false, ...extra };
}

export const SITE_DRAWER_PATH = `/c/${PROD}/deployments?open=${encodeURIComponent(`${OPENED.namespace}/${OPENED.name}`)}`;

export const SITE_DRAWER_ANSWERS: Readonly<Record<string, unknown>> = {
  ...underTheSiteMenu(PODS_ANSWERS, PROD, SITE_FAVOURITES),
  [`/api/c/${PROD}/r/deployments`]: {
    state: 'ok',
    data: {
      kind: 'deployments',
      label: 'Deployments',
      namespaced: true,
      // Stored widths, so the names are whole beside the drawer.
      columns: DEPLOYMENT_COLUMNS.map((one, at): Column => {
        const width = [210, 120, 64, 96, 84, 56][at];
        return width === undefined ? one : { ...one, width };
      }),
      rows: DEPLOYMENTS.map(deploymentRow),
      bulk: { scope: `${PROD}|deployments`, verbs: [{ verb: 'delete', label: 'Delete', permitted: true, destructive: true }] },
    },
  } satisfies Answer<'/api/c/{cluster}/r/{kind}'>,
  [`/api/c/${PROD}/r/deployments/${OPENED.namespace}/${OPENED.name}`]: {
    state: 'ok',
    data: {
      kind: 'deployments',
      namespace: OPENED.namespace,
      name: OPENED.name,
      title: 'Deployment',
      tabs: [
        { key: 'events', label: 'Events', lazy: false },
        { key: 'changes', label: 'Changes', lazy: true },
        { key: 'manifest', label: 'Manifest', lazy: true },
      ],
      sections: [
        {
          key: 'summary',
          label: 'Summary',
          fields: [
            fact('Kind', 'Deployment'),
            fact('API version', 'apps/v1'),
            fact('Name', OPENED.name),
            fact('Namespace', OPENED.namespace),
            fact('Created', '2026-08-08T07:02:11Z (41d ago)'),
            fact('Generation', '17'),
            fact('Ready', '2/2', { pill: true, tone: 'ok' }),
            fact('Image', 'registry.example.com/checkout/api:2.41.0', { copy: 'registry.example.com/checkout/api:2.41.0' }),
            fact('Strategy', 'RollingUpdate (max surge 25%, max unavailable 25%)'),
            fact('Available', 'True — MinimumReplicasAvailable: Deployment has minimum availability. · since 2026-09-16T07:12:40Z (2d ago)', { prose: true }),
            fact('Progressing', 'True — NewReplicaSetAvailable: ReplicaSet "checkout-api-7c9d5f8b6" has successfully progressed. · since 2026-09-16T07:10:02Z (2d ago)', { prose: true }),
          ],
        },
      ],
      labels: { 'app.kubernetes.io/name': 'checkout-api', 'app.kubernetes.io/part-of': 'checkout', 'app.kubernetes.io/version': '2.41.0' },
      annotations: { 'deployment.kubernetes.io/revision': '17' },
      relations: [
        { role: 'Selects', kind: 'pods', namespace: OPENED.namespace, label: 'app.kubernetes.io/name=checkout-api', detail: 'the pods this controls', selector: 'app.kubernetes.io/name=checkout-api', linkable: false },
        { role: 'Config', kind: 'configmaps', namespace: OPENED.namespace, name: 'checkout-api-config', label: 'checkout-api-config', detail: 'volume config', mounts: ['/etc/checkout'], linkable: true },
        { role: 'Secret', kind: 'secrets', namespace: OPENED.namespace, name: 'checkout-api-payments', label: 'checkout-api-payments', detail: 'env PAYMENTS_TOKEN', linkable: true },
      ],
      actions: [
        { verb: 'restart', label: 'Restart', permitted: true, destructive: true, irreversible: false },
        { verb: 'scale', label: 'Scale', permitted: true, destructive: false, irreversible: false },
        { verb: 'delete', label: 'Delete', permitted: true, destructive: true, irreversible: true },
      ],
    },
  } satisfies Answer<'/api/c/{cluster}/r/{kind}/{namespace}/{name}'>,
};
