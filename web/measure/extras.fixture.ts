import type { components } from '../ui/src/api/schema';
import type { ApplicationDetail } from '../app/extras/argocd/application';
import type { DeliveryAnswer } from '../app/extras/argocd/data';
import type { FluxAnswer } from '../app/extras/argocd/flux';
import type { SettingsAnswer } from '../app/extras/argocd/settings';
import type { Tracked } from '../app/extras/argocd/tracked';
import type { Lag, Rows, StatementAnswer, Stats, Tables } from '../app/extras/cnpg/data';
import type { CollectorState } from '../app/extras/kubecron/data';
import type { ServiceAnswer } from '../app/extras/redis/data';
import type {
  GCWork,
  PerfReading,
  PodAnswer as RuntimePod,
  PyRecord,
  PyStacks,
  PythonMetricsState,
  PythonProcesses,
  ToolboxPlan,
  Tools,
} from '../app/extras/runtime/data';
import type { Application } from '../app/extras/argocd/data';
import type { Detail as CnpgDetail, Overview as CnpgOverview, PodAnswer as CnpgPod, Summary as CnpgSummary } from '../app/extras/cnpg/data';
import type { View as ArgoReport } from '../app/extras/argocd/report';
import type { Board, CronJob, HeatmapAnswer, RunAnswer } from '../app/extras/kubecron/data';
import type { Applied, Bar as AdjustBar, Page as AdjustPage, Row as AdjustRow, WorkloadCard as AdjustWorkload } from '../app/extras/kubeadjust/data';
import {
  CERTMANAGER_ISSUERS_AFTER,
  CERTMANAGER_ISSUERS_BEFORE,
  CERTMANAGER_NOBODY_BEFORE,
  CERTMANAGER_OVERVIEW,
  CERTMANAGER_TAB,
} from './certmanager.fixture';
import { DNS_ANSWERS, DNS_FAILED, DNS_FORWARD_ANSWERS, DNS_MANY_ZONES_ANSWERS, DNS_NO_METRICS_ANSWERS, DNS_REFUSED } from './dns.fixture';
import { EVENTS_ANSWERS, EVENTS_LONG_ANSWERS, EVENTS_REASONS_ANSWERS, eventsOddAnswers } from './events.fixture';
import { EVENTS_NODES_ANSWERS } from './events-nodes.fixture';
import { kafkaBrokerDownAnswers, kafkaDownAnswers, kafkaLargeAnswers, kafkaFiveAnswers, kafkaManyAnswers, kafkaPartialAnswers, kafkaSmallAnswers, kafkaWarnedAnswers, kafkaAclsCutAnswers, kafkaAclsRefusedAnswers, kafkaAnswers, kafkaClosedAnswers, kafkaGoneAnswers, kafkaGroupsUnreadAnswers, kafkaLockedAnswers, kafkaNoAclAnswers, kafkaNoGroupAnswers, kafkaSearchAnswers, kafkaSecretRefusedAnswers, kafkaTopicsHiddenAnswers, kafkaTopicGroupsAnswers, kafkaUnreadAnswers } from './kafka.fixture';
import { jvmClassHistogram } from './jvm-histogram.fixture';
import { jvmMemoryHistory } from './jvm-history.fixture';
import { jvmThreadDump } from './jvm-threads.fixture';
import type { Container as JvmContainer, Inspection as JvmInspection, Inventory as JvmInventory, PodAnswer as JvmPod } from '../app/extras/runtime/data';
import type { Deployment as RedisDeployment, InstanceAnswer, Inventory } from '../app/extras/redis/data';
import { configKey, configPath } from '../app/extras/security/data';
import { BADGE_ANSWERS, CASES as BADGE_CASES } from './netinspect-badges.fixture';
import { NETINSPECT_ANSWERS, NETINSPECT_AT, NETINSPECT_LONGEST_ANSWERS, NETINSPECT_MANY_ANSWERS, NETINSPECT_MANY_FOLDED_ANSWERS, NETINSPECT_NEW_ANSWERS, NETINSPECT_NEW_AT } from './netinspect.fixture';
import { PENDING_ANSWERS, PENDING_CHECKOUT, PENDING_CHECKS_ANSWERS, PENDING_LONG_ANSWERS, PENDING_NOMINATED_ANSWERS, PENDING_NOMINATED_AT, PENDING_POD, PENDING_POD_AT, PENDING_REFUSED, PENDING_SCALER_ANSWERS, PENDING_WORKLOAD_ANSWERS } from './pending.fixture';
import { SECURITY_POLICIES, SECURITY_POLICY } from './policies.fixture';
import { STORAGE_BARE, STORAGE_CLAIM, STORAGE_OVERVIEW, STORAGE_POD } from './storageinspector.fixture';
import {
  SECURITY_ABSENT,
  SECURITY_CHECKOUT,
  SECURITY_CHECKOUT_BRIEF,
  SECURITY_CLUSTER,
  SECURITY_COMPLIANCE,
  SECURITY_CONFIG,
  SECURITY_CONFIG_PATH,
  SECURITY_INSTALL_PLAN,
  SECURITY_OVERVIEW,
  SECURITY_PREREQ,
  SECURITY_RBAC,
} from './security.fixture';
import { SECURITY_CHECKOUT_SBOM, withBriefSignature, withSignature, withSupply } from './sbom.fixture';

/**
 * The shipped extras' main pages, each answered with a small, tidy,
 * invented cluster: the `extra-<key>` scenes of `main.tsx`, which
 * `shot-extras.mjs` photographs for Settings > Extra's preview.
 *
 * **A picture, not a measurement.** Every body is typed against the extra's own
 * `data.ts`, so a field renamed there fails `tsc` here; nothing checks that the
 * Go routes still write this shape (the harness's limit 1).
 *
 * Every name is invented and neutral (shop, payments, checkout-api, …). Times
 * are measured back from the moment the module loads, so the page reads as
 * fresh whenever it is opened; the screenshot script freezes the clock, which
 * makes two runs draw the same pixels.
 */

export const EXTRA_CLUSTER = 'production';

/** A refusal the route writes: its status and its problem body. */
export class ExtraProblem {
  readonly status: number;
  readonly body: unknown;
  constructor(status: number, body: unknown) {
    this.status = status;
    this.body = body;
  }
}

/** An answer: a JSON body sent with 200, or an `ExtraProblem`. */
export type ExtraAnswer = unknown;

const NOW = Date.now();
const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;
const at = (msAgo: number): string => new Date(NOW - msAgo).toISOString();
const ahead = (msAhead: number): string => new Date(NOW + msAhead).toISOString();
const base = (key: string): string => `/x/${EXTRA_CLUSTER}/${key}/`;
/** The three spans of the DNS page, all answered the same. */
const dnsStats = (answer: unknown): Record<string, unknown> =>
  Object.fromEntries(['15m', '1h', '6h'].map((span) => [`${base('dns')}stats?span=${span}`, answer]));

/* -------------------------------------------------------------------------- */
/* Argo CD - the Delivery Center                                               */
/* -------------------------------------------------------------------------- */

const GIT = 'https://git.example.com/platform/deploy.git';

function app(
  project: string,
  namespace: string,
  name: string,
  over: Partial<Application> = {},
): Application {
  return {
    namespace: 'argocd',
    name,
    sync: 'Synced',
    health: 'Healthy',
    deleting: false,
    project,
    destination: { server: 'https://kubernetes.default.svc', namespace },
    outOfSyncCount: 0,
    source: { repoURL: GIT, path: `apps/${name}`, targetRevision: 'main' },
    revision: '4f9c2e1a7b3d5c8e9f0a1b2c3d4e5f6a7b8c9d0e',
    automatedSync: true,
    lastSync: { phase: 'Succeeded', startedAt: at(2 * HOUR + 40_000), finishedAt: at(2 * HOUR) },
    ...over,
  };
}

const ARGO_APPS: Application[] = [
  app('shop', 'shop', 'storefront'),
  app('shop', 'shop', 'checkout-api', {
    sync: 'OutOfSync',
    outOfSyncCount: 2,
    lastSync: { phase: 'Succeeded', startedAt: at(26 * HOUR), finishedAt: at(26 * HOUR - 30_000) },
  }),
  app('shop', 'shop', 'catalog-service'),
  app('shop', 'shop', 'search-indexer', {
    health: 'Progressing',
    healthMessage: 'Waiting for rollout to finish: 1 of 3 updated replicas are available...',
  }),
  app('payments', 'payments', 'payments-gateway'),
  app('payments', 'payments', 'ledger-worker', {
    health: 'Degraded',
    healthMessage: 'Deployment "ledger-worker" exceeded its progress deadline',
    lastSync: {
      phase: 'Failed',
      startedAt: at(35 * MINUTE),
      finishedAt: at(34 * MINUTE),
      message: 'one or more objects failed to apply: admission webhook denied the request',
    },
  }),
  app('payments', 'payments', 'fraud-scoring'),
  app('platform', 'ingress-nginx', 'ingress-nginx', {
    source: { repoURL: 'https://kubernetes.github.io/ingress-nginx', chart: 'ingress-nginx', targetRevision: '4.11.3' },
  }),
  app('platform', 'cert-manager', 'cert-manager', {
    source: { repoURL: 'https://charts.jetstack.io', chart: 'cert-manager', targetRevision: 'v1.16.1' },
  }),
  app('platform', 'observability', 'prometheus-stack', {
    source: { repoURL: 'https://prometheus-community.github.io/helm-charts', chart: 'kube-prometheus-stack', targetRevision: '65.1.0' },
  }),
];

const ARGO_REPORT: ArgoReport = {
  collected: at(0),
  state: 'present',
  allWell: false,
  sync: [],
  health: [],
  areas: [],
  offenders: [],
  causes: [],
  sets: [],
  setTotal: 2,
  setFailing: 0,
  projects: [
    { namespace: 'argocd', name: 'shop', description: 'Customer-facing storefront and checkout', applications: 4, offending: 2 },
    { namespace: 'argocd', name: 'payments', description: 'Payment processing and ledger', applications: 3, offending: 1 },
    { namespace: 'argocd', name: 'platform', description: 'Ingress, certificates and monitoring', applications: 3, offending: 0 },
  ],
  projectTotal: 3,
  notes: [],
};

export /** What the resource route answers for an OutOfSync Deployment whose image
 *  git moved: the sync word and Argo CD's own diff. */
const ARGOCD_TAB_ANSWERS: Readonly<Record<string, unknown>> = {
  [`${base('argocd')}resource?kind=deployments&name=checkout-api&namespace=shop`]: {
    kind: 'Deployment',
    namespace: 'shop',
    name: 'checkout-api',
    managed: true,
    via: 'annotation',
    copied: false,
    application: {
      namespace: 'argocd',
      name: 'checkout',
      deleting: false,
      source: { repoURL: 'https://git.example.com/shop/deploy.git', path: 'checkout', targetRevision: 'main' },
      destination: { name: 'in-cluster', namespace: 'shop' },
      sync: 'OutOfSync',
      syncRevision: 'c0ffee1234',
      health: 'Healthy',
      automatedSync: false,
      history: [],
      conditions: [],
      resources: [],
    },
    resource: { group: 'apps', kind: 'Deployment', namespace: 'shop', name: 'checkout-api', status: 'OutOfSync', requiresPruning: false },
    syncedRevision: 'beefcafe99',
    drift: { compared: true, masked: false, fields: [] },
    argoDiff: {
      compared: true,
      masked: false,
      setup: false,
      fields: [
        { path: 'spec.template.spec.containers[name=api].image', applied: 'shop/checkout-api:2.14.0', live: 'shop/checkout-api:2.13.2', change: 'changed' },
        { path: 'spec.replicas', applied: '4', live: '2', change: 'changed' },
      ],
    },
  } satisfies Tracked,
};

const ARGOCD_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  [base('argocd')]: { applications: ARGO_APPS, complete: true } satisfies DeliveryAnswer,
  [`${base('argocd')}report`]: ARGO_REPORT,
  // Argo CD's own UI is set, so each Application links to it.
  [`${base('argocd')}settings`]: { tool: 'auto', argoUrl: 'https://argocd.example.com' } satisfies SettingsAnswer,
  // Flux CD is not installed: the page says nothing of it.
  [`${base('argocd')}flux`]: { objects: [], complete: true, absent: 'kind_unknown', message: 'This cluster serves no kustomizations.kustomize.toolkit.fluxcd.io, so Flux CD is not installed on it.' } satisfies FluxAnswer,
};

/** One Application, with a long name: its page, where Argo CD's own is one press away. */
const ARGOCD_APP = { namespace: 'argocd', name: 'storefront-checkout-europe-west' };
/** As long as a name made by a generator gets. */
const ARGOCD_LONG = 'storefront-checkout-europe-west-payments-reconciliation-preview';
const argocdApp = (name: string, over: Partial<ApplicationDetail> = {}): Readonly<Record<string, ExtraAnswer>> => ({
  ...ARGOCD_ANSWERS,
  [`${base('argocd')}applications/${ARGOCD_APP.namespace}/${name}`]: {
    ...ARGOCD_APP,
    name,
    project: 'shop',
    deleting: false,
    source: { repoURL: GIT, path: 'apps/checkout', targetRevision: 'main' },
    destination: { server: 'https://kubernetes.default.svc', namespace: 'shop' },
    sync: 'Synced',
    syncRevision: '4f9c2e1a7b3d5c8e9f0a1b2c3d4e5f6a7b8c9d0e',
    health: 'Healthy',
    automatedSync: true,
    history: [],
    conditions: [],
    resources: [
      { group: 'apps', kind: 'Deployment', namespace: 'shop', name: 'checkout-api', status: 'Synced', health: 'Healthy', requiresPruning: false, path: 'deployments' },
      { kind: 'Service', namespace: 'shop', name: 'checkout-api', status: 'Synced', health: 'Healthy', requiresPruning: false, path: 'services' },
    ],
    ...over,
  } satisfies ApplicationDetail,
});
/** Its resources and its server named as long as they get, and a health message holding a digest. */
const ARGOCD_LONG_PARTS: Partial<ApplicationDetail> = {
  healthMessage: `Back-off pulling image "registry.example.com/shop/checkout-api@sha256:${'0a1b2c3d'.repeat(8)}"`,
  destination: { server: 'https://a1b2c3d4e5f60718293a4b5c6d7e8f90.gr7.eu-west-3.clusters.example.com:6443', namespace: 'shop-checkout-preview' },
  resources: [
    { group: 'apps', kind: 'Deployment', namespace: 'shop-checkout-preview', name: ARGOCD_LONG, status: 'Synced', health: 'Healthy', requiresPruning: false, path: 'deployments' },
    { group: 'gateway.example.com', kind: 'BackendTrafficPolicyAttachment', namespace: 'shop-checkout-preview', name: `${ARGOCD_LONG}-retries`, status: 'OutOfSync', health: 'Progressing', requiresPruning: true },
    { group: 'admissionregistration.k8s.io', kind: 'ValidatingAdmissionPolicyBinding', name: 'storefrontcheckouteuropewestpaymentsreconciliationpreview', status: 'OutOfSync', requiresPruning: true },
    { kind: 'Service', namespace: 'shop-checkout-preview', name: ARGOCD_LONG, status: 'Synced', health: 'Healthy', requiresPruning: false, path: 'services' },
  ],
};

/* -------------------------------------------------------------------------- */
/* KubeCron                                                                    */
/* -------------------------------------------------------------------------- */

/**
 * One CronJob, its last and next fire given as time ago and time ahead. They
 * agree with its schedule at the instant `shot-extras.mjs` freezes the clock,
 * a Wednesday at 09:40 UTC; opened at any other moment they are only plausible.
 */
function cron(
  namespace: string,
  name: string,
  schedule: string,
  fire: { ago: number; ahead: number },
  history: { runs: number; failed: number; avg: number; max: number },
  over: Partial<CronJob> = {},
): CronJob {
  const last = at(fire.ago);
  return {
    namespace,
    name,
    schedule,
    suspended: false,
    verdict: 'ok',
    nextAt: ahead(fire.ahead),
    lastScheduleTime: last,
    lastSuccessfulTime: last,
    activeCount: 0,
    runs: [],
    history: {
      runs: history.runs,
      failed: history.failed,
      avgDurationMs: history.avg,
      maxDurationMs: history.max,
      ...(history.failed > 0 ? { lastFailure: at(3 * DAY + 2 * HOUR + 40 * MINUTE) } : {}),
    },
    ...over,
  };
}

const CRONJOBS: CronJob[] = [
  cron('shop', 'sitemap-generator', '0 */6 * * *', { ago: 3 * HOUR + 40 * MINUTE, ahead: 2 * HOUR + 20 * MINUTE }, { runs: 28, failed: 0, avg: 42_000, max: 61_000 }),
  cron('shop', 'abandoned-cart-mailer', '*/30 * * * *', { ago: 10 * MINUTE, ahead: 20 * MINUTE }, { runs: 336, failed: 2, avg: 8_400, max: 19_000 }),
  cron('payments', 'ledger-reconcile', '15 2 * * *', { ago: 7 * HOUR + 25 * MINUTE, ahead: 16 * HOUR + 35 * MINUTE }, { runs: 7, failed: 0, avg: 312_000, max: 388_000 }),
  cron('payments', 'invoice-export', '0 5 * * 1-5', { ago: 4 * HOUR + 40 * MINUTE, ahead: 19 * HOUR + 20 * MINUTE }, { runs: 5, failed: 3, avg: 95_000, max: 140_000 }, {
    lastSuccessfulTime: at(4 * DAY + 4 * HOUR + 40 * MINUTE),
    history: { runs: 5, failed: 3, lastFailure: at(4 * HOUR + 38 * MINUTE), avgDurationMs: 95_000, maxDurationMs: 140_000, failing: true },
  }),
  cron('data', 'warehouse-sync', '0 * * * *', { ago: 40 * MINUTE, ahead: 20 * MINUTE }, { runs: 168, failed: 1, avg: 121_000, max: 245_000 }, {
    activeCount: 1,
  }),
  cron('data', 'postgres-backup', '30 1 * * *', { ago: 8 * HOUR + 10 * MINUTE, ahead: 15 * HOUR + 50 * MINUTE }, { runs: 7, failed: 0, avg: 540_000, max: 610_000 }),
  cron('platform', 'certificate-audit', '0 8 * * 1', { ago: 2 * DAY + HOUR + 40 * MINUTE, ahead: 4 * DAY + 22 * HOUR + 20 * MINUTE }, { runs: 1, failed: 0, avg: 15_000, max: 15_000 }, {
    suspended: true,
    verdict: 'suspended',
  }),
];

const COLLECTOR = {
  state: 'ok' as const,
  via: 'label' as const,
  source: 'found by its label in namespace kubecron (Service kubecron-collector), read without a token',
  observedSince: at(400 * DAY),
  metricsEnabled: true,
  runDays: 30,
  logDays: 7,
} satisfies CollectorState;

const CRON_BOARD: Board & { cronJobs: CronJob[] } = {
  collectedAt: at(0),
  complete: true,
  retained: { ok: true },
  history: { ok: true, detail: 'Run history from the collector, over the last 7 days.' },
  collector: COLLECTOR,
  counts: { total: 7, missed: 0, unknown: 0, suspended: 1, active: 1, failing: 1, namespaces: 4 },
  cronJobs: CRONJOBS,
};

/** A deterministic, uneven run count for day `d` of a CronJob: a busy job
 *  every day, a weekday job on weekdays, a rare failure, and the last
 *  `recentFailures` days failed. */
