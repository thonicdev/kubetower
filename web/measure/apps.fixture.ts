import type { Answer } from './answer';

/** The list of applications, one of them, and one application's page, as the
 *  contract answers them. */
type AppList = Answer<'/api/c/{cluster}/apps'>;
type AppItem = NonNullable<AppList['items']>[number];
type AppDetail = NonNullable<Answer<'/api/c/{cluster}/apps/{origin}/{namespace}/{name}'>['data']>;
import { OVERVIEW_ANSWERS, OVERVIEW_CLUSTER } from './overview.fixture';

/**
 * The Applications list (#501): six applications in the four card states -
 * healthy, degraded, stopped and one whose health could not be read - and a
 * cluster too large to read across every namespace.
 */

const CLUSTER = OVERVIEW_CLUSTER;
export const APPS_PATH = `/c/${CLUSTER}/apps`;

const deployedAt = (days: number) => new Date(Date.UTC(2026, 11, 12 - days, 9, 0)).toISOString();

const APPS: AppItem[] = [
  {
    name: 'minigames', origin: 'part-of', namespace: 'games', namespaces: ['games'], health: 'healthy',
    workloads: 2, ready: 2, desired: 2,
    entry: { text: 'mg.home.lan:25565', kind: 'Service', name: 'mg' },
    cpu: '1.2', memory: '3.1 GiB', deployedAt: deployedAt(3), deployedAge: '3d', deployedBy: 'Deployment/mg-server',
  },
  {
    name: 'valheim', origin: 'helm', namespace: 'games', namespaces: ['games'], health: 'stopped',
    workloads: 1, ready: 0, desired: 0,
    entry: { text: '10.0.40.12:2456', kind: 'Service', name: 'valheim' },
    deployedAt: deployedAt(9), deployedAge: '9d', deployedBy: 'StatefulSet/valheim',
  },
  {
    name: 'shop', origin: 'argo', namespace: 'shop', namespaces: ['shop', 'shop-db'], health: 'degraded',
    workloads: 4, ready: 5, desired: 6,
    entry: { text: 'shop.example.com', href: 'https://shop.example.com', kind: 'Ingress', name: 'shop' },
    cpu: '800m', memory: '2.4 GiB', deployedAt: deployedAt(0), deployedAge: '5h', deployedBy: 'Deployment/shop-api',
  },
  {
    name: 'monitoring', origin: 'helm', namespace: 'monitoring', namespaces: ['monitoring'], health: 'healthy',
    workloads: 6, ready: 9, desired: 9,
    entry: { text: 'grafana.home.lan', href: 'https://grafana.home.lan', kind: 'Ingress', name: 'grafana' },
    cpu: '600m', memory: '4.0 GiB', deployedAt: deployedAt(12), deployedAge: '12d', deployedBy: 'Deployment/grafana',
  },
  {
    name: 'wiki', origin: 'instance', namespace: 'wiki', namespaces: ['wiki'], health: 'unknown',
    workloads: 1, ready: 1, desired: 1,
    unread: [{ kind: 'Deployment', name: 'wiki-db' }],
    entry: { text: 'wiki.home.lan', href: 'https://wiki.home.lan', kind: 'Ingress', name: 'wiki' },
    cpu: '100m', memory: '512 MiB', deployedAt: deployedAt(20), deployedAge: '20d', deployedBy: 'StatefulSet/wiki',
  },
  {
    name: 'tools', origin: 'namespace', namespace: 'tools', namespaces: ['tools'], health: 'healthy',
    workloads: 3, ready: 3, desired: 3,
    cpu: '200m', memory: '700 MiB', deployedAt: deployedAt(1), deployedAge: '1d', deployedBy: 'Deployment/adminer',
  },
];

const NAMESPACES = {
  state: 'ok',
  items: ['games', 'monitoring', 'shop', 'shop-db', 'tools', 'wiki'].map((name) => ({ name })),
} satisfies Answer<'/api/c/{cluster}/namespaces'>;

/** The menu with Applications in it, as the server sends it. */
function withApplications(nav: unknown): unknown {
  const menu = nav as { state: string; data: { groups: unknown[] } };
  return {
    ...menu,
    data: {
      ...menu.data,
      // A top-level entry ahead of the headings, as the server sends it.
      groups: [
        {
          key: 'apps',
          label: 'Applications',
          entry: true,
          deferred: false,
          items: [{ text: 'Applications', href: APPS_PATH, namespaced: true }],
        },
        ...menu.data.groups,
      ],
    },
  };
}

