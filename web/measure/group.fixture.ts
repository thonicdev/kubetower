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