function days(seed: number, perDay: number, weekdaysOnly: boolean, failEvery: number, recentFailures = 0): HeatmapAnswer['cronJobs'][number]['days'] {
  const out: HeatmapAnswer['cronJobs'][number]['days'] = [];
  const today = new Date(NOW);
  for (let back = 371; back >= 0; back -= 1) {
    const day = new Date(Date.UTC(today.getUTCFullYear(), today.getUTCMonth(), today.getUTCDate() - back));
    const weekday = day.getUTCDay();
    if (weekdaysOnly && (weekday === 0 || weekday === 6)) continue;
    const failed = (back * 7 + seed) % failEvery === 0 || back < recentFailures ? 1 : 0;
    const total = perDay + ((back * 3 + seed) % 3);
    out.push({ day: day.toISOString().slice(0, 10), total, succeeded: total - failed, running: 0, failed });
  }
  return out;
}

const CRON_HEATMAP: HeatmapAnswer = {
  collector: COLLECTOR,
  complete: true,
  windowDays: 365,
  runDays: 365,
  observedSince: at(400 * DAY),
  cronJobs: [
    { namespace: 'shop', name: 'sitemap-generator', days: days(1, 4, false, 307) },
    { namespace: 'shop', name: 'abandoned-cart-mailer', days: days(2, 46, false, 151) },
    { namespace: 'payments', name: 'ledger-reconcile', days: days(3, 1, false, 263) },
    { namespace: 'payments', name: 'invoice-export', days: days(4, 1, true, 211, 6) },
    { namespace: 'data', name: 'warehouse-sync', days: days(5, 24, false, 181) },
    { namespace: 'data', name: 'postgres-backup', days: days(6, 1, false, 389) },
  ],
  unread: [],
};

/** One CronJob's page: its name, its schedule and its calendar. */
const kubecronJob = (namespace: string, name: string) => ({
  namespace,
  name,
  answer(cluster: string): Readonly<Record<string, ExtraAnswer>> {
    return {
      [`/x/${cluster}/kubecron/cronjobs/${namespace}/${name}`]: {
        cronJob: cron(namespace, name, '0 5 * * 1-5', { ago: 4 * HOUR, ahead: 20 * HOUR }, { runs: 5, failed: 0, avg: 95_000, max: 140_000 }),
        collector: COLLECTOR,
        daily: { windowDays: 365, observedSince: at(400 * DAY), days: days(4, 1, true, 211) },
        runs: {
          runs: [0, 1, 2].map((back) => ({
            id: `run-${String(back)}`,
            pod: `${name}-2946${String(back)}`,
            trigger: back === 1 ? 'manual' : 'schedule',
            startedAt: at(4 * HOUR + back * DAY),
            status: back === 2 ? 'failed' : 'succeeded',
            exitCode: back === 2 ? 1 : 0,
            retryCount: back === 2 ? 3 : 0,
            logSizeBytes: 4096,
            durationMs: 95_000,
            maxCpuMillicores: 120,
            maxMemoryBytes: 96 * 1024 * 1024,
          })),
        },
      },
      [`/x/${cluster}/kubecron/runs/run-0`]: {
        run: { id: 'run-0', pod: `${name}-29460`, trigger: 'schedule', startedAt: at(4 * HOUR), status: 'succeeded', exitCode: 0, retryCount: 0, logSizeBytes: 212, durationMs: 95_000 },
        namespace,
        cronJob: name,
        collector: COLLECTOR,
        podExists: false,
        log: {
          lines: [
            { at: at(4 * HOUR), text: 'level=info msg="export started" invoices=128' },
            { at: at(4 * HOUR - 40_000), text: 'level=warn msg="slow answer from the archive" ms=1840' },
            { at: at(4 * HOUR - 95_000), text: 'level=info msg="export done" written=128 skipped=0' },
          ],
          sizeBytes: 212,
          expired: false,
          truncated: false,
          running: false,
        },
      } satisfies RunAnswer,
    };
  },
});
export const KUBECRON_JOB = kubecronJob('payments', 'invoice-export-to-the-accounting-archive');
/** As long as a CronJob's name may be: 52 characters. */
export const KUBECRON_LONG = kubecronJob('payments-reconciliation-europe-west', 'nightly-warehouse-reconciliation-export-to-reporting');

export const KUBECRON_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  [base('kubecron')]: CRON_BOARD,
  [`${base('kubecron')}daily`]: CRON_HEATMAP,
};

/* -------------------------------------------------------------------------- */
/* KubeAdjust - the overview                                                   */
/* -------------------------------------------------------------------------- */

function finding(over: Partial<AdjustRow>): AdjustRow {
  return {
    workload: 'checkout-api',
    workloadKind: 'Deployment',
    namespace: 'shop',
    pod: 'checkout-api-6d8f7c9b5-2xkqp',
    podCount: 3,
    container: 'app',
    resource: 'Memory',
    kind: 'overkill',
    action: 'Reduce request',
    message: 'Uses a fraction of what it requests',
    current: '2.00 GiB',
    suggested: '768 MiB',
    appliesToBoth: false,
    warnings: [],
    kubectl: '',
    scope: 'Deployment checkout-api · shop',
    confidence: 'high',
    insufficientData: false,
    ...over,
  };
}

const ADJUST_TOP: AdjustRow[] = [
  finding({
    workload: 'ledger-worker',
    namespace: 'payments',
    pod: 'ledger-worker-7b9d5f6c4-q8mzn',
    podCount: 2,
    kind: 'danger',
    action: 'Increase limit',
    message: 'Container was OOMKilled - memory limit is too low',
    current: '512 MiB',
    suggested: '896 MiB',
    warnings: ['3 restarts observed (OOMKilled)'],
    kubectl: 'kubectl set resources deployment/ledger-worker -c app --limits=memory=896Mi -n payments',
    scope: 'Deployment ledger-worker · payments',
  }),
  finding({
    workload: 'search-indexer',
    pod: 'search-indexer-0',
    workloadKind: 'StatefulSet',
    podCount: 1,
    resource: 'CPU',
    kind: 'warning',
    action: 'Increase request',
    message: 'Runs above its request most of the week',
    current: '250m',
    suggested: '600m',
    kubectl: 'kubectl set resources statefulset/search-indexer -c app --requests=cpu=600m -n shop',
    scope: 'StatefulSet search-indexer · shop',
    confidence: 'medium',
  }),
  finding({
    kubectl: 'kubectl set resources deployment/checkout-api -c app --requests=memory=768Mi -n shop',
  }),
  finding({
    workload: 'storefront',
    pod: 'storefront-5c7d8f9b6-h4tlw',
    podCount: 3,
    resource: 'CPU',
    current: '1000m',
    suggested: '300m',
    kubectl: 'kubectl set resources deployment/storefront -c web --requests=cpu=300m -n shop',
    container: 'web',
    scope: 'Deployment storefront · shop',
  }),
];

const ADJUST_PAGE: AdjustPage = {
  cluster: EXTRA_CLUSTER,
  namespace: '',
  namespaces: ['data', 'observability', 'payments', 'shop'],
  notes: [
    { ok: true, label: 'Usage', detail: 'Prometheus, 7 days of series' },
    { ok: true, label: 'Node capacity', detail: '4 node(s)' },
    { ok: true, label: 'Disk', detail: 'read from every kubelet' },
  ],
  window: 'read',
  ready: true,
  workloads: 20,
  counts: [
    { kind: 'danger', label: 'At risk', count: 1 },
    { kind: 'warning', label: 'Worth looking at', count: 3 },
    { kind: 'overkill', label: 'Over-provisioned', count: 4 },
  ],
  categories: [
    { key: 'cpu', label: 'CPU', count: 4 },
    { key: 'memory', label: 'Memory', count: 3 },
    { key: 'storage', label: 'Storage', count: 1 },
  ],
  groups: [],
  commands: [],
  headline: {
    scope: 'this cluster',
    atRisk: 1,
    worth: 3,
    over: 4,
    reclaimCPU: '2.40 cores',
    reclaimMemory: '5.25 GiB',
    reclaimWorkloads: 4,
    usedOfRequestedCPU: 31,
    usedOfRequestedMemory: 54,
  },
  top: ADJUST_TOP,
  totals: {
    namespaces: 4,
    cpuTotal: '4.10 cores',
    cpuAvg: '1.03 cores',
    memTotal: '13.8 GiB',
    memAvg: '3.44 GiB',
    source: '7 days of usage',
    fromRequests: false,
  },
  namespaceCards: [
    { name: 'shop', pods: 9, workloads: 4, findings: 3, measured: true, band: 'overcommit', worst: 'warning', cpuRatio: '×3.1', memRatio: '×2.5', cpuRequest: '4.20 cores', cpuUsed: '1.35 cores', memRequest: '9.00 GiB', memUsed: '3.66 GiB', coverage: '', cpuIdle: '2.85 cores', memIdle: '5.34 GiB' },
    { name: 'payments', pods: 6, workloads: 4, findings: 3, measured: true, band: 'high', worst: 'danger', cpuRatio: '×1.9', memRatio: '×1.1', cpuRequest: '1.80 cores', cpuUsed: '950m', memRequest: '4.00 GiB', memUsed: '3.60 GiB', coverage: '', cpuIdle: '850m', memIdle: '400 MiB' },
    { name: 'data', pods: 4, workloads: 3, findings: 1, measured: true, band: 'ok', worst: 'overkill', cpuRatio: '×1.4', memRatio: '×1.3', cpuRequest: '1.50 cores', cpuUsed: '1.05 cores', memRequest: '6.00 GiB', memUsed: '4.60 GiB', coverage: '', cpuIdle: '450m', memIdle: '1.40 GiB' },
    { name: 'observability', pods: 9, workloads: 9, findings: 1, measured: true, band: 'ok', worst: 'overkill', cpuRatio: '×1.6', memRatio: '×1.2', cpuRequest: '1.20 cores', cpuUsed: '750m', memRequest: '2.40 GiB', memUsed: '1.90 GiB', coverage: '', cpuIdle: '450m', memIdle: '500 MiB' },
  ],
  nodeCards: null,
  nodeStates: null,
  cards: null,
  partial: '',
};

/** One namespace's answer: its suggestions, and the commands behind them. */
const ADJUST_SHOP_ROWS = ADJUST_TOP.filter((row) => row.namespace === 'shop');

/** A resource of a container, its marks in percent of its limit. */
const sized = (label: string, status: AdjustBar['status'], [mean, peak, request, limit]: [string, string, string, string], [usePct, peakPct, reqPct]: [number, number, number], headroom: string): AdjustBar => ({
  label,
  measured: true,
  status,
  mean,
  peak,
  request,
  limit,
  usePct,
  reqPct,
  peakPct,
  pct: usePct,
  scale: 'limit',
  headroom,
  unbounded: false,
  insufficient: false,
});

const workload = (name: string, kind: string, container: string, pods: readonly [string, string, string][], cpu: AdjustBar, memory: AdjustBar): AdjustWorkload => {
  const findings = ADJUST_SHOP_ROWS.filter((row) => row.workload === name);
  return {
    workload: name,
    kind,
    namespace: 'shop',
    replicas: pods.length,
    qos: 'Burstable',
    managed: [],
    worst: findings[0]?.kind ?? '',
    containers: [
      {
        name: container,
        restarts: 0,
        crashLooping: false,
        oomKilled: false,
        oomKilledEarlier: false,
        memoryRaised: null,
        cpu,
        memory,
        ephemeral: { ...sized('Ephemeral', 'none', ['', '', '', ''], [0, 0, 0], ''), measured: false, pct: null },
        pods: pods.map(([pod, podCPU, podMemory]) => ({ pod, cpu: podCPU, memory: podMemory, measured: true })),
      },
    ],
    findings,
    volumes: [],
    storageOK: true,
  };
};

const ADJUST_SHOP_CARDS: AdjustWorkload[] = [
  workload(
    'search-indexer',
    'StatefulSet',
    'app',
    [['search-indexer-0', '410m', '1.21 GiB']],
    sized('CPU', 'warning', ['410m', '560m', '250m', '1000m'], [41, 56, 25], '440m'),
    sized('Memory', 'healthy', ['1.21 GiB', '1.38 GiB', '1.50 GiB', '2.00 GiB'], [60.5, 69, 75], '635 MiB'),
  ),
  workload(
    'checkout-api',
    'Deployment',
    'app',
    [
      ['checkout-api-6d8f7c9b5-2xkqp', '190m', '540 MiB'],
      ['checkout-api-6d8f7c9b5-9wd4r', '170m', '515 MiB'],
      ['checkout-api-6d8f7c9b5-kv7tm', '180m', '530 MiB'],
    ],
    sized('CPU', 'healthy', ['180m', '260m', '250m', '600m'], [30, 43.3, 41.7], '340m'),
    sized('Memory', 'overkill', ['528 MiB', '610 MiB', '2.00 GiB', '3.00 GiB'], [17.2, 19.9, 66.7], '2.40 GiB'),
  ),
  workload(
    'storefront',
    'Deployment',
    'web',
    [
      ['storefront-5c7d8f9b6-h4tlw', '95m', '212 MiB'],
      ['storefront-5c7d8f9b6-n2v8c', '88m', '205 MiB'],
      ['storefront-5c7d8f9b6-q6zjd', '102m', '220 MiB'],
    ],
    sized('CPU', 'overkill', ['94m', '210m', '1000m', '2000m'], [4.7, 10.5, 50], '1.79 cores'),
    sized('Memory', 'healthy', ['211 MiB', '248 MiB', '320 MiB', '512 MiB'], [41.2, 48.4, 62.5], '264 MiB'),
  ),
  workload(
    'cart',
    'Deployment',
    'app',
    [
      ['cart-84b6d5f7c-7hs2n', '62m', '148 MiB'],
      ['cart-84b6d5f7c-pl9xg', '58m', '141 MiB'],
    ],
    sized('CPU', 'healthy', ['60m', '96m', '100m', '200m'], [30, 48, 50], '104m'),
    sized('Memory', 'healthy', ['145 MiB', '171 MiB', '192 MiB', '256 MiB'], [56.6, 66.8, 75], '85 MiB'),
  ),
];

const shopRows = (kind: AdjustRow['kind']) => ADJUST_SHOP_ROWS.filter((row) => row.kind === kind);
const shopCount = (resource: string) => ADJUST_SHOP_ROWS.filter((row) => row.resource === resource).length;

const ADJUST_NAMESPACE: AdjustPage = {
  ...ADJUST_PAGE,
  namespace: 'shop',
  workloads: ADJUST_SHOP_CARDS.length,
  counts: [
    { kind: 'danger', label: 'At risk', count: 0 },
    { kind: 'warning', label: 'Worth looking at', count: shopRows('warning').length },
    { kind: 'overkill', label: 'Over-provisioned', count: shopRows('overkill').length },
  ],
  categories: [
    { key: 'cpu', label: 'CPU', count: shopCount('CPU') },
    { key: 'memory', label: 'Memory', count: shopCount('Memory') },
    { key: 'storage', label: 'Storage', count: 0 },
  ],
  groups: [
    { kind: 'warning', label: 'warning', mark: '●', rows: shopRows('warning') },
    { kind: 'overkill', label: 'over-provisioned', mark: '▼', rows: shopRows('overkill') },
  ],
  headline: {
    scope: 'shop',
    atRisk: 0,
    worth: shopRows('warning').length,
    over: shopRows('overkill').length,
    reclaimCPU: '2.10 cores',
    reclaimMemory: '3.75 GiB',
    reclaimWorkloads: 2,
    usedOfRequestedCPU: 32,
    usedOfRequestedMemory: 41,
  },
  cards: ADJUST_SHOP_CARDS,
  commands: ADJUST_SHOP_ROWS.map((row) => row.kubectl).filter((command) => command !== ''),
  namespaceCards: null,
};

const ENDS = ['', '-preprod-eu-west-3', '-canary', '-staging', '-loadtest-2026', '-batch-of-every-customer-notification', '-eu', '-us-east-1'];
const MANY_CARDS: AdjustPage = { ...ADJUST_PAGE, namespaceCards: [
  ...(ADJUST_PAGE.namespaceCards ?? []),
  { name: 'batch', pods: 5, workloads: 3, findings: 0, measured: true, band: 'norequests', worst: '', cpuRatio: 'none set', memRatio: 'none set', cpuRequest: '0m', cpuUsed: '120m', memRequest: '0 KiB', memUsed: '310 MiB', coverage: '4 of 5 containers reported usage', cpuIdle: '', memIdle: '' },
  ...ENDS.slice(1).flatMap((end) => (ADJUST_PAGE.namespaceCards ?? []).map((c) => ({ ...c, name: c.name + end }))),
] };

export const KUBEADJUST_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  [base('kubeadjust')]: ADJUST_PAGE,
  [`${base('kubeadjust')}?ns=shop`]: ADJUST_NAMESPACE,
};

/** Every way a suggestion is applied or not, one workload each: checkout-api
 *  is taken, storefront is Argo CD's, search-indexer is refused by the cluster,
 *  image-resize changed after its preview, price-import is a CronJob. */
const ADJUST_APPLY_ROWS: AdjustRow[] = [
  ...ADJUST_SHOP_ROWS,
  finding({ workload: 'image-resize', pod: 'image-resize-6c5b8d7f9-m2vkd', podCount: 2, container: 'worker', resource: 'CPU', current: '800m', suggested: '250m', kubectl: 'kubectl set resources deployment/image-resize -c worker --requests=cpu=250m -n shop' }),
  finding({ workload: 'price-import', workloadKind: 'CronJob', podCount: 1, container: 'import', current: '1.00 GiB', suggested: '384 MiB', kubectl: 'kubectl set resources cronjob/price-import -c import --requests=memory=384Mi -n shop' }),
  finding({ workload: 'cart-snapshots', workloadKind: 'Job', podCount: 1, container: 'dump', current: '1.00 GiB', suggested: '512 MiB' }),
];

const applied = (from: string, to: string, over: Partial<Applied> = {}): Applied => ({
  changes: [{ field: 'request', from, to }],
  restart: 'rolling',
  pods: 3,
  managedBy: '',
  managerName: '',
  pin: { uid: 'u', value: '4' },
  applied: false,
  limits: { broken: [], unread: '' },
  ...over,
});
/** The namespace's LimitRange refuses the pods of the smaller value. */
const UNDER_MINIMUM: Applied['limits'] = { broken: [{ limitRange: 'team-bounds', container: 'import', says: 'minimum memory usage per Container is 512Mi, but request is 384Mi' }], unread: '' };
const applyAt = (kind: string, name: string, step: '/preview' | '?confirm=confirm'): string => `${base('kubeadjust')}workload/${kind}/shop/${name}/resources${step}`;

const KUBEADJUST_APPLY_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  ...KUBEADJUST_ANSWERS,
  [`${base('kubeadjust')}?ns=shop`]: {
    ...ADJUST_NAMESPACE,
    groups: ADJUST_NAMESPACE.groups.map((g) => ({ ...g, rows: ADJUST_APPLY_ROWS.filter((row) => row.kind === g.kind) })),
    commands: ADJUST_APPLY_ROWS.map((row) => row.kubectl).filter((command) => command !== ''),
  },
  [applyAt('deployments', 'checkout-api', '/preview')]: applied('2.00 GiB', '768 MiB'),
  [applyAt('deployments', 'checkout-api', '?confirm=confirm')]: applied('2.00 GiB', '768 MiB', { applied: true }),
  [applyAt('deployments', 'storefront', '/preview')]: applied('1.00 cores', '300m', { managedBy: 'Argo CD application', managerName: 'storefront' }),
  // Sent, and a proxy answered in the route's place.
  [applyAt('deployments', 'storefront', '?confirm=confirm')]: new ExtraProblem(504, {}),
  [applyAt('statefulsets', 'search-indexer', '/preview')]: new ExtraProblem(422, {
    code: 'apply_refused',
    message: 'the cluster refused the change: statefulsets.apps "search-indexer" is forbidden: maximum cpu usage per Container is 500m, but request is 600m',
  }),
  [applyAt('deployments', 'image-resize', '/preview')]: applied('800m', '250m', { pods: 2, limits: { broken: [], unread: 'you may not list limitranges in shop' } }),
  [applyAt('deployments', 'image-resize', '?confirm=confirm')]: new ExtraProblem(409, { code: 'apply_changed', message: 'The workload changed in the meantime.' }),
  [applyAt('cronjobs', 'price-import', '/preview')]: applied('1.00 GiB', '384 MiB', { restart: 'next-run', pods: 0, limits: UNDER_MINIMUM }),
  [applyAt('cronjobs', 'price-import', '?confirm=confirm')]: applied('1.00 GiB', '384 MiB', { restart: 'next-run', pods: 0, limits: UNDER_MINIMUM, applied: true }),
};

