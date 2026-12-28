import { ExtraProblem, type ExtraAnswer } from './extras.fixture';
import { FAVOURITES_ANSWERS } from './group.fixture';
import { OVERVIEW_CLUSTER as CLUSTER } from './overview.fixture';

/* The page of the Extra heading, invented: what each extra's own route answers,
   with the fields its state is made of. */

export const EXTRA_PAGE_AT = `/c/${CLUSTER}/group/extra`;

const LABELS: Readonly<Record<string, string>> = {
  cnpg: 'Postgres (CNPG)',
  security: 'Security Center',
  kafka: 'Kafka Explorer',
  certmanager: 'Cert Manager',
  argocd: 'Delivery Center',
  kubecron: 'KubeCron',
  storage: 'Storage Inspector',
  dns: 'DNS',
  events: 'Event Intelligence',
  redis: 'Redis viewer',
  netinspect: 'Network Inspector',
  kubeadjust: 'KubeAdjust',
};

const many = <T>(n: number, one: (i: number) => T): T[] => Array.from({ length: n }, (_, i) => one(i));
const x = (path: string) => `/x/${CLUSTER}/${path}`;

const application = (i: number) => ({ namespace: 'argocd', name: `app-${String(i)}`, sync: 'Synced', health: 'Healthy', deleting: false });
const argocd = (n: number) => ({
  [x('argocd/')]: { applications: many(n, application), complete: true },
  [x('argocd/flux')]: { objects: [], complete: true, absent: 'kind_unknown', message: 'Flux CD is not installed.' },
  [x('argocd/settings')]: { tool: 'auto' },
  [x('argocd/report')]: { state: 'present', allWell: true, areas: [], sets: [], setTotal: 2, setFailing: 0, projects: [], projectTotal: 1 },
});
const kafka = (warnings: string[]) => ({
  [x('kafka/')]: { complete: true, pools: { state: 'read', complete: true }, clusters: many(2, (i) => ({ namespace: 'shop', name: `events-${String(i)}`, health: 'ready', warnings: i === 0 ? warnings : [], listeners: [], pools: [], brokers: 3, controllers: 3 })) },
});
const postgres = {
  [x('cnpg/')]: {
    complete: true,
    now: '2026-12-28T08:00:00Z',
    staleAfterHours: 24,
    certWarnDays: 14,
    sources: [],
    counts: {},
    clusters: many(3, (i) => ({ namespace: 'shop', name: `orders-${String(i)}`, health: i === 0 ? 'degraded' : 'healthy', archive: { state: 'ok' }, backup: { state: 'ok', late: false }, certs: { state: 'ok' } })),
  },
};
const certificates = (month: number) => ({
  [x('certmanager/')]: {
    installed: true,
    namespace: '',
    now: '2026-12-28T08:00:00Z',
    complete: true,
    notes: [],
    counts: { total: 9, expired: 0, week: 0, month, notReady: 0, renewalOverdue: 0, acmeFailing: 0, issuersBroken: 0 },
    ring: { ready: 9, notReady: 0, unknown: 0 },
    strip: [],
    certificates: [],
    shown: 0,
    issuers: { state: 'read', items: [], total: 2 },
    acme: { state: 'read', items: [], inFlight: 0 },
  },
});
const cron = (n: number) => ({
  [x('kubecron/')]: {
    collectedAt: '2026-12-28T08:00:00Z',
    complete: true,
    retained: { ok: true },
    history: { ok: true },
    collector: { state: 'ok' },
    counts: { total: n, missed: 0, unknown: 0, suspended: 0, active: 0, failing: 0, namespaces: 3 },
    cronJobs: many(n, (i) => ({ namespace: 'shop', name: `job-${String(i)}`, schedule: '0 * * * *', suspended: false, verdict: 'ok', activeCount: 0, runs: [] })),
  },
});
const storage = {
  [x('storage/')]: {
    namespace: '',
    now: '2026-12-28T08:00:00Z',
    complete: true,
    notes: [],
    counts: { claims: 9, bound: 9, pending: 0, lost: 0, volumes: 9, classes: 1, orphans: 0, warn: 0, bad: 0, unread: 0, measured: 9, shared: 0, snapshotted: 0 },
    claims: [],
    shown: 0,
    volumes: [],
    classes: [],
    snapshots: { state: 'absent' },
    volumesRead: { state: 'read' },
    classesRead: { state: 'read' },
  },
};
const security = {
  [x('security/')]: {
    cluster: CLUSTER,
    read: '2026-12-28T08:00:00Z',
    operator: true,
    sources: [{ kind: 'vulnerabilityreports', state: 'read', complete: true, reports: 212 }],
    totals: { critical: 23, high: 118, medium: 340, low: 512, unknown: 4 },
    affected: { critical: 9, high: 41, medium: 88 },
    imageCount: 37,
    exposedCount: 2,
    secretCount: 0,
    namespaces: [],
    images: [],
    workloads: [],
    total: 212,
    capped: true,
  },
};
const dns = {
  [x('dns/stats?span=1h')]: { state: 'read', span: '1h', namespace: 'kube-system', pods: [], upstreams: [], now: { qps: 412, nxdomain: 0.12, servfail: 0.001, p50: 0.001, p99: 0.018, cacheHit: 0.91 } },
};
const section = { state: 'read', complete: true };
const events = {
  [x('events/?window=1h')]: {
    namespace: '',
    window: '1h',
    since: '2026-12-28T07:00:00Z',
    generatedAt: '2026-12-28T08:00:00Z',
    tiles: Object.fromEntries(['warnings', 'crashLoop', 'oomKilled', 'failedScheduling', 'objectsTouched'].map((key) => [key, { count: 0, state: 'read' }])),
    causes: [],
    changes: [],
    pods: [],
    sources: { events: section, replicasets: section, controllerrevisions: section, pods: section, configmaps: section, nodes: section },
    truncated: false,
    complete: true,
  },
};