/** The Applications switch on the cluster (#520). */
const appsSwitch = (enabled: boolean) => ({ [`/api/c/${CLUSTER}/settings/apps`]: { enabled, writable: true } satisfies Answer<'/api/c/{cluster}/settings/apps'> });

function appsAnswers(list: AppList): Readonly<Record<string, unknown>> {
  return {
    ...OVERVIEW_ANSWERS,
    [`/api/c/${CLUSTER}/nav`]: withApplications(OVERVIEW_ANSWERS[`/api/c/${CLUSTER}/nav`]),
    [`/api/c/${CLUSTER}/namespaces`]: NAMESPACES,
    [`/api/c/${CLUSTER}/apps`]: list satisfies Answer<'/api/c/{cluster}/apps'>,
    ...appsSwitch(true),
  };
}

/** The overview with Applications off on the cluster: the menu as the server
 *  sends it then, with no Applications entry (#520). */
export const APPS_OFF_MENU_ANSWERS: Readonly<Record<string, unknown>> = { ...OVERVIEW_ANSWERS, ...appsSwitch(false) };

/** The overview with Applications on: the entry at the head of the menu. */
export const APPS_ON_MENU_ANSWERS: Readonly<Record<string, unknown>> = {
  ...OVERVIEW_ANSWERS,
  [`/api/c/${CLUSTER}/nav`]: withApplications(OVERVIEW_ANSWERS[`/api/c/${CLUSTER}/nav`]),
  ...appsSwitch(true),
};

export const APPS_ANSWERS = appsAnswers({ state: 'ok', items: APPS });

export const APPS_CHOOSE_ANSWERS = appsAnswers({
  state: 'unreadable',
  reason: {
    code: 'not_supported_here',
    message: 'choose a namespace: Pod and Secret across every namespace is more than the console reads at once',
  },
});

export const APPS_DENIED_ANSWERS = appsAnswers({
  state: 'unreadable',
  reason: { code: 'read_denied', message: 'you may not list Deployment, StatefulSet, DaemonSet, CronJob and Pod' },
});

/* -------------------------------------------------------------------------- */
/* The page of one application (#502)                                         */
/* -------------------------------------------------------------------------- */

/** One application's page address, its name one encoded segment. */
export const appPagePath = (origin: string, namespace: string, name: string, also: readonly string[] = []): string => {
  const base = `${APPS_PATH}/${origin}/${namespace}/${encodeURIComponent(name)}`;
  return also.length === 0 ? base : `${base}?${also.map((ns) => `namespace=${ns}`).join('&')}`;
};

type Check = NonNullable<AppDetail['components'][number]['check']>;
type Unread = NonNullable<AppItem['unread']>[number];

const check = (kind: string, namespace: string, name: string, state: Check['state'], text?: string): Check => ({
  kind, namespace, name, state, ...(text === undefined ? {} : { text }),
});

/** The list's application at `at`, which the pages below open. */
function appAt(at: number): AppItem {
  const app = APPS[at];
  if (app === undefined) throw new Error(`no application at ${String(at)}`);
  return app;
}