/** The same, where one is already in place and one is a ReplicaSet its Deployment runs. */
const KUBEADJUST_UNMADE_ANSWERS: Readonly<Record<string, ExtraAnswer>> = (() => {
  const rows = ADJUST_APPLY_ROWS.map((row) => (row.workload === 'image-resize' ? { ...row, workload: 'image-resize-7d9f6c', workloadKind: 'ReplicaSet', kubectl: row.kubectl.replace('deployment/image-resize', 'replicaset/image-resize-7d9f6c') } : row));
  return {
    ...KUBEADJUST_APPLY_ANSWERS,
    [`${base('kubeadjust')}?ns=shop`]: { ...ADJUST_NAMESPACE, groups: ADJUST_NAMESPACE.groups.map((g) => ({ ...g, rows: rows.filter((row) => row.kind === g.kind) })), commands: rows.map((row) => row.kubectl).filter((command) => command !== '') },
    [applyAt('deployments', 'storefront', '/preview')]: new ExtraProblem(409, { code: 'apply_no_change', message: 'Nothing to change' }),
    [applyAt('replicasets', 'image-resize-7d9f6c', '/preview')]: new ExtraProblem(422, { code: 'apply_unmade', message: 'Deployment image-resize runs this ReplicaSet: change that one instead' }),
  };
})();

/* -------------------------------------------------------------------------- */
/* Redis viewer - the inventory                                                */
/* -------------------------------------------------------------------------- */

interface Probe {
  engine: string;
  version: string;
  mode: string;
  keys: number;
  memory: string;
  role?: 'primary' | 'replica';
}

/** One Service, with its probe's answer beside it. */
const REDIS_DOORS: { namespace: string; service: string; port: number; probe: Probe }[] = [
  { namespace: 'shop', service: 'cart-redis-master', port: 6379, probe: { engine: 'Redis', version: '7.4.1', mode: 'standalone', keys: 18_342, memory: '42.7 MiB', role: 'primary' } },
  { namespace: 'shop', service: 'cart-redis-replicas', port: 6379, probe: { engine: 'Redis', version: '7.4.1', mode: 'standalone', keys: 18_342, memory: '41.9 MiB', role: 'replica' } },
  { namespace: 'shop', service: 'sessions', port: 6379, probe: { engine: 'Valkey', version: '8.0.1', mode: 'standalone', keys: 5_120, memory: '12.3 MiB' } },
  { namespace: 'payments', service: 'rate-limiter', port: 6379, probe: { engine: 'Redis', version: '7.2.6', mode: 'standalone', keys: 911, memory: '3.1 MiB' } },
  { namespace: 'data', service: 'queue-redis', port: 6379, probe: { engine: 'Redis', version: '7.4.1', mode: 'standalone', keys: 264, memory: '8.6 MiB' } },
  { namespace: 'data', service: 'feature-flags', port: 6379, probe: { engine: 'Valkey', version: '8.0.1', mode: 'standalone', keys: 87, memory: '1.2 MiB' } },
  { namespace: 'shop', service: 'product-cache', port: 6379, probe: { engine: 'Redis', version: '7.4.1', mode: 'standalone', keys: 41_906, memory: '118.4 MiB' } },
  { namespace: 'payments', service: 'idempotency-keys', port: 6379, probe: { engine: 'Redis', version: '7.2.6', mode: 'standalone', keys: 2_731, memory: '6.8 MiB' } },
  { namespace: 'search', service: 'query-cache', port: 6379, probe: { engine: 'Valkey', version: '8.0.1', mode: 'standalone', keys: 12_480, memory: '64.0 MiB' } },
  { namespace: 'notifications', service: 'pubsub', port: 6379, probe: { engine: 'Redis', version: '7.4.1', mode: 'standalone', keys: 12, memory: '1.0 MiB' } },
];

function door(namespace: string, service: string, role?: 'primary' | 'replica' | 'headless') {
  return {
    namespace,
    service,
    port: 6379,
    portName: 'tcp-redis',
    why: 'the port is named tcp-redis',
    ...(role === undefined ? {} : { role, roleFrom: 'labels' as const }),
  };
}

function member(key: string, pods: string[], doors: ReturnType<typeof door>[], workloads: string[] = []) {
  return {
    key,
    pods,
    behind: pods.length === 1 ? (pods[0] ?? '') : `${String(pods.length)} pods: ${pods.join(', ')}`,
    ready: pods.length,
    reachable: true,
    endpointless: false,
    doors,
    workloads,
  };
}

function single(namespace: string, name: string, workload: string, engine = 'Redis', version = '7.4', ready = true): RedisDeployment {
  const image = engine === 'Valkey' ? `docker.io/valkey/valkey:${version}.1-alpine` : `docker.io/library/redis:${version}.1-alpine`;
  return {
    key: `d:${namespace}/${name}`,
    name,
    evidence: ['workload', 'pods'],
    workloads: [workload],
    members: [member(`${namespace}/${name}`, [`${name}-0`], [door(namespace, name)], [workload])],
    health: ready ? 'healthy' : 'down',
    ready: ready ? 1 : 0,
    total: 1,
    engine,
    engineFrom: 'image',
    version,
    image,
    nodes: [{ name: `${name}-0`, state: ready ? 'ready' : 'notready' }],
  };
}

const CART: RedisDeployment = {
  key: 'd:shop/cart-redis',
  name: 'cart-redis',
  evidence: ['workload', 'pods', 'release'],
  release: 'cart',
  chart: 'redis-20.2.1',
  workloads: ['StatefulSet/cart-redis-master', 'StatefulSet/cart-redis-replicas'],
  members: [
    { ...member('shop/cart-redis-master', ['cart-redis-master-0'], [door('shop', 'cart-redis-master', 'primary')], ['StatefulSet/cart-redis-master']), role: 'primary', roleFrom: 'labels' },
    {
      ...member('shop/cart-redis-replicas', ['cart-redis-replicas-0', 'cart-redis-replicas-1'], [door('shop', 'cart-redis-replicas', 'replica')], ['StatefulSet/cart-redis-replicas']),
      role: 'replica',
      roleFrom: 'labels',
    },
  ],
  health: 'degraded',
  ready: 2,
  total: 3,
  engine: 'Redis',
  engineFrom: 'image',
  version: '7.4',
  image: 'docker.io/bitnami/redis:7.4.1-debian-12-r2',
  primary: 'cart-redis-master-0',
  nodes: [
    { name: 'cart-redis-master-0', role: 'primary', state: 'ready' },
    { name: 'cart-redis-replicas-0', role: 'replica', state: 'ready' },
    { name: 'cart-redis-replicas-1', role: 'replica', state: 'notready' },
  ],
};

const REDIS_INVENTORY: Inventory = {
  scope: '',
  complete: true,
  services: 10,
  members: 10,
  redises: 9,
  namespaces: [
    { name: 'data', deployments: [single('data', 'feature-flags', 'Deployment/feature-flags', 'Valkey', '8.0'), single('data', 'queue-redis', 'StatefulSet/queue-redis')] },
    { name: 'notifications', deployments: [single('notifications', 'pubsub', 'Deployment/pubsub', 'Redis', '7.4', false)] },
    {
      name: 'payments',
      deployments: [single('payments', 'idempotency-keys', 'StatefulSet/idempotency-keys', 'Redis', '7.2'), single('payments', 'rate-limiter', 'StatefulSet/rate-limiter', 'Redis', '7.2')],
    },
    { name: 'search', deployments: [single('search', 'query-cache', 'StatefulSet/query-cache', 'Valkey', '8.0')] },
    {
      name: 'shop',
      deployments: [CART, single('shop', 'product-cache', 'StatefulSet/product-cache'), single('shop', 'sessions', 'StatefulSet/sessions', 'Valkey', '8.0')],
    },
  ],
};

function probeAnswer(d: (typeof REDIS_DOORS)[number]): InstanceAnswer {
  return {
    instance: door(d.namespace, d.service),
    pod: `${d.service}-0`,
    db: 0,
    server: {
      engine: d.probe.engine,
      version: d.probe.version,
      mode: d.probe.mode,
      databases: 16,
      ...(d.probe.role === undefined ? {} : { role: d.probe.role, ...(d.probe.role === 'primary' ? { replicas: 2 } : {}) }),
    },
    overview: { keys: d.probe.keys, usedMemory: d.probe.memory, keyspace: [{ index: 0, keys: d.probe.keys, expires: Math.round(d.probe.keys / 3) }] },
  };
}

/** cart-redis's primary, opened: what the server says, then one scan round. */
const CART_PRIMARY: InstanceAnswer = {
  ...probeAnswer(REDIS_DOORS[0]!),
  overview: { keys: 18_342, usedMemory: '42.7 MiB', clients: 37, keyspace: [{ index: 0, keys: 18_342, expires: 6_114 }] },
  scan: {
    match: '',
    cursor: '0',
    done: true,
    keys: [
      { name: 'cart:1042', type: 'hash', ttl: '6d 23h', memory: 412 },
      { name: 'cart:1043', type: 'hash', ttl: '6d 22h', memory: 388 },
      { name: 'cart:index', type: 'zset', ttl: 'no expiry', memory: 18_204 },
      { name: 'session:ab12', type: 'string', ttl: '29m', memory: 96 },
    ],
  },
};

export const REDIS_INSTANCE_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  [`${base('redis')}instances/shop/cart-redis-master/6379`]: CART_PRIMARY,
  // A string a program wrote: shown decoded, or as stored.
  [`${base('redis')}instances/shop/cart-redis-master/6379/key?key=session%3Aab12`]: {
    ...probeAnswer(REDIS_DOORS[0]!),
    key: { name: 'session:ab12', type: 'string', ttl: '29m', length: 52, entries: [{ value: '{"user":"ada","cart":"cart:1042","items":3,"eur":true}' }] },
  } satisfies InstanceAnswer,
  [`${base('redis')}services/shop/cart-redis-master`]: { namespace: 'shop', service: 'cart-redis-master', deployments: [CART] } satisfies ServiceAnswer,
};

/** The same, a thousand keys of a scan that is not finished: `partial` beside the `⋯`. */
export const REDIS_THOUSAND_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  ...REDIS_INSTANCE_ANSWERS,
  [`${base('redis')}instances/shop/cart-redis-master/6379`]: {
    ...CART_PRIMARY,
    scan: {
      match: '',
      cursor: '0',
      next: '4096',
      done: false,
      keys: Array.from({ length: 1000 }, (_, i) => ({ name: `cart:${String(1000 + i)}`, type: 'hash', ttl: '6d 23h', memory: 412 })),
    },
  },
};

/** One namespace, cut short: pods not read, nothing behind a Service, a Cluster of six, a name as long as they come, and one outside. */
const REDIS_ODD: Inventory = {
  scope: 'shop',
  complete: false,
  note: 'the Services in payments could not be listed (forbidden)',
  podsNotes: ['pods in shop not read: forbidden'],
  services: 6,
  members: 6,
  redises: 5,
  namespaces: [
    {
      name: 'shop',
      deployments: [
        { ...CART, key: 'd:shop/unread', name: 'session-store', health: 'unknown', ready: 0, nodes: CART.nodes.map((n) => ({ ...n, name: n.name.replace('cart-redis', 'session-store'), state: 'unknown' as const })), primary: 'session-store-master-0' },
        { ...single('shop', 'legacy-cache', 'StatefulSet/legacy-cache', 'Redis', '6.2', false), total: 0, ready: 0, nodes: [], members: CART.members.slice(0, 1).map((m) => ({ ...m, pods: [], ready: 0, reachable: false, endpointless: true })) },
        { ...CART, key: 'd:shop/ring', name: 'catalog-cache', chart: 'valkey-cluster-1.0.0', engine: 'Valkey', version: '8.0', health: 'down', ready: 0, total: 6, nodes: Array.from({ length: 6 }, (_, i) => ({ name: `catalog-cache-${String(i)}`, state: 'notready' as const })), primary: '' },
        CART,
        single('shop', 'recommendations-personalization-feature-store-cache-europe-west', 'StatefulSet/x'),
      ],
    },
  ],
  external: [{ namespace: 'shop', service: 'sessions-managed', host: 'demo.abc123.cache.example.com', port: 6379, why: 'it is on 6379' }],
};

export const REDIS_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  [base('redis')]: REDIS_INVENTORY,
  ...Object.fromEntries(
    REDIS_DOORS.map((d) => [`${base('redis')}instances/${d.namespace}/${d.service}/${String(d.port)}/probe`, probeAnswer(d)]),
  ),
};

/* -------------------------------------------------------------------------- */
/* Postgres (CNPG)                                                             */
/* -------------------------------------------------------------------------- */

type PgState = 'healthy' | 'replicating' | 'failed' | 'unknown';

interface PgShape {
  states?: PgState[];
  backupAgo?: number | null;
  certDays?: number;
}

function pgSummary(namespace: string, name: string, over: Partial<CnpgSummary> = {}, shape: PgShape = {}): CnpgSummary {
  const states = shape.states ?? ['healthy', 'healthy', 'healthy'];
  const instances = states.map((state, i) => ({
    name: `${name}-${String(i + 1)}`,
    role: i === 0 ? ('primary' as const) : ('replica' as const),
    state,
    timeline: over.timeline ?? 2,
  }));
  const backupAgo = shape.backupAgo === undefined ? 3 * HOUR : shape.backupAgo;
  const lastSuccess = backupAgo === null ? undefined : at(backupAgo);
  const late = backupAgo === null || backupAgo > DAY;
  const certDays = shape.certDays ?? 71;
  const cert = ahead(certDays * DAY);
  return {
    namespace,
    name,
    phase: 'Cluster in healthy state',
    health: 'healthy',
    expected: states.length,
    ready: states.filter((s) => s === 'healthy').length,
    primary: `${name}-1`,
    target: `${name}-1`,
    timeline: 2,
    promotedAt: at(9 * DAY),
    instances,
    archive: { state: 'ok' },
    backup: {
      state: backupAgo === null ? 'never' : late ? 'late' : 'ok',
      expected: true,
      late,
      ...(lastSuccess === undefined ? {} : { lastSuccess }),
      scheduled: 1,
      recent: [],
      total: 30,
    },
    certs: { state: certDays < 7 ? 'warn' : 'ok', earliest: cert, list: [{ secret: `${name}-server`, expiresAt: cert }] },
    image: 'ghcr.io/cloudnative-pg/postgresql:18.6-system-trixie',
    nodesUsed: 3,
    poolers: 1,
    storageBytes: 20 * 1024 ** 3,
    ...over,
  };
}

const PG_CLUSTERS: CnpgSummary[] = [
  pgSummary(
    'payments',
    'ledger',
    {
      health: 'switchover',
      phase: 'Switchover in progress',
      phaseReason: 'Switching over to ledger-2',
      target: 'ledger-2',
      instances: [
        { name: 'ledger-1', role: 'primary', state: 'healthy', timeline: 4 },
        { name: 'ledger-2', role: 'replica', state: 'healthy', timeline: 4, target: true },
        { name: 'ledger-3', role: 'replica', state: 'healthy', timeline: 4 },
      ],
      timeline: 4,
    },
  ),
  pgSummary(
    'shop',
    'carts',
    { health: 'degraded', archive: { state: 'failing', message: 'unexpected failure invoking barman-cloud-wal-archive: exit status 2' } },
    { states: ['healthy', 'healthy', 'failed'], backupAgo: 31 * HOUR },
  ),
  pgSummary('analytics', 'events', { health: 'progressing', phase: 'Creating a new replica' }, { states: ['healthy', 'healthy', 'replicating'], certDays: 5 }),
  pgSummary('shop', 'orders'),
  pgSummary('shop', 'catalog', {}, { states: ['healthy', 'healthy'] }),
  pgSummary('payments', 'invoices'),
  pgSummary('data', 'warehouse', {}, { states: ['healthy', 'healthy'], backupAgo: 9 * HOUR }),
  pgSummary('identity', 'users'),
  pgSummary(
    'data',
    'reports',
    { archive: { state: 'none' }, backup: { state: 'none', expected: false, late: false, scheduled: 0, recent: [], total: 0 } },
    { states: ['healthy'] },
  ),
];

const CNPG_OVERVIEW: CnpgOverview = {
  now: new Date(NOW).toISOString(),
  complete: true,
  counts: { clusters: 9, healthy: 5, degraded: 1, switchover: 1, archiveFailing: 1, backupLate: 1, notBackedUp: 1, certsSoon: 1 },
  clusters: PG_CLUSTERS,
  sources: [
    { kind: 'backups.postgresql.cnpg.io', state: 'read', complete: true },
    { kind: 'scheduledbackups.postgresql.cnpg.io', state: 'read', complete: true },
    { kind: 'poolers.postgresql.cnpg.io', state: 'read', complete: true },
  ],
  staleAfterHours: 24,
  certWarnDays: 7,
};

const ORDERS = PG_CLUSTERS.find((c) => c.name === 'orders') ?? pgSummary('shop', 'orders');

const ORDERS_BACKUPS = Array.from({ length: 30 }, (_, i) => {
  const stopped = NOW - i * DAY - 3 * HOUR;
  const failed = i === 6 || i === 13;
  return {
    name: `orders-${String(20_260_000 + 30 - i)}`,
    phase: failed ? 'failed' : 'completed',
    method: 'plugin',
    createdAt: new Date(stopped - 20 * MINUTE).toISOString(),
    startedAt: new Date(stopped - 18 * MINUTE).toISOString(),
    stoppedAt: new Date(stopped).toISOString(),
    ...(failed ? { error: 'upload of the base backup failed: connection reset by peer' } : {}),
  };
});

const CNPG_ORDERS: CnpgDetail = {
  now: new Date(NOW).toISOString(),
  summary: {
    ...ORDERS,
    certs: {
      state: 'ok',
      earliest: ahead(71 * DAY),
      list: [
        { secret: 'orders-server', expiresAt: ahead(71 * DAY) },
        { secret: 'orders-replication', expiresAt: ahead(71 * DAY) },
        { secret: 'orders-ca', expiresAt: ahead(84 * DAY) },
      ],
    },
    backup: { ...ORDERS.backup, recent: ORDERS_BACKUPS.slice(0, 10) },
  },
  members: ORDERS.instances.map((i, n) => ({
    ...i,
    pod: { phase: 'Running', ready: true, restarts: n === 2 ? 1 : 0, node: `worker-${String(n + 1)}`, startedAt: at(9 * DAY), roleLabel: i.role },
    data: { claim: i.name, usedBytes: Math.round(([11.2, 10.9, 11.0][n] ?? 11) * 1024 ** 3), capacityBytes: 20 * 1024 ** 3, declaredBytes: 20 * 1024 ** 3, trustworthy: true },
  })),
  conditions: [
    { type: 'Ready', status: 'True', reason: 'ClusterIsReady', message: 'Cluster is Ready' },
    { type: 'ContinuousArchiving', status: 'True', reason: 'ContinuousArchivingSuccess', message: 'Continuous archiving is working' },
    { type: 'LastBackupSucceeded', status: 'True', reason: 'LastBackupSucceeded', message: 'Backup was successful' },
  ],
  events: [
    { type: 'Normal', reason: 'FailoverTarget', message: 'Failing over from orders-2 to orders-1', count: 1, at: at(40 * MINUTE) },
    { type: 'Normal', reason: 'FailingOver', message: "Current primary isn't healthy, initiating a failover from orders-2", count: 1, at: at(41 * MINUTE) },
  ],
  backups: ORDERS_BACKUPS,
  scheduled: [{ name: 'orders-nightly', schedule: '0 0 2 * * *', suspended: false, method: 'plugin', last: at(8 * HOUR) }],
  poolers: [{ name: 'orders-rw', type: 'rw', instances: 2, phase: 'active' }],
  declared: [
    { kind: 'Database', name: 'orders-app', pgName: 'app', applied: true },
    { kind: 'Publication', name: 'orders-pub', pgName: 'orders_pub', applied: true },
  ],
  writeService: 'orders-rw',
  readService: 'orders-r',
  sources: [],
  commands: [
    { act: 'backup', line: 'kubectl cnpg backup orders -n shop' },
    { act: 'restart', line: 'kubectl cnpg restart orders -n shop' },
    { act: 'reload', line: 'kubectl cnpg reload orders -n shop' },
    ...ORDERS.instances.filter((i) => i.role !== 'primary').map((i) => ({ act: 'promote' as const, instance: i.name, line: `kubectl cnpg promote orders ${i.name} -n shop` })),
  ],
};

