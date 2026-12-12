import { OVERVIEW_ANSWERS, OVERVIEW_CLUSTER } from './overview.fixture';

/**
 * The Applications list (#501): six applications in the four card states -
 * healthy, degraded, stopped and one whose health could not be read - and a
 * cluster too large to read across every namespace.
 */

const CLUSTER = OVERVIEW_CLUSTER;
export const APPS_PATH = `/c/${CLUSTER}/apps`;

const deployedAt = (days: number) => new Date(Date.UTC(2026, 11, 12 - days, 9, 0)).toISOString();

const APPS = [
  {
    name: 'minecraft', origin: 'part-of', namespace: 'games', namespaces: ['games'], health: 'healthy',
    workloads: 2, ready: 2, desired: 2,
    entry: { text: 'mc.home.lan:25565', kind: 'Service', name: 'mc' },
    cpu: '1.2', memory: '3.1 GiB', deployedAt: deployedAt(3), deployedAge: '3d', deployedBy: 'Deployment/mc-server',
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
};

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
const appsSwitch = (enabled: boolean) => ({ [`/api/c/${CLUSTER}/settings/apps`]: { enabled, writable: true } });

function appsAnswers(list: unknown): Readonly<Record<string, unknown>> {
  return {
    ...OVERVIEW_ANSWERS,
    [`/api/c/${CLUSTER}/nav`]: withApplications(OVERVIEW_ANSWERS[`/api/c/${CLUSTER}/nav`]),
    [`/api/c/${CLUSTER}/namespaces`]: NAMESPACES,
    [`/api/c/${CLUSTER}/apps`]: list,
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