const MINIGAMES: AppDetail = {
  app: appAt(0),
  components: [
    {
      kind: 'Deployment', namespace: 'games', name: 'mg-server', resource: 'deployments', via: 'claim', ready: 1, desired: 1,
      images: ['example/minigames-server:2026.12'], chart: 'minigames-4.26.1', check: check('Deployment', 'games', 'mg-server', 'ok'),
    },
    {
      kind: 'Deployment', namespace: 'games', name: 'mg-backup', resource: 'deployments', via: 'claim', ready: 1, desired: 1,
      images: ['example/mg-backup:1.6'], chart: 'minigames-4.26.1', check: check('Deployment', 'games', 'mg-backup', 'ok'),
    },
    {
      kind: 'CronJob', namespace: 'games', name: 'mg-restart', resource: 'cronjobs', via: 'reference',
      images: ['bitnami/kubectl:1.34'], state: '0 5 * * *',
    },
    { kind: 'Service', namespace: 'games', name: 'mg', resource: 'services', via: 'selector', state: 'LoadBalancer' },
    { kind: 'Ingress', namespace: 'games', name: 'map', resource: 'ingresses', via: 'selector', hosts: ['map.home.lan'] },
    { kind: 'PersistentVolumeClaim', namespace: 'games', name: 'mg-data', resource: 'persistentvolumeclaims', via: 'reference', state: 'Bound · 20Gi' },
    { kind: 'Secret', namespace: 'games', name: 'mg-rcon', resource: 'secrets', via: 'reference' },
    { kind: 'Secret', namespace: 'games', name: 'map-tls', resource: 'secrets', via: 'reference' },
    {
      kind: 'Certificate', namespace: 'games', name: 'map', resource: 'certificates.cert-manager.io', via: 'reference',
      state: 'Ready', check: check('Certificate', 'games', 'map', 'ok', 'Ready'),
    },
    {
      kind: 'NetworkPolicy', namespace: 'games', name: 'default-deny', resource: 'networkpolicies', via: 'selector', state: 'Ingress',
      sharedWith: [{ origin: 'helm', namespace: 'games', name: 'valheim' }],
    },
  ],
  health: [
    {
      part: 'pods', health: 'healthy',
      items: [check('Deployment', 'games', 'mg-server', 'ok', '1/1'), check('Deployment', 'games', 'mg-backup', 'ok', '1/1')],
    },
    { part: 'rollouts', items: [check('Deployment', 'games', 'mg-server', 'ok'), check('Deployment', 'games', 'mg-backup', 'ok')] },
    { part: 'certificates', items: [check('Certificate', 'games', 'map', 'ok', 'Ready')] },
    { part: 'databases', items: [] },
  ],
  entries: [
    { text: 'map.home.lan', href: 'https://map.home.lan', kind: 'Ingress', name: 'map' },
    { text: 'mg.home.lan:25565', kind: 'Service', name: 'mg' },
  ],
};

const SHOP: AppDetail = {
  app: { ...appAt(2), health: 'progressing', measured: 5, pods: 6 },
  components: [
    {
      kind: 'Deployment', namespace: 'shop', name: 'shop-api', resource: 'deployments', via: 'claim', ready: 1, desired: 2,
      pods: 'progressing', images: ['ghcr.io/example/shop-api:2.14.0'],
      check: check('Deployment', 'shop', 'shop-api', 'progressing', '1/2 updated'),
    },
    {
      kind: 'Deployment', namespace: 'shop', name: 'shop-web', resource: 'deployments', via: 'claim', ready: 2, desired: 2,
      images: ['ghcr.io/example/shop-web:2.14.0'], check: check('Deployment', 'shop', 'shop-web', 'ok'),
    },
    {
      kind: 'Cluster', namespace: 'shop-db', name: 'shop-pg', resource: 'clusters.postgresql.cnpg.io', via: 'claim', ready: 2, desired: 2,
      images: ['ghcr.io/cloudnative-pg/postgresql:17.2'], state: '2/3 · Waiting for the instances to become active',
      check: check('Cluster', 'shop-db', 'shop-pg', 'failing', '2/3 · Waiting for the instances to become active'),
    },
    { kind: 'Service', namespace: 'shop', name: 'shop-api', resource: 'services', via: 'selector', state: 'ClusterIP' },
    { kind: 'Ingress', namespace: 'shop', name: 'shop', resource: 'ingresses', via: 'selector', hosts: ['shop.example.com'] },
    {
      kind: 'HTTPRoute', namespace: 'shop', name: 'shop-api', resource: 'httproutes.gateway.networking.k8s.io', via: 'selector',
      hosts: ['api.shop.example.com'],
    },
    { kind: 'Secret', namespace: 'shop', name: 'shop-api-env', resource: 'secrets', via: 'reference' },
    {
      kind: 'Certificate', namespace: 'shop', name: 'shop', resource: 'certificates.cert-manager.io', via: 'reference',
      state: 'Not ready: Failed', check: check('Certificate', 'shop', 'shop', 'failing', 'Not ready: Failed'),
    },
  ],
  health: [
    {
      part: 'pods', health: 'progressing',
      items: [check('Deployment', 'shop', 'shop-api', 'progressing', '1/2'), check('Deployment', 'shop', 'shop-web', 'ok', '2/2'),
        check('Cluster', 'shop-db', 'shop-pg', 'ok', '2/2')],
    },
    {
      part: 'rollouts',
      items: [check('Deployment', 'shop', 'shop-api', 'progressing', '1/2 updated'), check('Deployment', 'shop', 'shop-web', 'ok')],
    },
    { part: 'certificates', items: [check('Certificate', 'shop', 'shop', 'failing', 'Not ready: Failed')] },
    { part: 'databases', items: [check('Cluster', 'shop-db', 'shop-pg', 'failing', '2/3 · Waiting for the instances to become active')] },
  ],
  entries: [
    { text: 'shop.example.com', href: 'https://shop.example.com', kind: 'Ingress', name: 'shop' },
    { text: 'api.shop.example.com', href: 'https://api.shop.example.com', kind: 'HTTPRoute', name: 'shop-api' },
  ],
};