const CNPG_POD: CnpgPod = { pod: 'orders-2', role: 'replica', of: ORDERS };

/** Five of one instance, none backed up nor archived, of several versions, one of them not said. */
const PG_FIVE = ([['atlas', 'atlas', 57, '18.1'], ['forum', 'community', 25, '17.6'], ['ledger', 'billing', 57, undefined], ['notes', 'notes', 25, '16.10'], ['wiki', 'docs', 57, '18.1']] as const).map(([name, ns, certDays, version]): CnpgSummary => {
  const one = pgSummary(ns, name, { archive: { state: 'none' }, backup: { state: 'none', expected: false, late: false, scheduled: 0, recent: [], total: 0 } }, { states: ['healthy'], certDays });
  if (version === undefined) delete one.image;
  else one.image = `ghcr.io/cloudnative-pg/postgresql:${version}`;
  return one;
});

export const CNPG_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  [base('cnpg')]: CNPG_OVERVIEW,
  [`${base('cnpg')}clusters/shop/orders`]: CNPG_ORDERS,
  [`${base('cnpg')}pods/shop/orders-2`]: CNPG_POD,
  // The lag button's one query, once pressed.
  [`${base('cnpg')}clusters/shop/orders/lag`]: {
    primary: 'orders-1',
    replicas: [
      { name: 'orders-2', state: 'streaming', sync: 'async', write: 0.0012, flush: 0.0067, replay: 0.0124 },
      { name: 'orders-3', state: 'streaming', sync: 'async', write: 0.4, flush: 1.9, replay: 12.6 },
    ],
  } satisfies Lag,
  // The SQL door, once Connect is pressed.
  [`${base('cnpg')}clusters/shop/orders/stats`]: {
    database: 'app', verified: true, version: '18.1', startedAt: '2026-11-02 06:12:40+00', connections: 37, maxConnections: 100, cacheHit: 0.9874,
    commits: 18_204_551, rollbacks: 1_203, deadlocks: 0,
    databases: [{ name: 'app', bytes: 12_884_901_888 }, { name: 'postgres', bytes: 7_861_740 }],
    replicas: [{ name: 'orders-2', state: 'streaming' }, { name: 'orders-3', state: 'streaming' }],
  } satisfies Stats,
  [`${base('cnpg')}clusters/shop/orders/tables`]: {
    database: 'app', databases: ['app', 'reporting'], verified: true, schemas: ['billing', 'public'], complete: true,
    tables: [
      { schema: 'billing', name: 'invoices', kind: 'table', rows: 1_840_220, bytes: 1_073_741_824 },
      { schema: 'billing', name: 'monthly_totals', kind: 'materialized', rows: 36, bytes: 16_384 },
      { schema: 'public', name: 'customers', kind: 'table', rows: 48_310, bytes: 22_020_096 },
      { schema: 'public', name: 'order_lines', kind: 'partitioned', rows: 9_120_400, bytes: 4_294_967_296 },
      { schema: 'public', name: 'orders', kind: 'table', rows: 2_402_118, bytes: 3_221_225_472 },
      { schema: 'public', name: 'v_open_orders', kind: 'view', rows: -1, bytes: 0 },
    ],
  } satisfies Tables,
  [`${base('cnpg')}clusters/shop/orders/tables/public/orders`]: {
    schema: 'public', table: 'orders', verified: true, columnsTotal: 8, more: true, key: 'primary', next: 'opaque-cursor-1', start: 0,
    columns: [
      { name: 'id', type: 'bigint', primary: true }, { name: 'customer_id', type: 'bigint' }, { name: 'status', type: 'text' },
      { name: 'paid', type: 'boolean' }, { name: 'total', type: 'numeric(12,2)' }, { name: 'placed_at', type: 'timestamp with time zone' },
      { name: 'details', type: 'jsonb' }, { name: 'receipt', type: 'bytea' },
    ],
    rows: Array.from({ length: 14 }, (_, i) => [
      { text: String(2_402_118 - i) }, { text: String(48_000 + ((i * 37) % 310)) }, { text: ['paid', 'shipped', 'pending', 'paid', 'refunded'][i % 5] ?? 'paid' },
      { text: i % 5 === 2 ? 'f' : 't' }, { text: (19.9 + i * 13.37).toFixed(2) },
      { text: `2026-11-11 ${String(9 + (i % 10)).padStart(2, '0')}:${String((i * 7) % 60).padStart(2, '0')}:00+00` },
      i % 3 === 0
        ? { null: true }
        : { text: `{"gift": ${String(i % 2 === 0)}, "channel": "web", "lines": [{"sku": "SKU-${String(1000 + i)}", "qty": ${String(1 + (i % 3))}}]}` },
      i % 4 === 1 ? { null: true } : { bytes: 18_432 + i * 211, hex: '255044462d312e370a25e2e3cfd30a31' },
    ]),
  } satisfies Rows,
};

/** Three hundred clusters: mostly calm, a few of each trouble. */
const CNPG_MANY: CnpgOverview = (() => {
  const [moving, broken, growing] = PG_CLUSTERS;
  const calm = PG_CLUSTERS.filter((c) => c.health === 'healthy' && c.backup.state === 'ok');
  const things = ['orders', 'catalog', 'invoices', 'users', 'stock', 'reviews', 'sessions', 'tickets', 'prices', 'archive'];
  const teams = ['shop', 'payments', 'data', 'identity', 'search', 'support', 'mobile', 'partners', 'reports', 'media'];
  const clusters = Array.from({ length: 300 }, (_, i): CnpgSummary => {
    const from = (i % 97 === 5 ? broken : i % 89 === 7 ? moving : i % 83 === 9 ? growing : calm[i % calm.length]) ?? pgSummary('shop', 'orders');
    const name = `${things[i % 10] ?? 'db'}-${String(Math.floor(i / 10) + 1).padStart(2, '0')}`;
    const own = (each: string | undefined) => each?.replace(from.name, name);
    return {
      ...from,
      namespace: teams[Math.floor(i / 7) % 10] ?? 'shop',
      name,
      primary: own(from.primary) ?? `${name}-1`,
      target: own(from.target) ?? `${name}-1`,
      ...(from.phaseReason === undefined ? {} : { phaseReason: own(from.phaseReason) ?? '' }),
      instances: from.instances.map((each) => ({ ...each, name: own(each.name) ?? each.name })),
    };
  });
  return { ...CNPG_OVERVIEW, clusters };
})();

/** Twenty clusters with three things wrong each, and two of eleven instances: one in trouble, one calm. */
const CNPG_WRONG: CnpgOverview = {
  ...CNPG_OVERVIEW,
  clusters: [
    ...Array.from({ length: 20 }, (_, i) => pgSummary('reports', `orders-${String(i + 1).padStart(2, '0')}`, { archive: { state: 'failing', message: 'exit status 2' } }, { backupAgo: 31 * HOUR, certDays: 5 })),
    pgSummary('shop', 'a-large', { health: 'degraded', phase: 'Waiting for the instances to become active' }, { states: [...Array.from({ length: 10 }, () => 'healthy' as const), 'failed'] }),
    pgSummary('shop', 'z-large', {}, { states: Array.from({ length: 11 }, () => 'healthy' as const) }),
  ],
};

/** The list cut short, the backups refused, and one cluster nobody reported on. */
const CNPG_PARTIAL: CnpgOverview = {
  ...CNPG_OVERVIEW,
  complete: false,
  note: 'Clusters were read in 3 of 5 namespaces.',
  clusters: PG_CLUSTERS.slice(1, 5).map((c, i) => (i === 3 ? { ...c, instances: c.instances.map((each) => ({ ...each, state: 'unknown' as const })), archive: { state: 'pending' as const } } : c)).map((c, i) => {
    // What the server says of a plugin's backups, and of none configured, where it may not list them.
    const found = { scheduled: c.backup.scheduled, recent: [], total: 0 };
    return i === 0 ? c : { ...c, backup: i === 1 ? { ...found, state: 'none' as const, expected: false, late: false } : { ...found, state: 'never' as const, expected: true, late: true } };
  }),
  sources: [{ kind: 'backups.postgresql.cnpg.io', state: 'refused', complete: false, note: 'You may not list Backups.' }],
};

/** A cluster in trouble: a failed replica, one left on another timeline, disks filling, and long names. */
const CNPG_SICK: CnpgDetail = (() => {
  const name = 'customer-notifications-preferences';
  const s = pgSummary('customer-communications-platform', name, {
    health: 'degraded',
    phase: 'Waiting for the instances to become active',
    ready: 2,
    archive: { state: 'failing', message: 'unexpected failure invoking barman-cloud-wal-archive: exit status 2' },
    nodesUsed: 1,
  }, { states: ['healthy', 'failed', 'replicating', 'healthy'], backupAgo: 31 * HOUR, certDays: 5 });
  const instances = s.instances.map((each, n) => (n === 3 ? { ...each, timeline: 1 } : each));
  const disk = (claim: string, used: number, size: number) => ({ claim, usedBytes: used * 1024 ** 3, capacityBytes: size * 1024 ** 3, trustworthy: true });
  return {
    ...CNPG_ORDERS,
    summary: { ...s, instances },
    members: instances.map((each, n) => ({
      ...each,
      ...(n === 1 ? {} : { pod: { phase: 'Running', ready: true, restarts: n === 2 ? 4 : 0, node: 'worker-pool-general-purpose-7c9d', roleLabel: each.role } }),
      ...(n === 1 ? {} : { data: disk(each.name, [18.6, 0, 16.8, 9.4][n] ?? 9, 20), wal: disk(`${each.name}-wal`, [9.3, 0, 2.1, 1.8][n] ?? 1, 10) }),
    })),
    backups: ORDERS_BACKUPS.filter((_, i) => i > 0).flatMap((b, i) => (i % 5 === 1 ? [b, { ...b, name: `${b.name}-b` }] : i === 8 ? [] : [b])),
    conditions: [{ type: 'Ready', status: 'False', reason: 'ClusterIsNotReady', message: 'Cluster is not ready' }],
  };
})();

/** One statement's answer. */
const SQL_ANSWER = {
  database: 'app',
  role: 'app',
  verified: true,
  command: 'SELECT 5',
  more: false,
  columns: [
    { name: 'status', type: 'text' },
    { name: 'orders', type: 'bigint' },
    { name: 'revenue', type: 'numeric' },
    { name: 'last_order', type: 'timestamp with time zone' },
  ],
  rows: [
    ['paid', '18204', '1824710.55', '2026-11-11 18:52:00+00'],
    ['shipped', '9431', '1011204.10', '2026-11-11 18:47:00+00'],
    ['pending', '1207', '96330.80', '2026-11-11 18:55:00+00'],
    ['refunded', '388', '30114.25', '2026-11-10 21:03:00+00'],
    ['cancelled', '142', null, '2026-11-09 08:12:00+00'],
  ].map((r) => r.map((v) => (v === null ? { null: true } : { text: v }))),
} satisfies StatementAnswer;

/* -------------------------------------------------------------------------- */
/* The Runtime Inspector                                                       */
/* -------------------------------------------------------------------------- */

const MIB = 1024 * 1024;

function jvmContainer(
  name: string,
  image: string,
  reasons: string[],
  limitMiB: number | null,
  heapMiB: number | null,
  from: NonNullable<JvmContainer['heap']>['from'],
  source: string,
  usedMiB: number | null = null,
): JvmContainer {
  const limit = limitMiB === null ? null : { bytes: limitMiB * MIB, text: limitMiB % 1024 === 0 ? `${String(limitMiB / 1024)}Gi` : `${String(limitMiB)}Mi` };
  const percent = limitMiB === null || heapMiB === null ? null : Math.round((heapMiB / limitMiB) * 100);
  const level = limitMiB === null ? 'nolimit' : from === 'explicit' && heapMiB !== null && heapMiB >= limitMiB ? 'error' : (percent ?? 0) > 75 ? 'warning' : 'ok';
  const mib = (n: number) => (n >= 1024 ? `${(n / 1024).toFixed(1)} GiB` : `${n.toFixed(1)} MiB`);
  return {
    name,
    image,
    java: true,
    hints: reasons.map((reason) => ({ source: reason.startsWith('the image') ? 'image' : reason.includes('command') ? 'command' : 'env', reason })),
    request: limit === null ? null : { bytes: (limit.bytes / 2), text: `${String(limitMiB === null ? 0 : limitMiB / 2)}Mi` },
    limit,
    heap: { bytes: heapMiB === null ? null : heapMiB * MIB, text: heapMiB === null ? '' : mib(heapMiB), from, source },
    risk: {
      level,
      percent,
      sentence:
        level === 'nolimit'
          ? 'No memory limit: the heap grows with what the node has.'
          : `The heap may grow to ${String(percent)} % of the memory limit. The 75 % line is a heuristic of this page, not a JDK rule.`,
    },
    notes: [],
    workingSet: usedMiB === null ? null : { bytes: usedMiB * MIB, text: mib(usedMiB) },
  };
}

const TEMURIN = 'the image “eclipse-temurin:21-jre” is a Java runtime image (eclipse-temurin)';
const JAR = 'the command line runs a jar (-jar)';

const JVM_INVENTORY: JvmInventory = {
  cluster: EXTRA_CLUSTER,
  namespace: '',
  complete: true,
  read: 42,
  usage: { state: 'read', complete: true },
  pods: [
    {
      namespace: 'data',
      name: 'kafka-0',
      phase: 'Running',
      java: true,
      owner: { kind: 'StatefulSet', name: 'kafka' },
      containers: [
        jvmContainer('kafka', 'bitnami/kafka:3.7', ['the image “bitnami/kafka:3.7” is kafka, which runs on a JVM'], 4096, 1024, 'default',
          'The JVM’s default, 25 % of the memory limit', 1890),
      ],
    },
    {
      namespace: 'data',
      name: 'elasticsearch-0',
      phase: 'Running',
      java: true,
      owner: { kind: 'StatefulSet', name: 'elasticsearch' },
      containers: [
        jvmContainer('elasticsearch', 'elasticsearch:8.14.1', ['the image “elasticsearch:8.14.1” is elasticsearch, which runs on a JVM',
          'ES_JAVA_OPTS is set: the elasticsearch launcher passes it to the JVM'], 4096, 4096, 'explicit', '“-Xmx4g” in ES_JAVA_OPTS', 3950),
      ],
    },
    {
      namespace: 'identity',
      name: 'keycloak-0',
      phase: 'Running',
      java: true,
      owner: { kind: 'StatefulSet', name: 'keycloak' },
      containers: [
        jvmContainer('keycloak', 'quay.io/keycloak/keycloak:24.0', ['the image “quay.io/keycloak/keycloak:24.0” is keycloak, which runs on a JVM',
          'JAVA_TOOL_OPTIONS is set: every JVM reads it at start-up'], 1536, 1229, 'percentage', '“-XX:MaxRAMPercentage=80” in JAVA_TOOL_OPTIONS', 1180),
      ],
    },
    {
      namespace: 'shop',
      name: 'billing-7c9f4d-x2kq',
      phase: 'Running',
      java: true,
      owner: { kind: 'Deployment', name: 'billing', replicaSet: 'billing-7c9f4d' },
      containers: [jvmContainer('app', 'eclipse-temurin:21-jre', [TEMURIN, JAR], 2048, 2048, 'explicit', '“-Xmx2g” in the command line', 1720)],
    },
    {
      namespace: 'shop',
      name: 'catalogue-5b8d6-p4ml',
      phase: 'Running',
      java: true,
      owner: { kind: 'Deployment', name: 'catalogue', replicaSet: 'catalogue-5b8d6' },
      containers: [
        jvmContainer('api', 'registry.example.com/shop/catalogue:2.3-jdk17', ['the image “registry.example.com/shop/catalogue:2.3-jdk17” names a JDK',
          'JDK_JAVA_OPTIONS is set: the java launcher reads it at start-up'], 1024, 512, 'explicit', '“-Xmx512m” in JDK_JAVA_OPTIONS', 610),
      ],
    },
    {
      namespace: 'shop',
      name: 'catalogue-5b8d6-r7tz',
      phase: 'Running',
      java: true,
      owner: { kind: 'Deployment', name: 'catalogue', replicaSet: 'catalogue-5b8d6' },
      containers: [
        jvmContainer('api', 'registry.example.com/shop/catalogue:2.3-jdk17', ['the image “registry.example.com/shop/catalogue:2.3-jdk17” names a JDK',
          'JDK_JAVA_OPTIONS is set: the java launcher reads it at start-up'], 1024, 512, 'explicit', '“-Xmx512m” in JDK_JAVA_OPTIONS'),
      ],
    },
    {
      namespace: 'tools',
      name: 'jenkins-0',
      phase: 'Running',
      java: true,
      owner: { kind: 'StatefulSet', name: 'jenkins' },
      containers: [
        jvmContainer('jenkins', 'jenkins/jenkins:lts-jdk17', ['the image “jenkins/jenkins:lts-jdk17” names a JDK'], null, null, 'nolimit',
          'No memory limit: the JVM sizes its heap on the node’s memory.', 2310),
      ],
    },
  ],
};

/** The same pods in six namespaces, one of them under a long name. */
const MANY_JVM: JvmInventory = {
  ...JVM_INVENTORY,
  pods: ['', '-preprod-eu-west-3', '-canary', '-staging', '-loadtest-2026', '-batch'].flatMap((end) =>
    JVM_INVENTORY.pods.map((p) => ({ ...p, namespace: p.namespace + end, name: p.name.replace('billing', 'billing-reconciliation-worker') })),
  ),
};

const DIGEST = `sha256:${'3f9a1c7e5b2d8046'.repeat(4)}`;
const NOTES = ['JAVA_OPTS is set, and the JVM does not read it by itself', 'Two values of -Xmx: the last one counts', 'The command comes from a ConfigMap'];

/** Images with a digest, containers with notes, and one workload in two namespaces. */
const JVM_NOTED: JvmInventory = {
  ...JVM_INVENTORY,
  pods: [
    {
      namespace: 'shop',
      name: 'order-processing-7c9f4d-x2kq',
      phase: 'Running',
      java: true,
      owner: { kind: 'Deployment', name: 'order-processing', replicaSet: 'order-processing-7c9f4d' },
      containers: [
        jvmContainer('proxy', 'eclipse-temurin:21-jre', [TEMURIN], 1024, 256, 'default', 'The JVM’s default, 25 % of the memory limit', 190),
        { ...jvmContainer('api', `ghcr.io/acme/orders:1.2.3@${DIGEST}`, [JAR], 2048, 2048, 'explicit', '“-Xmx2g” in the command line', 1720), notes: NOTES },
        { ...jvmContainer('worker', `ghcr.io/acme/orders@${DIGEST}`, [JAR], 1536, 1229, 'percentage', '“-XX:MaxRAMPercentage=80” in JAVA_TOOL_OPTIONS', 1180), notes: NOTES.slice(0, 1) },
      ],
    },
    {
      namespace: 'staging',
      name: 'order-processing-6d8b5c-m9tr',
      phase: 'Running',
      java: true,
      owner: { kind: 'Deployment', name: 'order-processing', replicaSet: 'order-processing-6d8b5c' },
      containers: [jvmContainer('api', `registry.example.com/platform/orders:1.3.0-rc.1@${DIGEST}`, [JAR], 1024, 512, 'explicit', '“-Xmx512m” in the command line', 610)],
    },
  ],
};