/** The same console with these extras on, in this order, and those off. */
function withExtras(base: Readonly<Record<string, unknown>>, on: readonly string[], off: readonly string[]): Readonly<Record<string, unknown>> {
  const nav = base[`/api/c/${CLUSTER}/nav`] as { state: string; data: { groups: readonly { key: string }[] } };
  const extra = { key: 'extra', label: 'Extra', deferred: false, items: on.map((key) => ({ text: LABELS[key], href: `/c/${CLUSTER}/x/${key}` })) };
  return {
    ...base,
    [`/api/c/${CLUSTER}/nav`]: { ...nav, data: { ...nav.data, groups: [...nav.data.groups.filter((group) => group.key !== 'extra'), extra] } },
    [`/api/c/${CLUSTER}/extensions`]: { state: 'ok', items: [...on, ...off].map((key) => ({ key, label: LABELS[key], enabled: on.includes(key), writable: true })) },
  };
}

type ExtraAnswers = Readonly<Record<string, ExtraAnswer>>;

/* One down, one with findings, two that will need a look, one refused, and one with nothing to judge. */
export const EXTRA_BUSY = {
  answers: withExtras(FAVOURITES_ANSWERS, ['argocd', 'certmanager', 'cnpg', 'dns', 'events', 'kafka', 'kubecron', 'security', 'storage'], ['redis', 'netinspect', 'kubeadjust']),
  extra: {
    ...argocd(84),
    ...certificates(3),
    ...postgres,
    ...dns,
    ...events,
    ...kafka(['A listener has no certificate.']),
    ...cron(47),
    ...security,
    [x('storage/')]: new ExtraProblem(403, { code: 'list_forbidden', message: 'You may not list the claims.' }),
  } satisfies ExtraAnswers,
};

export const EXTRA_FINE = {
  answers: withExtras(FAVOURITES_ANSWERS, ['certmanager', 'kubecron', 'storage'], ['kafka', 'cnpg', 'security']),
  extra: { ...certificates(0), ...cron(4), ...storage } satisfies ExtraAnswers,
};

/* The two favorites that are extras, by the same answers. */
export const FAVOURITES_EXTRAS: ExtraAnswers = { ...kafka(['A listener has no certificate.']), ...argocd(84) };
export const FAVOURITES_FINE_EXTRAS: ExtraAnswers = { ...kafka([]), ...argocd(12) };