const denied = (kind: string, resource: string): Unread => ({ kind, state: 'denied', note: `${resource} is forbidden: User "frank" cannot list resource "${resource}"` });

const WIKI: AppDetail = {
  app: { ...appAt(4), unread: [denied('Pod', 'pods')] },
  components: [
    {
      kind: 'StatefulSet', namespace: 'wiki', name: 'wiki', resource: 'statefulsets', via: 'claim', ready: 1, desired: 1,
      images: ['requarks/wiki:2.5'], check: check('StatefulSet', 'wiki', 'wiki', 'ok'),
    },
    { kind: 'Service', namespace: 'wiki', name: 'wiki', resource: 'services', via: 'selector', state: 'ClusterIP' },
    { kind: 'Ingress', namespace: 'wiki', name: 'wiki', resource: 'ingresses', via: 'selector', hosts: ['wiki.home.lan'] },
    { kind: 'PersistentVolumeClaim', namespace: 'wiki', name: 'data-wiki-0', resource: 'persistentvolumeclaims', via: 'reference', state: 'Bound · 5Gi' },
  ],
  health: [
    { part: 'pods', health: 'unknown', items: [check('StatefulSet', 'wiki', 'wiki', 'ok', '1/1')], unread: [denied('Pod', 'pods')] },
    { part: 'rollouts', items: [check('StatefulSet', 'wiki', 'wiki', 'ok')] },
    { part: 'certificates', items: [], unread: [denied('Certificate', 'certificates')] },
    { part: 'databases', items: [], unread: [denied('Pod', 'pods')] },
  ],
  entries: [{ text: 'wiki.home.lan', href: 'https://wiki.home.lan', kind: 'Ingress', name: 'wiki' }],
  unread: [denied('Pod', 'pods'), denied('NetworkPolicy', 'networkpolicies'), denied('Certificate', 'certificates')],
};

function appPageAnswers(origin: string, namespace: string, name: string, detail: AppDetail): Readonly<Record<string, unknown>> {
  return {
    ...appsAnswers({ state: 'ok', items: APPS }),
    [`/api/c/${CLUSTER}/apps/${origin}/${namespace}/${name}`]: { state: 'ok', data: detail } satisfies Answer<'/api/c/{cluster}/apps/{origin}/{namespace}/{name}'>,
  };
}

export const APP_HEALTHY = { at: appPagePath('part-of', 'games', 'minigames'), answers: appPageAnswers('part-of', 'games', 'minigames', MINIGAMES) };
export const APP_DEGRADED = { at: appPagePath('argo', 'shop', 'shop', ['shop-db']), answers: appPageAnswers('argo', 'shop', 'shop', SHOP) };
export const APP_UNREADABLE = { at: appPagePath('instance', 'wiki', 'wiki'), answers: appPageAnswers('instance', 'wiki', 'wiki', WIKI) };
// An address no application can have: an origin the server does not know.
export const APP_BOGUS = { at: appPagePath('bogus', 'default', 'web'), answers: appPageAnswers('part-of', 'games', 'minigames', MINIGAMES) };
export const APP_OFF = {
  at: appPagePath('part-of', 'games', 'minigames'),
  answers: { ...appPageAnswers('part-of', 'games', 'minigames', MINIGAMES), ...appsSwitch(false) },
};