/** The same containers, each in a pod of its own: the table says a pod's name on its first container alone. */
const JVM_NOTED_APART: JvmInventory = {
  ...JVM_NOTED,
  pods: JVM_NOTED.pods.flatMap((p) => p.containers.map((c) => ({ ...p, name: `${p.name}-${c.name}`, containers: [c] }))),
};

export const JVM_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  [base('runtime')]: JVM_INVENTORY,
};

/**
 * The JVM tab of one pod, after Inspect: what jcmd said, the memory bar against
 * the working set, request and limit. The figures are invented and add up: a
 * 1 GiB limit, -Xmx640m, and a working set 124 MiB above what the JVM says it
 * committed. The bar's geometry is written here as the Go route computes it,
 * in percentages of the 1 GiB track.
 */
const JVM_POD: JvmPod = {
  cluster: EXTRA_CLUSTER,
  namespace: 'shop',
  name: 'billing-7c9f4d-x2kq',
  phase: 'Running',
  java: true,
  containers: [
    jvmContainer('app', 'eclipse-temurin:21-jdk', ['the image “eclipse-temurin:21-jdk” is a Java runtime image (eclipse-temurin)'],
      1024, 640, 'explicit', '“-Xmx640m” in JAVA_TOOL_OPTIONS'),
  ],
};

const fig = (mib: number) => ({ bytes: Math.round(mib * MIB), text: `${mib.toFixed(1)} MiB` });

// Three days and four hours of a busy G1 JVM: 0.6 % of it in pauses.
const JVM_GC: GCWork = {
  collectors: [
    { name: 'G1 young collection pauses', young: true, invocations: 18402, seconds: 1520.4, share: 0.6 },
    { name: 'G1 full collection pauses', young: false, invocations: 2, seconds: 3.1, share: 0 },
    { name: 'G1 concurrent cycle pauses', young: false, invocations: 96, seconds: 9.8, share: 0 },
  ],
  policy: 'GarbageFirst',
  uptime: 273600,
  share: 0.6,
};

const JVM_INSPECTION: JvmInspection = {
  cluster: EXTRA_CLUSTER,
  namespace: 'shop',
  pod: 'billing-7c9f4d-x2kq',
  container: 'app',
  state: 'inspected',
  pid: 1,
  pidFrom: 'listed',
  sections: [
    { command: 'VM.version', state: 'ok' },
    { command: 'VM.uptime', state: 'ok' },
    { command: 'VM.flags', state: 'ok' },
    { command: 'VM.command_line', state: 'ok' },
    { command: 'VM.system_properties', state: 'ok' },
    { command: 'GC.heap_info', state: 'ok' },
    { command: 'VM.metaspace basic', state: 'ok' },
    { command: 'Compiler.codecache', state: 'ok' },
    {
      command: 'VM.native_memory summary',
      state: 'not-enabled',
      sentence:
        'Native memory tracking is not enabled in this JVM, so its memory outside the heap, metaspace and code cache is ' +
        'not broken down. It can only be turned on at start-up: -XX:NativeMemoryTracking=summary, for instance in ' +
        "JAVA_TOOL_OPTIONS, at a cost of 5 to 10 % of the JVM's performance according to Oracle.",
    },
  ],
  summary: {
    vm: 'OpenJDK 64-Bit Server VM version 21.0.13+9-LTS',
    version: 'JDK 21.0.13',
    major: 21,
    uptime: '3 d 4 h',
    gc: 'G1',
    flags: [
      { name: 'MaxHeapSize', value: String(640 * MIB), text: '640.0 MiB' },
      { name: 'InitialHeapSize', value: String(64 * MIB), text: '64.0 MiB' },
    ],
  },
  memory: {
    source: 'jvm',
    track: fig(1024),
    segments: [
      { key: 'heap', label: 'Java heap', ...fig(512), start: 0, width: 50, used: { ...fig(310), width: 30.3 } },
      { key: 'metaspace', label: 'Metaspace', ...fig(96), start: 50, width: 9.4 },
      { key: 'code', label: 'Code cache (used)', ...fig(48), start: 59.4, width: 4.7 },
      { key: 'outside', label: 'Outside the JVM or not tracked', ...fig(124), start: 64.1, width: 12.1, unattributed: true },
    ],
    markers: [
      { key: 'request', label: 'Request', ...fig(768), at: 75 },
      { key: 'limit', label: 'Limit', ...fig(1024), at: 100 },
      { key: 'workingSet', label: 'Working set', ...fig(780), at: 76.2 },
      { key: 'heapMax', label: 'Max heap', ...fig(640), at: 62.5 },
    ],
    committed: fig(656),
    workingSet: fig(780),
    heapUsed: fig(310),
    heapCommitted: fig(512),
    heapMax: fig(640),
    metaspaceUsed: fig(91),
    metaspaceCommitted: fig(96),
    codeCacheUsed: fig(48),
    codeCacheSize: fig(240),
    heapGauge: { usedPct: 48.4, committedPct: 80 },
    notes: [
      'Without native memory tracking, the JVM\'s threads, GC structures, compiler and symbols are not counted here: they are part of what is outside.',
    ],
  },
  allFlags: [
    { name: 'MaxHeapSize', value: String(640 * MIB) },
    { name: 'UseG1GC', value: 'true' },
  ],
  commandLine: {
    jvmArgs: [{ text: '-Xmx640m' }, { text: '-Dspring.datasource.password=', secret: 'spring.datasource.password' }],
    javaCommand: [{ text: 'org.example.billing.Application' }],
  },
  properties: [
    { key: 'java.version', value: '21.0.13', masked: false },
    { key: 'spring.datasource.password', value: '••••••', masked: true },
  ],
  gc: JVM_GC,
  notes: [],
};

const JVM_POD_PATH = `/x/${EXTRA_CLUSTER}/runtime/pod/shop/billing-7c9f4d-x2kq`;

export const JVM_TAB_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  [JVM_POD_PATH]: JVM_POD,
  [`${JVM_POD_PATH}/app/tools`]: { jcmd: true } satisfies Tools,
  [`${JVM_POD_PATH}/app/inspect`]: JVM_INSPECTION,
  [`${JVM_POD_PATH}/app/threads`]: jvmThreadDump(EXTRA_CLUSTER),
  [`${JVM_POD_PATH}/app/histogram`]: jvmClassHistogram(EXTRA_CLUSTER),
  [`${JVM_POD_PATH}/history`]: jvmMemoryHistory(EXTRA_CLUSTER),
};

/**
 * The same pod on a JRE image: no jcmd, so Inspect reads the JVM's
 * performance file instead. The same JVM as JVM_INSPECTION, as its counters
 * give it: no code cache, no flags, the generations apart.
 */
const JVM_PERF = {
  cluster: EXTRA_CLUSTER,
  namespace: 'shop',
  pod: 'billing-7c9f4d-x2kq',
  container: 'app',
  state: 'read',
  pid: 1,
  source: 'hsperfdata',
  policy: 'GarbageFirst',
  memory: {
    source: 'hsperfdata',
    track: fig(1024),
    segments: [
      { key: 'heap', label: 'Java heap', ...fig(512), start: 0, width: 50, used: { ...fig(310), width: 30.3 } },
      { key: 'metaspace', label: 'Metaspace', ...fig(96), start: 50, width: 9.4 },
      { key: 'outside', label: 'Outside the JVM or not tracked', ...fig(172), start: 59.4, width: 16.8, unattributed: true },
    ],
    markers: [
      { key: 'request', label: 'Request', ...fig(768), at: 75 },
      { key: 'limit', label: 'Limit', ...fig(1024), at: 100 },
      { key: 'workingSet', label: 'Working set', ...fig(780), at: 76.2 },
      { key: 'heapMax', label: 'Max heap', ...fig(640), at: 62.5 },
    ],
    committed: fig(608),
    workingSet: fig(780),
    heapUsed: fig(310),
    heapCommitted: fig(512),
    heapMax: fig(640),
    metaspaceUsed: fig(91),
    metaspaceCommitted: fig(96),
    codeCacheUsed: null,
    codeCacheSize: null,
    heapGauge: { usedPct: 48.4, committedPct: 80 },
    notes: [],
  },
  gc: JVM_GC,
  runtime: {
    threadsLive: 46,
    threadsPeak: 58,
    threadsDaemon: 31,
    classesLoaded: 21874,
    classesUnloaded: 112,
    compileSeconds: 212.4,
    safepoints: 28419,
    safepointSeconds: 1541.7,
    uptime: 273600,
    generations: [
      { name: 'young', used: fig(140), committed: fig(256), max: fig(640) },
      { name: 'old', used: fig(170), committed: fig(256), max: fig(640) },
    ],
  },
} satisfies PerfReading;

export const JVM_JRE_TAB_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  ...JVM_TAB_ANSWERS,
  [`${JVM_POD_PATH}/app/inspect`]: new ExtraProblem(422, {
    code: 'no_jcmd',
    message: 'There is no jcmd in this image: a JRE or a distroless image carries none, so the JVM cannot be asked from inside its container.',
  }),
  [`${JVM_POD_PATH}/app/perfdata`]: JVM_PERF,
};

const JVM_TOOLS_PLAN = {
  image: `ghcr.io/thonicdev/kubetower-tools@sha256:${'3f'.repeat(32)}`,
  target: 'app',
  purpose: 'jvm',
  reused: false,
  planned: true,
  user: 65532,
  group: 65532,
  capabilities: [],
  until: '2026-12-06T12:05:00Z',
  headroomMiB: 244,
  budgetMiB: 32,
  stays: true,
} satisfies ToolboxPlan;

/** A distroless JVM, with no shell: its performance file read from a tool container. */
export const JVM_DISTROLESS_TAB_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  ...JVM_JRE_TAB_ANSWERS,
  [`${JVM_POD_PATH}/app/perfdata`]: new ExtraProblem(409, {
    code: 'needs_tools',
    message: 'No sh in this container: read it from a tool container.',
  }),
  [`${JVM_POD_PATH}/app/toolbox?purpose=jvm`]: JVM_TOOLS_PLAN,
  [`${JVM_POD_PATH}/app/toolbox?purpose=jvm&confirm=confirm`]: { ...JVM_TOOLS_PLAN, planned: false, name: 'kt-tools-jvm-q7m2x' } satisfies ToolboxPlan,
  [`${JVM_POD_PATH}/app/perfdata?via=tools`]: { ...JVM_PERF, via: 'tools' } satisfies PerfReading,
};

/** The same pod as the JVM tab answered it before tool containers: no shell, nothing read. */
export const JVM_DISTROLESS_BEFORE_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  ...JVM_JRE_TAB_ANSWERS,
  [`${JVM_POD_PATH}/app/perfdata`]: new ExtraProblem(422, {
    code: 'no_process_reader',
    message: 'This container has no sh to list its JVMs with.',
  }),
};

const PY_POD_PATH = `/x/${EXTRA_CLUSTER}/runtime/pod/shop/catalog-5d8f6b-q7zt`;

/** A Python pod: gunicorn serving the application, prometheus_client on :8000. */
const PY_POD = {
  cluster: EXTRA_CLUSTER,
  namespace: 'shop',
  name: 'catalog-5d8f6b-q7zt',
  phase: 'Running',
  java: false,
  runtimes: ['python'],
  containers: [
    {
      name: 'app',
      image: 'registry.example.com/shop/catalog:2.4.1',
      runtime: 'python',
      java: false,
      hints: [{ source: 'command', reason: 'the command runs “gunicorn”, which runs a Python application' }],
      request: null,
      limit: null,
      heap: null,
      risk: null,
      notes: [],
      workingSet: null,
    },
  ],
  owner: { kind: 'Deployment', name: 'catalog' },
} satisfies RuntimePod;

const PY_PROCESSES = {
  reader: 'sh',
  others: 0,
  truncated: false,
  processes: [
    { pid: 1, ppid: 0, comm: 'gunicorn', executable: '/usr/local/bin/python3.12', version: '3.12', rss: 41 * MIB, peak: 44 * MIB,
      threads: 1, threadNames: ['gunicorn'], started: '2026-03-09T06:12:44Z' },
    { pid: 8, ppid: 1, comm: 'gunicorn', executable: '/usr/local/bin/python3.12', version: '3.12', rss: 186 * MIB, peak: 231 * MIB,
      threads: 4, threadNames: ['gunicorn', 'gunicorn', 'gunicorn', 'gunicorn'], started: '2026-03-09T06:12:45Z' },
    { pid: 9, ppid: 1, comm: 'gunicorn', executable: '/usr/local/bin/python3.12', version: '3.12', rss: 172 * MIB, peak: 219 * MIB,
      threads: 4, threadNames: ['gunicorn', 'gunicorn', 'gunicorn', 'gunicorn'], started: '2026-03-09T06:12:45Z' },
  ],
} satisfies PythonProcesses;

const PY_METRICS = {
  port: 8000,
  source: 'port',
  reachable: true,
  metrics: {
    version: '3.12.16',
    implementation: 'CPython',
    gc: [
      { generation: '0', collections: 48211, collected: 1904512, uncollectable: 0 },
      { generation: '1', collections: 4382, collected: 210448, uncollectable: 0 },
      { generation: '2', collections: 391, collected: 52019, uncollectable: 12 },
    ],
    rss: 186 * MIB,
    virtual: 612 * MIB,
    cpuSeconds: 8412.7,
    openFds: 23,
    maxFds: 1048576,
    startTime: Date.parse('2026-03-09T06:12:45Z') / 1000,
  },
} satisfies PythonMetricsState;

export const PY_TAB_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  [PY_POD_PATH]: PY_POD as never,
  [`${PY_POD_PATH}/app/python`]: PY_PROCESSES as never,
  [`${PY_POD_PATH}/app/python/metrics`]: PY_METRICS as never,
};

/** py-spy's stacks of the same pod: gunicorn's arbiter and two workers. */
const PY_STACKS = {
  processes: [
    { pid: 1, parent: 0, threads: 1 },
    { pid: 8, parent: 1, threads: 3 },
    { pid: 9, parent: 1, threads: 3 },
  ],
  threads: 7,
  more: false,
  scope: '1',
  groups: [
    {
      count: 1, active: true, ownsGil: true, threads: ['MainThread'], pids: [8],
      frames: [
        { name: 'execute', file: 'django/db/backends/utils.py', path: '/usr/local/lib/python3.12/site-packages/django/db/backends/utils.py', line: 105 },
        { name: 'execute_sql', file: 'django/db/models/sql/compiler.py', path: '/usr/local/lib/python3.12/site-packages/django/db/models/sql/compiler.py', line: 1562 },
        { name: '__iter__', file: 'django/db/models/query.py', path: '/usr/local/lib/python3.12/site-packages/django/db/models/query.py', line: 91 },
        { name: 'list_products', file: 'catalog/views.py', path: '/app/catalog/views.py', line: 48 },
        { name: '_get_response', file: 'django/core/handlers/base.py', path: '/usr/local/lib/python3.12/site-packages/django/core/handlers/base.py', line: 197 },
        { name: 'handle_request', file: 'gunicorn/workers/sync.py', path: '/usr/local/lib/python3.12/site-packages/gunicorn/workers/sync.py', line: 178 },
        { name: 'run', file: 'gunicorn/workers/sync.py', path: '/usr/local/lib/python3.12/site-packages/gunicorn/workers/sync.py', line: 125 },
      ],
    },
    {
      count: 1, active: false, ownsGil: false, threads: ['MainThread'], pids: [9],
      frames: [
        { name: 'wait', file: 'gunicorn/workers/sync.py', path: '/usr/local/lib/python3.12/site-packages/gunicorn/workers/sync.py', line: 36 },
        { name: 'run_for_one', file: 'gunicorn/workers/sync.py', path: '/usr/local/lib/python3.12/site-packages/gunicorn/workers/sync.py', line: 73 },
        { name: 'run', file: 'gunicorn/workers/sync.py', path: '/usr/local/lib/python3.12/site-packages/gunicorn/workers/sync.py', line: 125 },
      ],
    },
    {
      count: 2, active: false, ownsGil: false, threads: ['metrics-exporter'], pids: [8, 9],
      frames: [
        { name: 'serve_forever', file: 'socketserver.py', path: '/usr/local/lib/python3.12/socketserver.py', line: 235 },
        { name: 'run', file: 'threading.py', path: '/usr/local/lib/python3.12/threading.py', line: 1010 },
        { name: '_bootstrap_inner', file: 'threading.py', path: '/usr/local/lib/python3.12/threading.py', line: 1073 },
      ],
    },
    {
      count: 2, active: false, ownsGil: false, threads: ['ThreadPoolExecutor-0_0'], pids: [8, 9],
      frames: [
        { name: '_worker', file: 'concurrent/futures/thread.py', path: '/usr/local/lib/python3.12/concurrent/futures/thread.py', line: 89 },
        { name: 'run', file: 'threading.py', path: '/usr/local/lib/python3.12/threading.py', line: 1010 },
      ],
    },
    {
      count: 1, active: false, ownsGil: false, threads: ['MainThread'], pids: [1],
      frames: [
        { name: 'sleep', file: 'gunicorn/arbiter.py', path: '/usr/local/lib/python3.12/site-packages/gunicorn/arbiter.py', line: 357 },
        { name: 'run', file: 'gunicorn/arbiter.py', path: '/usr/local/lib/python3.12/site-packages/gunicorn/arbiter.py', line: 209 },
        { name: '<module>', file: 'gunicorn', path: '/usr/local/bin/gunicorn', line: 8 },
      ],
    },
  ],
} satisfies PyStacks;

interface Flame { name: string; file?: string; line?: number; total: number; self: number; children?: Flame[] }

/** A frame and its children, its total their sum plus its own samples. */
function frame(name: string, file: string, line: number, self: number, children: Flame[] = []): Flame {
  const total = self + children.reduce((n, c) => n + c.total, 0);
  return children.length === 0 ? { name, file, line, total, self } : { name, file, line, total, self, children };
}

const PY_FLAME_ROOT = (() => {
  const worker = (pid: number, scale: number) =>
    frame(`process ${String(pid)}`, 'gunicorn: worker [catalog.wsgi]', 0, 0, [
      frame('run', 'gunicorn/workers/sync.py', 125, 3, [
        frame('wait', 'gunicorn/workers/sync.py', 36, Math.round(140 * scale)),
        frame('handle_request', 'gunicorn/workers/sync.py', 178, 6, [
          frame('_get_response', 'django/core/handlers/base.py', 197, 4, [
            frame('list_products', 'catalog/views.py', 48, 22, [
              frame('__iter__', 'django/db/models/query.py', 91, 18, [
                frame('execute_sql', 'django/db/models/sql/compiler.py', 1562, 12, [
                  frame('execute', 'django/db/backends/utils.py', 105, Math.round(310 * scale)),
                  frame('fetchmany', 'psycopg/cursor.py', 860, Math.round(64 * scale)),
                ]),
                frame('from_db', 'django/db/models/base.py', 582, Math.round(88 * scale)),
              ]),
              frame('render', 'django/template/base.py', 171, 9, [
                frame('render_annotated', 'django/template/base.py', 1008, Math.round(96 * scale), [
                  frame('format_price', 'catalog/templatetags/money.py', 21, Math.round(41 * scale)),
                ]),
              ]),
            ]),
            frame('product_detail', 'catalog/views.py', 77, 7, [
              frame('get', 'django/core/cache/backends/redis.py', 191, Math.round(52 * scale)),
              frame('dumps', 'json/__init__.py', 231, Math.round(23 * scale)),
            ]),
            frame('process_request', 'django/contrib/sessions/middleware.py', 18, Math.round(17 * scale)),
          ]),
        ]),
      ]),
    ]);
  return frame('all', '', 0, 0, [
    worker(8, 1),
    worker(9, 0.8),
    frame('process 1', 'gunicorn: master [catalog.wsgi]', 0, 0, [frame('sleep', 'gunicorn/arbiter.py', 357, 48)]),
  ]);
})();

const PY_RECORD = { pid: 1, seconds: 30, rate: 50, subprocesses: true, samples: PY_FLAME_ROOT.total, errors: 0, threads: 7, root: PY_FLAME_ROOT, left: 12 } satisfies PyRecord;

const PY_TOOLS_PLAN = {
  image: `ghcr.io/thonicdev/kubetower-tools@sha256:${'3f'.repeat(32)}`,
  target: 'app',
  purpose: 'python',
  reused: false,
  planned: true,
  user: 0,
  group: 0,
  capabilities: ['SYS_PTRACE'],
  until: '2026-12-06T12:05:00Z',
  headroomMiB: 212,
  budgetMiB: 64,
  stays: true,
} satisfies ToolboxPlan;

/** The same pod, its stacks and a 30-second flame graph read by py-spy. */
export const PY_PYSPY_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  ...PY_TAB_ANSWERS,
  [`${PY_POD_PATH}/app/python/stacks`]: PY_STACKS as never,
  [`${PY_POD_PATH}/app/python/record?confirm=confirm&seconds=30`]: PY_RECORD as never,
};

/** The same pod with no tool container yet: the plan of the python one. */
export const PY_PYSPY_TOOLS_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  ...PY_TAB_ANSWERS,
  [`${PY_POD_PATH}/app/python/stacks`]: new ExtraProblem(409, { code: 'needs_tools', message: 'No tool container runs beside this container.' }),
  [`${PY_POD_PATH}/app/toolbox?purpose=python`]: PY_TOOLS_PLAN as never,
};

/** The same pod refused: a node at ptrace_scope 3, a namespace at baseline. */
export const PY_PYSPY_REFUSED_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  ...PY_TAB_ANSWERS,
  [`${PY_POD_PATH}/app/python/stacks`]: new ExtraProblem(403, { code: 'ptrace_denied', message: 'The kernel refused py-spy the process: ptrace_scope 3.' }),
  [`${PY_POD_PATH}/app/python/record?confirm=confirm&seconds=10`]: new ExtraProblem(403, {
    code: 'pod_security',
    message: "Refused by the namespace's Pod Security level: baseline.",
  }),
};

/** The same pod, its application serving no /metrics. */
export const PY_TAB_NO_METRICS_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  ...PY_TAB_ANSWERS,
  [`${PY_POD_PATH}/app/python/metrics`]: { port: 8000, source: 'default', reachable: false, detail: 'dial tcp 10.244.0.41:8000: connect: connection refused', metrics: null } satisfies PythonMetricsState as never,
};

/** The pod's tile on its Details: the spec route, and the console's menu
 *  saying the extra is on. */
export const JVM_TILE_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  [JVM_POD_PATH]: JVM_POD,
  [`/api/c/${EXTRA_CLUSTER}/nav`]: {
    state: 'ok',
    data: { groups: [{ key: 'extra', label: 'Extra', items: [{ text: 'Runtime Inspector', href: `/c/${EXTRA_CLUSTER}/x/runtime` }], deferred: false }] },
  } satisfies components['schemas']['NavEnvelope'],
};

const SECURITY_SUPPLIED = withSupply(SECURITY_OVERVIEW);
/** The rows left with Signature ✗ pressed, whose config checks are asked anew. */
const SECURITY_UNSIGNED = SECURITY_SUPPLIED.workloads.filter((w) => w.signature?.verdict === 'fail' && w.config !== null);

export const SECURITY_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  [base('security')]: SECURITY_SUPPLIED,
  [configPath(EXTRA_CLUSTER, SECURITY_UNSIGNED)]: Object.fromEntries(SECURITY_UNSIGNED.map((w) => [configKey(w), w.config])),
  [`${base('security')}cluster`]: SECURITY_CLUSTER,
  [`${base('security')}rbac`]: SECURITY_RBAC,
  [`${base('security')}compliance`]: SECURITY_COMPLIANCE,
  [`${base('security')}policies`]: SECURITY_POLICIES,
  [`${base('security')}policies/kyverno/require-run-as-nonroot`]: SECURITY_POLICY,
  [SECURITY_CONFIG_PATH]: SECURITY_CONFIG,
  [`${base('security')}workload/shop/Deployment/checkout-api`]: withSignature(SECURITY_CHECKOUT),
  [`${base('security')}workload/shop/Deployment/checkout-api/sbom`]: SECURITY_CHECKOUT_SBOM,
};

/** The same workload where a policy engine answered: its tab lists what the engine found. */
const SECURITY_JUDGED_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  ...SECURITY_ANSWERS,
  [`${base('security')}workload/shop/Deployment/checkout-api`]: {
    ...withSignature(SECURITY_CHECKOUT),
    policies: { sources: SECURITY_POLICIES.sources, counts: SECURITY_POLICIES.totals, results: SECURITY_POLICY.results, total: SECURITY_POLICY.results.length },
  },
};

/** Four times as many workloads and policies, three in four of them under a longer name. */
const LONGER = ['', '-preprod-eu-west-3', '-canary', '-staging'];
const longer = <T extends { name: string }>(all: readonly T[]): T[] => LONGER.flatMap((end) => all.map((x) => ({ ...x, name: x.name + end })));
const MANY_WORKLOADS = { ...SECURITY_SUPPLIED, total: SECURITY_SUPPLIED.workloads.length * LONGER.length, workloads: longer(SECURITY_SUPPLIED.workloads) };
/** The config checks are asked for the first page. */
const MANY_AUDITED = MANY_WORKLOADS.workloads.slice(0, 100).filter((w) => w.config !== null);
const SECURITY_MANY_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  ...SECURITY_ANSWERS,
  [base('security')]: MANY_WORKLOADS,
  [configPath(EXTRA_CLUSTER, MANY_AUDITED)]: Object.fromEntries(MANY_AUDITED.map((w) => [configKey(w), w.config])),
  [`${base('security')}policies`]: { ...SECURITY_POLICIES, policies: longer(SECURITY_POLICIES.policies), resources: longer(SECURITY_POLICIES.resources) },
};

/** Counts of four figures and more, a score of 10.0, and names as long as a cluster gives them. */
const LARGE = { critical: 1042, high: 12_345, medium: 1234, low: 10_480, unknown: 0 };
const LONG_NAME = 'kube-prometheus-stack-prometheus-node-exporter';
/** Names that a cluster has, which one line holds. */
const USUAL_NAMESPACES = ['gatekeeper-system', 'external-secrets-operator'];
const LONG_PATH = `/usr/share/${'example-application/configuration/'.repeat(3)}credentials.json`;
const LARGE_OUTCOMES = { fail: 1234, error: 1042, warn: 12_345, audit: 0 };
const LARGE_CONFIG = Object.fromEntries(Object.entries(SECURITY_CONFIG).map(([k, v], i) => [k, i === 0 ? LARGE : v]));
const first = <T,>(all: readonly T[], with_: (x: T) => T): T[] => all.map((x, i) => (i === 0 ? with_(x) : x));
const SECURITY_LARGE_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  ...SECURITY_ANSWERS,
  [base('security')]: { ...SECURITY_SUPPLIED, workloads: first(SECURITY_SUPPLIED.workloads, (w) => ({ ...w, counts: LARGE, secrets: 1042 })) },
  [SECURITY_CONFIG_PATH]: LARGE_CONFIG,
  // The second has no date of its scan.
  [`${base('security')}rbac`]: { ...SECURITY_RBAC, rows: first(SECURITY_RBAC.rows, (r) => ({ ...r, counts: LARGE })).map(({ scanned, ...r }, i) => (i === 1 || scanned === undefined ? r : { ...r, scanned })) },
  [`${base('security')}compliance`]: { ...SECURITY_COMPLIANCE, reports: SECURITY_COMPLIANCE.reports.map((r) => ({ ...r, controls: first(r.controls, (c) => ({ ...c, fail: 1042 })) })) },
  [`${base('security')}policies`]: {
    ...SECURITY_POLICIES,
    policies: first(SECURITY_POLICIES.policies, (p) => ({ ...p, counts: LARGE_OUTCOMES, resources: 14_621 })),
    resources: first(SECURITY_POLICIES.resources, (r) => ({ ...r, counts: LARGE_OUTCOMES, policies: 1042 })),
  },
  [`${base('security')}policies/kyverno/require-run-as-nonroot`]: { ...SECURITY_POLICY, results: first(SECURITY_POLICY.results, (r) => ({ ...r, name: LONG_NAME, namespace: LONG_NAME, rule: `autogen-${LONG_NAME}` })).map((r, i) => ({ ...r, namespace: USUAL_NAMESPACES[i - 1] ?? r.namespace })) },
  [`${base('security')}workload/shop/Deployment/checkout-api`]: {
    ...withSignature(SECURITY_CHECKOUT),
    containers: first(SECURITY_CHECKOUT.containers, (c) => ({ ...c, counts: LARGE })),
    cves: first(SECURITY_CHECKOUT.cves, (c) => ({ ...c, score: 10 })),
    secrets: first(SECURITY_CHECKOUT.secrets, (s) => ({ ...s, target: LONG_PATH })),
    policies: { sources: SECURITY_POLICIES.sources, counts: SECURITY_POLICIES.totals, results: first(SECURITY_POLICY.results, (r) => ({ ...r, policy: `require-${LONG_NAME}`, rule: `autogen-${LONG_NAME}` })), total: SECURITY_POLICY.results.length },
  },
  // A component whose version, type and license were not found.
  [`${base('security')}workload/shop/Deployment/checkout-api/sbom`]: { ...SECURITY_CHECKOUT_SBOM, components: first(SECURITY_CHECKOUT_SBOM.components, (c) => ({ ...c, version: '', type: '', license: '' })) },
};

/** The names of a page: as people have them, and as long as a cluster takes them. */
interface Names {
  readonly name: string;
  readonly namespace: string;
  readonly container: string;
  readonly image: string;
  readonly pkg: string;
  readonly version: string;
}
const USUAL_NAMES: Names = {
  name: LONG_NAME,
  namespace: 'monitoring',
  container: 'prometheus-config-reloader',
  image: 'quay.io/prometheus-operator/prometheus-config-reloader:v0.71.2',
  pkg: 'golang.org/x/crypto',
  version: 'v0.0.0-20220622213112-05595931fe9d',
};
const LONGEST = 'storefront-recommendation-engine-background-worker-canary-eu-w3';
const LONGEST_NAMES: Names = {
  name: LONGEST,
  namespace: LONGEST,
  container: LONGEST,
  image: `registry.example.com/storefront/${LONGEST}:v1.14.2`,
  pkg: `github.com/example/${LONGEST}`,
  version: 'v0.0.0-20220622213112-05595931fe9d',
};
/** As long as a name may be and keep to one line. */
const HELD_NAMES: Names = {
  name: 'storefront-recommendation-engine',
  namespace: 'storefront-recommendation-worker',
  container: 'storefront-recommendation-worker',
  image: 'registry.example.com/shop:1.14',
  pkg: 'github.com/example/storefron',
  version: '1:1.2.11.dfsg-2+deb1',
};
/** A container and an image that each fit a line, and not the same one. */
const PAIRED_NAMES: Names = { ...HELD_NAMES, container: 'community-management-web-mgmt', image: 'registry.example.com/comms/webhook-mgmt:2.14' };
/** One name in two is long, so that each table holds both. */
const everyOther = <T,>(all: readonly T[], with_: (x: T) => T): T[] => all.map((x, i) => (i % 2 === 0 ? with_(x) : x));
const securityNamed = (to: Names): Readonly<Record<string, ExtraAnswer>> => {
  const contained = <T extends { container: string }>(x: T): T => ({ ...x, container: x.container === 'api' ? to.container : x.container });
  const placed = <T extends { name: string; namespace?: string }>(x: T): T => ({ ...x, name: to.name, namespace: to.namespace });
  return {
    ...SECURITY_ANSWERS,
    [`${base('security')}cluster`]: { ...SECURITY_CLUSTER, rows: everyOther(SECURITY_CLUSTER.rows, (r) => ({ ...placed(r), ...(r.image === undefined ? {} : { image: to.image }) })) },
    [`${base('security')}rbac`]: { ...SECURITY_RBAC, rows: everyOther(SECURITY_RBAC.rows, placed) },
    [`${base('security')}policies`]: { ...SECURITY_POLICIES, resources: everyOther(SECURITY_POLICIES.resources, placed) },
    [`${base('security')}policies/kyverno/require-run-as-nonroot`]: { ...SECURITY_POLICY, results: everyOther(SECURITY_POLICY.results, placed) },
    [`${base('security')}workload/shop/Deployment/checkout-api`]: {
      ...withSignature(SECURITY_CHECKOUT),
      containers: SECURITY_CHECKOUT.containers.map((c) => (c.container === 'api' ? { ...contained(c), image: to.image } : c)),
      cves: everyOther(SECURITY_CHECKOUT.cves.map(contained), (c) => ({ ...c, pkg: to.pkg, installed: to.version, fixed: to.version })),
    },
    [`${base('security')}workload/shop/Deployment/checkout-api/sbom`]: {
      ...SECURITY_CHECKOUT_SBOM,
      images: SECURITY_CHECKOUT_SBOM.images.map((i) => (i.container === 'api' ? { ...contained(i), image: to.image } : i)),
      components: everyOther(SECURITY_CHECKOUT_SBOM.components.map(contained), (c) => ({ ...c, name: to.pkg, version: to.version })),
    },
  };
};

/** The Deployment's tab and tile: its brief, its detail for the ten worst
 *  CVEs, and the console's menu saying the extra is on. */
export const SECURITY_PANEL_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  ...SECURITY_ANSWERS,
  [`${base('security')}brief/shop/checkout-api?kind=deployments`]: withBriefSignature(SECURITY_CHECKOUT_BRIEF),
  [`/api/c/${EXTRA_CLUSTER}/nav`]: {
    state: 'ok',
    data: { groups: [{ key: 'extra', label: 'Extra', items: [{ text: 'Security Center', href: `/c/${EXTRA_CLUSTER}/x/security` }], deferred: false }] },
  } satisfies components['schemas']['NavEnvelope'],
};

/** A cluster without trivy-operator: the page's own route, and the console's
 *  install route the page links to. */
export const SECURITY_INSTALL_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  [base('security')]: SECURITY_ABSENT,
  [`/api/c/${EXTRA_CLUSTER}/prereq/trivy-operator`]: SECURITY_PREREQ,
  [`/api/c/${EXTRA_CLUSTER}/prereq/trivy-operator/preview`]: SECURITY_INSTALL_PLAN,
};

/** Neither Argo CD nor Flux on the cluster: one short state. */
const ARGOCD_NEITHER_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  [base('argocd')]: new ExtraProblem(404, { code: 'kind_unknown', message: 'This cluster serves no applications.argoproj.io, so Argo CD is not installed on it.' }),
  [`${base('argocd')}settings`]: { tool: 'auto' } satisfies SettingsAnswer,
  [`${base('argocd')}flux`]: { objects: [], complete: true, absent: 'kind_unknown', message: 'This cluster serves neither Kustomizations nor HelmReleases, so Flux CD is not installed on it.' } satisfies FluxAnswer,
};

/** Flux alone, with the Weave GitOps address set. */
const ARGOCD_FLUX_ANSWERS: Readonly<Record<string, ExtraAnswer>> = {
  [base('argocd')]: new ExtraProblem(404, { code: 'kind_unknown', message: 'This cluster serves no applications.argoproj.io, so Argo CD is not installed on it.' }),
  [`${base('argocd')}settings`]: { tool: 'auto', fluxUrl: 'https://gitops.example.com' } satisfies SettingsAnswer,
  [`${base('argocd')}flux`]: {
    complete: true,
    objects: [
      { kind: 'Kustomization', namespace: 'flux-system', name: 'apps', ready: 'True', reason: 'ReconciliationSucceeded', reconciling: false, stalled: false, suspended: false, revision: 'main@sha1:4f9c2e1', deleting: false },
      { kind: 'Kustomization', namespace: 'flux-system', name: 'infrastructure', ready: 'False', reason: 'BuildFailed', reconciling: false, stalled: true, suspended: false, deleting: false },
      { kind: 'HelmRelease', namespace: 'podinfo', name: 'podinfo', ready: 'True', reason: 'InstallSucceeded', reconciling: false, stalled: false, suspended: false, revision: '6.7.1', deleting: false },
    ],
  } satisfies FluxAnswer,
};

/** The scenes, by name: which extra, and what its routes answer. */
export const EXTRA_SCENES = {
  'extra-argocd': { key: 'argocd', answers: ARGOCD_ANSWERS },
  'extra-argocd-app': { key: 'argocd', answers: argocdApp(ARGOCD_APP.name), at: `x/argocd/applications/${ARGOCD_APP.namespace}/${ARGOCD_APP.name}` },
  'extra-argocd-app-long': { key: 'argocd', answers: argocdApp(ARGOCD_LONG, ARGOCD_LONG_PARTS), at: `x/argocd/applications/${ARGOCD_APP.namespace}/${ARGOCD_LONG}` },
  'extra-argocd-neither': { key: 'argocd', answers: ARGOCD_NEITHER_ANSWERS },
  'extra-argocd-flux': { key: 'argocd', answers: ARGOCD_FLUX_ANSWERS },
  'extra-kubecron': { key: 'kubecron', answers: KUBECRON_ANSWERS },
  // What the ordinary cluster does not have: a firing missed, a schedule nobody can read, runs in flight at once.
  'extra-kubecron-odd': {
    key: 'kubecron',
    answers: {
      ...KUBECRON_ANSWERS,
      [base('kubecron')]: {
        ...CRON_BOARD,
        cronJobs: [
          ...CRONJOBS,
          cron('data', 'nightly-snapshot-of-the-orders-warehouse', '0 1 * * *', { ago: 32 * HOUR, ahead: 16 * HOUR }, { runs: 6, failed: 0, avg: 61_000, max: 90_000 }, { verdict: 'missed', lateMs: 8 * HOUR }),
          cron('shop', 'price-refresh', '*/5 * * * *', { ago: MINUTE, ahead: 4 * MINUTE }, { runs: 2016, failed: 4, avg: 301_000, max: 640_000 }, { activeCount: 3 }),
          { namespace: 'platform', name: 'audit-export', schedule: '0 4 * * *', timeZone: 'Mars/Olympus', suspended: false, verdict: 'unknown', unresolved: 'spec.timeZone is "Mars/Olympus", which is not an IANA zone name', activeCount: 0, runs: [{ name: 'audit-export-1', status: 'Failed', class: 'bad', durationMs: 4_000 }] },
        ],
      } satisfies Board & { cronJobs: CronJob[] },
    },
  },
  // The same with thirty-two namespaces, some of them with long names.
  'extra-kubeadjust-many': { key: 'kubeadjust', answers: { ...KUBEADJUST_ANSWERS, [base('kubeadjust')]: MANY_CARDS } },
  'extra-kubeadjust': { key: 'kubeadjust', answers: KUBEADJUST_ANSWERS },
  'extra-kubeadjust-no-prometheus': { key: 'kubeadjust', answers: { ...KUBEADJUST_ANSWERS, [base('kubeadjust')]: { ...ADJUST_PAGE, window: 'no-prometheus' } } },
  'extra-kubeadjust-namespace': { key: 'kubeadjust', answers: KUBEADJUST_ANSWERS, at: 'x/kubeadjust?ns=shop' },
  'extra-kubeadjust-apply': { key: 'kubeadjust', answers: KUBEADJUST_APPLY_ANSWERS, at: 'x/kubeadjust?ns=shop' },
  'extra-kubeadjust-unmade': { key: 'kubeadjust', answers: KUBEADJUST_UNMADE_ANSWERS, at: 'x/kubeadjust?ns=shop' },
  'extra-events': { key: 'events', answers: EVENTS_ANSWERS(EXTRA_CLUSTER) },
  'extra-events-namespace': { key: 'events', answers: EVENTS_ANSWERS(EXTRA_CLUSTER), at: 'x/events?namespace=shop' },
  'extra-events-namespace-refused': {
    key: 'events',
    answers: { ...EVENTS_ANSWERS(EXTRA_CLUSTER), ...Object.fromEntries(Object.entries(eventsOddAnswers(EXTRA_CLUSTER, 'refused', (status, body) => new ExtraProblem(status, body))).map(([at, body]) => [`${at}&namespace=shop`, body])) },
    at: 'x/events?namespace=shop',
  },
  'extra-events-refused': { key: 'events', answers: eventsOddAnswers(EXTRA_CLUSTER, 'refused', (status, body) => new ExtraProblem(status, body)) },
  'extra-events-pods-refused': { key: 'events', answers: eventsOddAnswers(EXTRA_CLUSTER, 'pods', (status, body) => new ExtraProblem(status, body)) },
  'extra-events-failed': { key: 'events', answers: eventsOddAnswers(EXTRA_CLUSTER, 'failed', (status, body) => new ExtraProblem(status, body)) },
  'extra-events-partial': { key: 'events', answers: eventsOddAnswers(EXTRA_CLUSTER, 'partial', (status, body) => new ExtraProblem(status, body)) },
  'extra-events-nothing': { key: 'events', answers: eventsOddAnswers(EXTRA_CLUSTER, 'nothing', (status, body) => new ExtraProblem(status, body)) },
  // The same page with names as long as Kubernetes allows (#34).
  'extra-events-long': { key: 'events', answers: EVENTS_LONG_ANSWERS(EXTRA_CLUSTER) },
  // Long reasons, with and without a change before them, at a phone's width (#584).
  'extra-events-reasons': { key: 'events', answers: EVENTS_REASONS_ANSWERS(EXTRA_CLUSTER) },
  // 17 nodes added in 20 minutes and about two thousand Events (#86).
  'extra-events-nodes': { key: 'events', answers: EVENTS_NODES_ANSWERS(EXTRA_CLUSTER) },
  // Not pages: the compact line on a Deployment's Details, and its Events tab, each alone.
  'extra-events-line': {
    key: 'events',
    answers: {
      ...EVENTS_ANSWERS(EXTRA_CLUSTER),
      [`/api/c/${EXTRA_CLUSTER}/nav`]: {
        state: 'ok',
        data: { groups: [{ key: 'extra', label: 'Extra', items: [{ text: 'Event Intelligence', href: `/c/${EXTRA_CLUSTER}/x/events` }], deferred: false }] },
      } satisfies components['schemas']['NavEnvelope'],
    },
    shortcut: { kind: 'deployments', namespace: 'shop', name: 'checkout-api' },
  },
  'extra-events-tab': {
    key: 'events',
    answers: EVENTS_ANSWERS(EXTRA_CLUSTER),
    tab: { key: 'events', kind: 'deployments', namespace: 'shop', name: 'checkout-api' },
  },
  'extra-dns': { key: 'dns', answers: DNS_ANSWERS(EXTRA_CLUSTER) },
  'extra-dns-no-metrics': { key: 'dns', answers: DNS_NO_METRICS_ANSWERS(EXTRA_CLUSTER) },
  'extra-dns-forward': { key: 'dns', answers: DNS_FORWARD_ANSWERS(EXTRA_CLUSTER) },
  'extra-dns-zones': { key: 'dns', answers: DNS_MANY_ZONES_ANSWERS(EXTRA_CLUSTER) },
  'extra-dns-refused': { key: 'dns', answers: dnsStats(new ExtraProblem(DNS_REFUSED.status, DNS_REFUSED.body)) },
  'extra-dns-failed': { key: 'dns', answers: dnsStats(new ExtraProblem(DNS_FAILED.status, DNS_FAILED.body)) },
  'extra-redis': { key: 'redis', answers: REDIS_ANSWERS },
  'extra-redis-odd': { key: 'redis', answers: { [`${base('redis')}?ns=shop`]: REDIS_ODD }, at: 'x/redis?ns=shop' },
  'extra-redis-instance': { key: 'redis', answers: REDIS_INSTANCE_ANSWERS, at: 'x/redis/shop/cart-redis-master/6379' },
  'extra-redis-thousand': { key: 'redis', answers: REDIS_THOUSAND_ANSWERS, at: 'x/redis/shop/cart-redis-master/6379' },
  'extra-runtime': { key: 'runtime', answers: JVM_ANSWERS },
  'extra-runtime-noted': { key: 'runtime', answers: { [base('runtime')]: JVM_NOTED } },
  'extra-runtime-noted-apart': { key: 'runtime', answers: { [base('runtime')]: JVM_NOTED_APART } },
  'extra-runtime-many': { key: 'runtime', answers: { [base('runtime')]: MANY_JVM } },
  'extra-netinspect': { key: 'netinspect', answers: NETINSPECT_ANSWERS, at: NETINSPECT_AT.cluster },
  'extra-netinspect-longest': { key: 'netinspect', answers: NETINSPECT_LONGEST_ANSWERS, at: 'x/netinspect' },
  // 120 namespaces: as this version's server sends them, and folded at 40 as before.
  'extra-netinspect-many': { key: 'netinspect', answers: NETINSPECT_MANY_ANSWERS, at: 'x/netinspect' },
  'extra-netinspect-many-folded': { key: 'netinspect', answers: NETINSPECT_MANY_FOLDED_ANSWERS, at: 'x/netinspect' },
  'extra-netinspect-namespace': { key: 'netinspect', answers: NETINSPECT_ANSWERS, at: NETINSPECT_AT.namespace },
  'extra-netinspect-service': { key: 'netinspect', answers: NETINSPECT_ANSWERS, at: NETINSPECT_AT.service },
  // Not a page: the Network tab of a pod, alone.
  // ledger-db-0's line on its Details, whose press opens the enlarged view.
  'extra-netinspect-tile-ledger': {
    key: 'netinspect',
    answers: {
      ...NETINSPECT_ANSWERS,
      [`/api/c/${EXTRA_CLUSTER}/nav`]: {
        state: 'ok',
        data: { groups: [{ key: 'extra', label: 'Extra', items: [{ text: 'Network Inspector', href: `/c/${EXTRA_CLUSTER}/x/netinspect` }], deferred: false }] },
      } satisfies components['schemas']['NavEnvelope'],
    },
    shortcut: { kind: 'pods', namespace: 'payments', name: 'ledger-db-0' },
  },
  'extra-netinspect-tab': { key: 'netinspect', answers: NETINSPECT_ANSWERS, tab: { key: 'pod', kind: 'pods', namespace: 'payments', name: 'ledger-db-0' } },
  'extra-netinspect-calico': { key: 'netinspect', answers: NETINSPECT_NEW_ANSWERS, at: NETINSPECT_NEW_AT.calico },
  'extra-netinspect-admin': { key: 'netinspect', answers: NETINSPECT_NEW_ANSWERS, at: NETINSPECT_NEW_AT.admin },
  // One pod per case of netinspect-badges.fixture.ts: its tile on the Details, and its Network tab.
  ...Object.fromEntries(
    Object.keys(BADGE_CASES).flatMap((name) => {
      const answers = {
        ...BADGE_ANSWERS,
        [`/api/c/${EXTRA_CLUSTER}/nav`]: {
          state: 'ok',
          data: { groups: [{ key: 'extra', label: 'Extra', items: [{ text: 'Network Inspector', href: `/c/${EXTRA_CLUSTER}/x/netinspect` }], deferred: false }] },
        } satisfies components['schemas']['NavEnvelope'],
      };
      return [
        [`extra-netinspect-tile-${name}`, { key: 'netinspect', answers, shortcut: { kind: 'pods', namespace: 'cases', name } }],
        [`extra-netinspect-badges-${name}`, { key: 'netinspect', answers, tab: { key: 'pod', kind: 'pods', namespace: 'cases', name } }],
      ];
    }),
  ),
  // Both flow UIs set by an address, so each is a link.
  'extra-netinspect-uis': {
    key: 'netinspect',
    answers: { ...NETINSPECT_ANSWERS, [`${base('netinspect')}uis`]: { hubble: { url: 'https://hubble.example.com' }, whisker: { url: 'https://whisker.example.com' } } },
    at: NETINSPECT_AT.cluster,
  },
  'extra-netinspect-pod': { key: 'netinspect', answers: NETINSPECT_ANSWERS, at: NETINSPECT_AT.pod },
  'extra-pending': { key: 'pending', answers: PENDING_ANSWERS(EXTRA_CLUSTER) },
  'extra-pending-pod': { key: 'pending', answers: PENDING_ANSWERS(EXTRA_CLUSTER), at: PENDING_POD_AT },
  ...Object.fromEntries(
    Object.entries(PENDING_SCALER_ANSWERS(EXTRA_CLUSTER)).map(([name, answers]) => [`extra-pending-scaler-${name}`, { key: 'pending', answers, at: PENDING_POD_AT }]),
  ),
  'extra-pending-long': { key: 'pending', answers: PENDING_LONG_ANSWERS(EXTRA_CLUSTER) },
  'extra-pending-checks': { key: 'pending', answers: PENDING_CHECKS_ANSWERS(EXTRA_CLUSTER), at: PENDING_POD_AT },
  // A pod the scheduler nominated a node for, after evicting lower-priority pods there.
  'extra-pending-nominated': { key: 'pending', answers: PENDING_NOMINATED_ANSWERS(EXTRA_CLUSTER), at: PENDING_NOMINATED_AT },
  // Not a page: the tile on a Pending pod's panel, which opens the debug window.
  'extra-pending-tile': {
    key: 'pending',
    answers: {
      ...PENDING_ANSWERS(EXTRA_CLUSTER),
      [`/api/c/${EXTRA_CLUSTER}/nav`]: {
        state: 'ok',
        data: { groups: [{ key: 'extra', label: 'Extra', items: [{ text: 'Pod Debugging', href: `/c/${EXTRA_CLUSTER}/x/pending` }], deferred: false }] },
      } satisfies components['schemas']['NavEnvelope'],
    },
    shortcut: PENDING_POD,
  },
  // Not a page: the Pending tab of a pending pod, drawn as the panel draws it.
  'extra-pending-pod-tab': { key: 'pending', answers: PENDING_ANSWERS(EXTRA_CLUSTER), tab: PENDING_POD },
  // Not a page: the Pending tab of a Deployment with pods waiting, and of one whose controller was refused.
  'extra-pending-workload': { key: 'pending', answers: PENDING_WORKLOAD_ANSWERS(EXTRA_CLUSTER), tab: PENDING_CHECKOUT },
  'extra-pending-refused': { key: 'pending', answers: PENDING_WORKLOAD_ANSWERS(EXTRA_CLUSTER), tab: PENDING_REFUSED },
  // The page with a pod's JVM tab open beside the list.
  'extra-runtime-panel': { key: 'runtime', answers: { ...JVM_ANSWERS, ...JVM_TAB_ANSWERS } },
  // Not a page: the JVM tab of one pod, drawn as the object panel draws it.
  'extra-runtime-tab': {
    key: 'runtime',
    answers: JVM_TAB_ANSWERS,
    tab: { key: 'jvm', kind: 'pods', namespace: 'shop', name: 'billing-7c9f4d-x2kq' },
  },
  // The same tab on a JVM started with -XX:+DisableAttachMechanism: Inspect is refused.
  'extra-runtime-attach-disabled': {
    key: 'runtime',
    answers: {
      ...JVM_TAB_ANSWERS,
      [`${JVM_POD_PATH}/app/inspect`]: new ExtraProblem(422, {
        code: 'attach_disabled',
        message: 'The JVM does not support the attach mechanism: it was started with -XX:+DisableAttachMechanism, so jcmd cannot ask it anything.',
        detail: 'com.sun.tools.attach.AttachNotSupportedException: The VM does not support the attach mechanism',
      }),
    },
    tab: { key: 'jvm', kind: 'pods', namespace: 'shop', name: 'billing-7c9f4d-x2kq' },
  },
  // The same tab on a JRE image: no jcmd, the JVM read from its performance file.
  'extra-runtime-jre': {
    key: 'runtime',
    answers: JVM_JRE_TAB_ANSWERS,
    tab: { key: 'jvm', kind: 'pods', namespace: 'shop', name: 'billing-7c9f4d-x2kq' },
  },
  // The same tab on a distroless image: no shell, read from a tool container.
  'extra-runtime-distroless': {
    key: 'runtime',
    answers: JVM_DISTROLESS_TAB_ANSWERS,
    tab: { key: 'jvm', kind: 'pods', namespace: 'shop', name: 'billing-7c9f4d-x2kq' },
  },
  // The same, as the tab answered it before tool containers.
  'extra-runtime-distroless-before': {
    key: 'runtime',
    answers: JVM_DISTROLESS_BEFORE_ANSWERS,
    tab: { key: 'jvm', kind: 'pods', namespace: 'shop', name: 'billing-7c9f4d-x2kq' },
  },
  // The same tab, for its thread dump: the deadlock of the Go tests' JDK 21 dump.
  // A Python pod's tab: its processes out of /proc and prometheus_client's series.
  'extra-runtime-python': {
    key: 'runtime',
    answers: PY_TAB_ANSWERS,
    tab: { key: 'python', kind: 'pods', namespace: 'shop', name: 'catalog-5d8f6b-q7zt' },
  },
  'extra-runtime-python-nometrics': {
    key: 'runtime',
    answers: PY_TAB_NO_METRICS_ANSWERS,
    tab: { key: 'python', kind: 'pods', namespace: 'shop', name: 'catalog-5d8f6b-q7zt' },
  },
  // The same tab, py-spy's stacks and flame graph; before the tool container; refused.
  'extra-runtime-python-pyspy': {
    key: 'runtime',
    answers: PY_PYSPY_ANSWERS,
    tab: { key: 'python', kind: 'pods', namespace: 'shop', name: 'catalog-5d8f6b-q7zt' },
  },
  'extra-runtime-python-tools': {
    key: 'runtime',
    answers: PY_PYSPY_TOOLS_ANSWERS,
    tab: { key: 'python', kind: 'pods', namespace: 'shop', name: 'catalog-5d8f6b-q7zt' },
  },
  'extra-runtime-python-refused': {
    key: 'runtime',
    answers: PY_PYSPY_REFUSED_ANSWERS,
    tab: { key: 'python', kind: 'pods', namespace: 'shop', name: 'catalog-5d8f6b-q7zt' },
  },
  'extra-runtime-threads': {
    key: 'runtime',
    answers: JVM_TAB_ANSWERS,
    tab: { key: 'jvm', kind: 'pods', namespace: 'shop', name: 'billing-7c9f4d-x2kq' },
  },
  // The same tab, for its class histogram: the JDK 21 histogram of the Go tests.
  'extra-runtime-histogram': {
    key: 'runtime',
    answers: JVM_TAB_ANSWERS,
    tab: { key: 'jvm', kind: 'pods', namespace: 'shop', name: 'billing-7c9f4d-x2kq' },
  },
  // The same tab, for its memory history: a week of a container that restarted.
  'extra-runtime-history': {
    key: 'runtime',
    answers: JVM_TAB_ANSWERS,
    tab: { key: 'jvm', kind: 'pods', namespace: 'shop', name: 'billing-7c9f4d-x2kq' },
  },
  // Not a page either: the tile the extra draws at the top of the pod's Details.
  'extra-runtime-tile': {
    key: 'runtime',
    answers: JVM_TILE_ANSWERS,
    shortcut: { kind: 'pods', namespace: 'shop', name: 'billing-7c9f4d-x2kq' },
  },
  // Not a page: the Argo CD tab of an OutOfSync Deployment, alone.
  'extra-argocd-tab': {
    key: 'argocd',
    answers: ARGOCD_TAB_ANSWERS,
    tab: { key: 'sync', kind: 'deployments', namespace: 'shop', name: 'checkout-api' },
  },
  'extra-cnpg': { key: 'cnpg', answers: CNPG_ANSWERS },
  // An identity that may not read the custom resource definitions, and a catalog read that failed.
  'extra-cnpg-crd-refused': {
    key: 'cnpg',
    answers: {
      [base('cnpg')]: new ExtraProblem(403, {
        code: 'list_forbidden',
        message: 'You may not read the custom resource definitions, so whether CloudNativePG is installed is unknown.',
        detail: 'customresourcedefinitions.apiextensions.k8s.io is forbidden: User "dev" cannot list resource "customresourcedefinitions" at the cluster scope',
      }),
    },
  },
  'extra-cnpg-crd-failed': {
    key: 'cnpg',
    answers: {
      [base('cnpg')]: new ExtraProblem(502, { code: 'kind_unresolved', message: 'Resolving clusters.postgresql.cnpg.io failed.', detail: 'the server was unable to return a response in the time allotted' }),
    },
  },
  'extra-cnpg-wrong': { key: 'cnpg', answers: { ...CNPG_ANSWERS, [base('cnpg')]: CNPG_WRONG } },
  'extra-cnpg-one': { key: 'cnpg', answers: { ...CNPG_ANSWERS, [base('cnpg')]: { ...CNPG_OVERVIEW, clusters: PG_FIVE.slice(0, 1) } } },
  'extra-cnpg-two': { key: 'cnpg', answers: { ...CNPG_ANSWERS, [base('cnpg')]: { ...CNPG_OVERVIEW, clusters: PG_CLUSTERS.slice(1, 3) } } },
  'extra-cnpg-five': { key: 'cnpg', answers: { ...CNPG_ANSWERS, [base('cnpg')]: { ...CNPG_OVERVIEW, clusters: PG_FIVE } } },
  // In trouble with every instance said to be fine, short of one, and calm.
  'extra-cnpg-stuck': {
    key: 'cnpg',
    answers: {
      ...CNPG_ANSWERS,
      [base('cnpg')]: {
        ...CNPG_OVERVIEW,
        clusters: PG_CLUSTERS.slice(3, 6).map((s, i) =>
          i === 0
            ? { ...s, health: 'failing' as const, phase: 'Unable to create required cluster objects' }
            : i === 1
              ? { ...s, health: 'degraded' as const, phase: 'Creating a new replica', expected: s.instances.length + 1 }
              : s,
        ),
      },
    },
  },
  'extra-cnpg-forty': { key: 'cnpg', answers: { ...CNPG_ANSWERS, [base('cnpg')]: { ...CNPG_MANY, clusters: CNPG_MANY.clusters.slice(0, 40) } } },
  'extra-cnpg-large': { key: 'cnpg', answers: { ...CNPG_ANSWERS, [base('cnpg')]: { ...CNPG_WRONG, clusters: CNPG_WRONG.clusters.slice(-2) } } },
  'extra-cnpg-many': { key: 'cnpg', answers: { ...CNPG_ANSWERS, [base('cnpg')]: CNPG_MANY } },
  'extra-cnpg-partial': { key: 'cnpg', answers: { ...CNPG_ANSWERS, [base('cnpg')]: CNPG_PARTIAL } },
  'extra-cnpg-calm': { key: 'cnpg', answers: { ...CNPG_ANSWERS, [base('cnpg')]: { ...CNPG_OVERVIEW, clusters: PG_CLUSTERS.slice(3, 6) } } },
  'extra-cnpg-sick': { key: 'cnpg', answers: {
      ...CNPG_ANSWERS,
      [`${base('cnpg')}clusters/shop/orders`]: CNPG_SICK,
      [`${base('cnpg')}clusters/${CNPG_SICK.summary.namespace}/${CNPG_SICK.summary.name}/lag`]: {
        primary: CNPG_SICK.members[0]?.name ?? '',
        replicas: CNPG_SICK.members.slice(2).map((m, i) => ({ name: m.name, state: i === 0 ? 'catchup' : 'streaming', sync: 'async', ...(i === 0 ? { write: 41.2, flush: 58, replay: 312 } : { write: 0.0012 }) })),
      } satisfies Lag,
    }, at: 'x/cnpg/clusters/shop/orders' },
  // Failing before its operator named an instance.
  'extra-cnpg-none': {
    key: 'cnpg',
    answers: {
      ...CNPG_ANSWERS,
      [`${base('cnpg')}clusters/shop/orders`]: { ...CNPG_SICK, members: [], summary: { ...CNPG_SICK.summary, health: 'failing' as const, phase: 'Unable to create required cluster objects', instances: [], ready: 0 } },
    },
    at: 'x/cnpg/clusters/shop/orders',
  },
  'extra-cnpg-cluster': {
    key: 'cnpg',
    answers: { ...CNPG_ANSWERS, [`${base('cnpg')}clusters/shop/orders/statement?db=app`]: { available: true }, [`${base('cnpg')}clusters/shop/orders/statement`]: SQL_ANSWER },
    at: 'x/cnpg/clusters/shop/orders',
  },
  // One that nothing answers for: a page with no more than its address.
  'extra-cnpg-cluster-unread': { key: 'cnpg', answers: CNPG_ANSWERS, at: 'x/cnpg/clusters/shop/orders-archive' },
  // A backup every hour, and one of them failed.
  'extra-cnpg-hourly': {
    key: 'cnpg',
    answers: {
      ...CNPG_ANSWERS,
      [`${base('cnpg')}clusters/shop/orders`]: {
        ...CNPG_ORDERS,
        backups: Array.from({ length: 24 * 12 }, (_, h) => ({ name: `orders-hourly-${String(h)}`, phase: h === 77 ? 'failed' : 'completed', stoppedAt: new Date(Date.parse(CNPG_ORDERS.now) - (h + 0.5) * 3_600_000).toISOString(), ...(h === 77 ? { error: 'connection reset by peer' } : {}) })),
      } satisfies CnpgDetail,
    },
    at: 'x/cnpg/clusters/shop/orders',
  },
  // The table window: the owner's session and a page of orders.
  'extra-cnpg-window': {
    key: 'cnpg',
    answers: {
      ...CNPG_ANSWERS,
      [`${base('cnpg')}clusters/shop/orders/tables`]: {
        ...(CNPG_ANSWERS[`${base('cnpg')}clusters/shop/orders/tables`] as Tables),
        role: 'app',
        unreadable: 0,
      } satisfies Tables,

    },
    at: 'x/cnpg/clusters/shop/orders',
  },
  // The same table in a page of its own, as the window's new-window button opens it.
  'extra-cnpg-table-page': {
    key: 'cnpg',
    answers: CNPG_ANSWERS,
    at: `/w/c/${EXTRA_CLUSTER}/x/cnpg/clusters/shop/orders/table?db=app&schema=public&table=orders`,
  },
  // The table page's SQL tab: one statement and its result.
  'extra-cnpg-sql': {
    key: 'cnpg',
    answers: { ...CNPG_ANSWERS, [`${base('cnpg')}clusters/shop/orders/statement?db=app`]: { available: true }, [`${base('cnpg')}clusters/shop/orders/statement`]: SQL_ANSWER },
    at: `/w/c/${EXTRA_CLUSTER}/x/cnpg/clusters/shop/orders/table?db=app&schema=public&table=orders`,
  },
  // The same, and Postgres refused the statement where it placed the error.
  'extra-cnpg-sql-error': {
    key: 'cnpg',
    answers: {
      ...CNPG_ANSWERS,
      [`${base('cnpg')}clusters/shop/orders/statement?db=app`]: { available: true } satisfies { available: boolean },
      [`${base('cnpg')}clusters/shop/orders/statement`]: new ExtraProblem(422, {
        code: 'statement_failed',
        message: 'column "totl" does not exist',
        detail: 'SQLSTATE 42703 · Perhaps you meant to reference the column "orders.total".',
        position: 22,
      }),
    },
    at: `/w/c/${EXTRA_CLUSTER}/x/cnpg/clusters/shop/orders/table?db=app&schema=public&table=orders`,
  },
  // A server too old for statements: SQL off, the rows still read.
  'extra-cnpg-sql-off': {
    key: 'cnpg',
    answers: {
      ...CNPG_ANSWERS,
      [`${base('cnpg')}clusters/shop/orders/statement?db=app`]: new ExtraProblem(409, {
        code: 'sql_unavailable',
        message: 'SQL needs PostgreSQL 16 or later.',
      }),
    },
    at: `/w/c/${EXTRA_CLUSTER}/x/cnpg/clusters/shop/orders/table?db=app&schema=public&table=orders`,
  },
  // A cluster whose read failed, said in ordinary words, then with a long address.
  'extra-cnpg-failed': {
    key: 'cnpg',
    answers: { ...CNPG_ANSWERS, [`${base('cnpg')}clusters/shop/orders`]: new ExtraProblem(502, { code: 'read_failed', message: 'The API server did not answer in the time it was given.' }) },
    at: 'x/cnpg/clusters/shop/orders',
  },
  'extra-cnpg-failed-long': {
    key: 'cnpg',
    answers: {
      ...CNPG_ANSWERS,
      [`${base('cnpg')}clusters/shop/orders`]: new ExtraProblem(502, {
        code: 'read_failed',
        message: 'Get "https://a1b2c3d4e5f60718293a4b5c6d7e8f90.clusters.example.com:6443/apis/postgresql.cnpg.io/v1/namespaces/shop/clusters/orders": the connection was reset',
      }),
    },
    at: 'x/cnpg/clusters/shop/orders',
  },
  // A database whose tables all belong to another role: none readable as the one signed in.
  'extra-cnpg-unreadable': {
    key: 'cnpg',
    answers: {
      ...CNPG_ANSWERS,
      [`${base('cnpg')}clusters/shop/orders/tables`]: {
        database: 'app', databases: ['app', 'ledger', 'notes'], role: 'app', verified: true, schemas: ['public'], complete: true, tables: [], unreadable: 16,
      } satisfies Tables,
    },
    at: 'x/cnpg/clusters/shop/orders',
  },
  // The Kafka Explorer: its clusters, one cluster's topics and brokers, one topic.
  'extra-kafka': { key: 'kafka', answers: kafkaAnswers(EXTRA_CLUSTER) },
  'extra-kafka-one': { key: 'kafka', answers: kafkaManyAnswers(EXTRA_CLUSTER, 1) },
  'extra-kafka-two': { key: 'kafka', answers: kafkaManyAnswers(EXTRA_CLUSTER, 2) },
  'extra-kafka-broker-down': { key: 'kafka', answers: kafkaBrokerDownAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events' },
  'extra-kafka-down': { key: 'kafka', answers: kafkaDownAnswers(EXTRA_CLUSTER) },
  'extra-kafka-five': { key: 'kafka', answers: kafkaFiveAnswers(EXTRA_CLUSTER) },
  'extra-kafka-nine': { key: 'kafka', answers: kafkaManyAnswers(EXTRA_CLUSTER, 9) },
  'extra-kafka-forty': { key: 'kafka', answers: kafkaManyAnswers(EXTRA_CLUSTER, 40) },
  'extra-kafka-many': { key: 'kafka', answers: kafkaManyAnswers(EXTRA_CLUSTER, 300) },
  'extra-kafka-warned': { key: 'kafka', answers: kafkaWarnedAnswers(EXTRA_CLUSTER, 9) },
  'extra-kafka-warned-many': { key: 'kafka', answers: kafkaWarnedAnswers(EXTRA_CLUSTER, 40) },
  'extra-kafka-small': { key: 'kafka', answers: kafkaSmallAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events' },
  'extra-kafka-partial': { key: 'kafka', answers: kafkaPartialAnswers(EXTRA_CLUSTER) },
  'extra-kafka-cluster': { key: 'kafka', answers: kafkaAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events' },
  'extra-kafka-cluster-unread': { key: 'kafka', answers: kafkaAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events-archive' },
  'extra-kafka-map': { key: 'kafka', answers: kafkaAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events?as=map' },
  'extra-kafka-small-map': { key: 'kafka', answers: kafkaSmallAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events?as=map' },
  'extra-kafka-large': { key: 'kafka', answers: kafkaLargeAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events' },
  'extra-kafka-large-brokers': { key: 'kafka', answers: kafkaLargeAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events?tab=brokers' },
  'extra-kafka-topics': { key: 'kafka', answers: kafkaAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events?as=list' },
  'extra-kafka-brokers': { key: 'kafka', answers: kafkaAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events?tab=brokers' },
  'extra-kafka-unread': { key: 'kafka', answers: kafkaUnreadAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events?tab=brokers' },
  'extra-kafka-topic': { key: 'kafka', answers: kafkaAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events/topics/invoice.created' },
  'extra-kafka-gone': { key: 'kafka', answers: kafkaGoneAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events?tab=brokers' },
  'extra-kafka-messages': { key: 'kafka', answers: kafkaAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events/topics/invoice.created?tab=messages' },
  'extra-kafka-search': { key: 'kafka', answers: kafkaSearchAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events/topics/invoice.created?tab=messages' },
  'extra-kafka-closed': { key: 'kafka', answers: kafkaClosedAnswers(EXTRA_CLUSTER, (status, body) => new ExtraProblem(status, body)), at: 'x/kafka/clusters/shop/events/topics/invoice.created?tab=messages' },
  'extra-kafka-closed-deployed': { key: 'kafka', answers: kafkaClosedAnswers(EXTRA_CLUSTER, (status, body) => new ExtraProblem(status, body), true), at: 'x/kafka/clusters/shop/events/topics/invoice.created?tab=messages' },
  'extra-kafka-groups': { key: 'kafka', answers: kafkaAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events?tab=groups' },
  'extra-kafka-groups-unread': { key: 'kafka', answers: kafkaGroupsUnreadAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events?tab=groups' },
  'extra-kafka-groups-none': { key: 'kafka', answers: kafkaNoGroupAnswers(EXTRA_CLUSTER, true), at: 'x/kafka/clusters/shop/events?tab=groups' },
  'extra-kafka-groups-hidden': { key: 'kafka', answers: kafkaNoGroupAnswers(EXTRA_CLUSTER, false), at: 'x/kafka/clusters/shop/events?tab=groups' },
  'extra-kafka-topic-groups': { key: 'kafka', answers: kafkaTopicGroupsAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events/topics/invoice.created?tab=groups' },
  'extra-kafka-group': { key: 'kafka', answers: kafkaAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events/group?id=billing-service' },
  'extra-kafka-group-unseen': { key: 'kafka', answers: kafkaGroupsUnreadAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events/group?id=billing-service' },
  'extra-kafka-group-members': { key: 'kafka', answers: kafkaAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events/group?id=billing-service&tab=members' },
  'extra-kafka-user-one': { key: 'kafka', answers: kafkaLockedAnswers(EXTRA_CLUSTER, 1), at: 'x/kafka/clusters/shop/events' },
  'extra-kafka-user-pick': { key: 'kafka', answers: kafkaLockedAnswers(EXTRA_CLUSTER, 3), at: 'x/kafka/clusters/shop/events' },
  'extra-kafka-user-none': { key: 'kafka', answers: kafkaLockedAnswers(EXTRA_CLUSTER, 0), at: 'x/kafka/clusters/shop/events' },
  'extra-kafka-topics-hidden': { key: 'kafka', answers: kafkaTopicsHiddenAnswers(EXTRA_CLUSTER, 2), at: 'x/kafka/clusters/shop/events?as=list' },
  'extra-kafka-topics-unseen': { key: 'kafka', answers: kafkaTopicsHiddenAnswers(EXTRA_CLUSTER, 0), at: 'x/kafka/clusters/shop/events' },
  'extra-kafka-brokers-hidden': { key: 'kafka', answers: kafkaTopicsHiddenAnswers(EXTRA_CLUSTER, 2), at: 'x/kafka/clusters/shop/events?tab=brokers' },
  'extra-kafka-user-refused': { key: 'kafka', answers: kafkaSecretRefusedAnswers(EXTRA_CLUSTER, (status, body) => new ExtraProblem(status, body)), at: 'x/kafka/clusters/shop/events?user=nightly-export' },
  'extra-kafka-acls': { key: 'kafka', answers: kafkaAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events?tab=acls' },
  'extra-kafka-acls-cut': { key: 'kafka', answers: kafkaAclsCutAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events?tab=acls' },
  'extra-kafka-acls-none': { key: 'kafka', answers: kafkaNoAclAnswers(EXTRA_CLUSTER, true), at: 'x/kafka/clusters/shop/events?tab=acls' },
  'extra-kafka-acls-off': { key: 'kafka', answers: kafkaNoAclAnswers(EXTRA_CLUSTER, false), at: 'x/kafka/clusters/shop/events?tab=acls' },
  'extra-kafka-acls-refused': { key: 'kafka', answers: kafkaAclsRefusedAnswers(EXTRA_CLUSTER, (status, body) => new ExtraProblem(status, body)), at: 'x/kafka/clusters/shop/events?tab=acls' },
  'extra-kafka-config': { key: 'kafka', answers: kafkaAnswers(EXTRA_CLUSTER), at: 'x/kafka/clusters/shop/events/topics/invoice.created?tab=config' },
  'extra-cnpg-tab': { key: 'cnpg', answers: CNPG_ANSWERS, tab: { kind: 'pods', namespace: 'shop', name: 'orders-2' } },
  'extra-certmanager': { key: 'certmanager', answers: { [base('certmanager')]: CERTMANAGER_OVERVIEW } },
  // A person holding `use` and nothing on cert-manager.io: before (a 200 with nothing in it) and after (a refusal).
  'extra-certmanager-nobody-before': { key: 'certmanager', answers: { [base('certmanager')]: CERTMANAGER_NOBODY_BEFORE } },
  'extra-certmanager-refused': {
    key: 'certmanager',
    answers: {
      [base('certmanager')]: new ExtraProblem(403, {
        code: 'list_forbidden',
        message: "The cluster says you may not list cert-manager's Certificates here, so what expires is not shown.",
      }),
    },
  },
  // A person with `view` in one namespace: the broken Issuers tile before and after.
  'extra-certmanager-issuers-before': { key: 'certmanager', at: 'x/certmanager?show=issuers', answers: { [base('certmanager')]: CERTMANAGER_ISSUERS_BEFORE } },
  'extra-certmanager-issuers-after': { key: 'certmanager', at: 'x/certmanager?show=issuers', answers: { [base('certmanager')]: CERTMANAGER_ISSUERS_AFTER } },
  // Not a page: the Certificate tab of an Ingress serving two certificates, with their issuance chains.
  'extra-certmanager-tab': {
    key: 'certmanager',
    answers: { [`${base('certmanager')}objects/ingresses/shop/front`]: CERTMANAGER_TAB },
    tab: { key: 'ingress', kind: 'ingresses', namespace: 'shop', name: 'front' },
  },
  'extra-storage': { key: 'storage', answers: { [base('storage')]: STORAGE_OVERVIEW } },
  'extra-storage-volumes': { key: 'storage', at: 'x/storage?show=volumes', answers: { [base('storage')]: STORAGE_OVERVIEW } },
  'extra-storage-classes': { key: 'storage', at: 'x/storage?show=classes', answers: { [base('storage')]: STORAGE_OVERVIEW } },
  'extra-storage-orphans': { key: 'storage', at: 'x/storage?show=orphans', answers: { [base('storage')]: STORAGE_OVERVIEW } },
  // No snapshot kinds installed, and no kubelet readable: two absences, said apart.
  'extra-storage-bare': { key: 'storage', answers: { [base('storage')]: STORAGE_BARE } },
  // Not pages: the Storage tab of a claim, and of the pod that mounts it.
  'extra-storage-claim-tab': {
    key: 'storage',
    answers: { [`${base('storage')}claim/shop/data-orders-db-0`]: STORAGE_CLAIM },
    tab: { key: 'claim', kind: 'persistentvolumeclaims', namespace: 'shop', name: 'data-orders-db-0' },
  },
  'extra-storage-pod-tab': {
    key: 'storage',
    answers: { [`${base('storage')}pod/shop/orders-db-0`]: STORAGE_POD },
    tab: { key: 'pod', kind: 'pods', namespace: 'shop', name: 'orders-db-0' },
  },
  'extra-security': { key: 'security', answers: SECURITY_ANSWERS },
  'extra-security-workload': { key: 'security', answers: SECURITY_ANSWERS, at: 'x/security/shop/Deployment/checkout-api' },
  'extra-security-sbom': { key: 'security', answers: SECURITY_ANSWERS, at: 'x/security/shop/Deployment/checkout-api?tab=sbom' },
  ...Object.fromEntries(
    ['policies', 'config', 'secrets'].map((tab) => [`extra-security-${tab}-tab`, { key: 'security', answers: SECURITY_JUDGED_ANSWERS, at: `x/security/shop/Deployment/checkout-api?tab=${tab}` }]),
  ),
  'extra-security-many': { key: 'security', answers: SECURITY_MANY_ANSWERS },
  'extra-security-policies-many': { key: 'security', answers: SECURITY_MANY_ANSWERS, at: 'x/security?view=policies' },
  // The same views with large figures and long names.
  ...Object.fromEntries(
    Object.entries({ '': '', '-rbac': '?view=rbac', '-policies': '?view=policies', '-policy': '?view=policies&policy=kyverno%2Frequire-run-as-nonroot', '-compliance': '?view=compliance&cf=all', '-sbom': '/shop/Deployment/checkout-api?tab=sbom', '-workload': '/shop/Deployment/checkout-api', '-policies-tab': '/shop/Deployment/checkout-api?tab=policies', '-secrets-tab': '/shop/Deployment/checkout-api?tab=secrets' }).map(([view, at]) => [
      `extra-security-large${view}`,
      { key: 'security', answers: SECURITY_LARGE_ANSWERS, at: `x/security${at}` },
    ]),
  ),
  // The same views with names that just fit a line, a pair that shares one, the names people have, then the longest a cluster takes.
  ...Object.fromEntries(
    Object.entries({ held: HELD_NAMES, paired: PAIRED_NAMES, names: USUAL_NAMES, longest: LONGEST_NAMES }).flatMap(([label, to]) =>
      Object.entries({ cluster: '', rbac: '?view=rbac', policies: '?view=policies', policy: '?view=policies&policy=kyverno%2Frequire-run-as-nonroot', workload: '/shop/Deployment/checkout-api', sbom: '/shop/Deployment/checkout-api?tab=sbom' }).map(([view, at]) => [
        `extra-security-${label}-${view}`,
        { key: 'security', answers: securityNamed(to), at: `x/security${at}` },
      ]),
    ),
  ),
  'extra-security-rbac': { key: 'security', answers: SECURITY_ANSWERS, at: 'x/security?view=rbac' },
  'extra-security-policies': { key: 'security', answers: SECURITY_ANSWERS, at: 'x/security?view=policies' },
  'extra-security-policy': { key: 'security', answers: SECURITY_ANSWERS, at: 'x/security?view=policies&policy=kyverno%2Frequire-run-as-nonroot' },
  'extra-security-compliance': { key: 'security', answers: SECURITY_ANSWERS, at: 'x/security?view=compliance' },
  // The page without trivy-operator, where Install opens the console's plan.
  'extra-security-install': { key: 'security', answers: SECURITY_INSTALL_ANSWERS },
  // Not pages: the Security tab of a Deployment, and the tile on its Details.
  'extra-security-tab': {
    key: 'security',
    answers: SECURITY_PANEL_ANSWERS,
    tab: { key: 'cves', kind: 'deployments', namespace: 'shop', name: 'checkout-api' },
  },
  'extra-security-tile': {
    key: 'security',
    answers: SECURITY_PANEL_ANSWERS,
    shortcut: { kind: 'deployments', namespace: 'shop', name: 'checkout-api' },
  },
} as const;
