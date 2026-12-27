import type { Answer, Cause, Change, Line, ObjectGroup, Section } from '../app/extras/events/data';
import type { Answer as ApiAnswer } from './answer';

/**
 * Event Intelligence's fake cluster, for its preview pictures
 * (`extras.fixture.ts` names the scenes): an hour of Events on a shop cluster
 * after a rollout, a ConfigMap edit, a scaling and a node that came and went.
 * Every name is invented.
 */

const NOW = Date.now();
const MIN = 60_000;
const at = (minutesAgo: number): string => new Date(NOW - minutesAgo * MIN).toISOString();
const base = (cluster: string) => `/x/${cluster}/events/`;
const READ: Section = { state: 'read', complete: true };

const CHANGES: Change[] = [
  { id: 'rollout/shop/checkout-api/7', kind: 'rollout', objectKind: 'Deployment', namespace: 'shop', name: 'checkout-api', time: at(14), revision: 7, imagesBefore: ['shop/checkout-api:2.13.2'], imagesAfter: ['shop/checkout-api:2.14.0'], referenced: true },
  { id: 'config/shop/checkout-config/0', kind: 'config', objectKind: 'ConfigMap', namespace: 'shop', name: 'checkout-config', time: at(22), manager: 'kubectl-edit', referenced: true },
  { id: 'scaling/payments/payments-worker/0', kind: 'scaling', objectKind: 'HorizontalPodAutoscaler', namespace: 'payments', name: 'payments-worker', time: at(31), detail: 'New size: 8; reason: cpu resource utilization above target', referenced: true },
  { id: 'node-added//node-4/0', kind: 'node-added', objectKind: 'Node', name: 'node-4', time: at(41), referenced: true },
  { id: 'rollback/shop/web/3', kind: 'rollback', objectKind: 'Deployment', namespace: 'shop', name: 'web', time: at(50), revision: 3, referenced: true },
  { id: 'node-notready//node-2/0', kind: 'node-notready', objectKind: 'Node', name: 'node-2', time: at(8), referenced: true },
  { id: 'rollout/shop/StatefulSet/cart-db/4', kind: 'rollout', objectKind: 'StatefulSet', namespace: 'shop', name: 'cart-db', time: at(36), revision: 4, imagesBefore: ['postgres:16.3'], imagesAfter: ['postgres:16.4'], referenced: true },
  { id: 'rollout/monitoring/DaemonSet/node-exporter/12', kind: 'rollout', objectKind: 'DaemonSet', namespace: 'monitoring', name: 'node-exporter', time: at(46), revision: 12, imagesBefore: ['prom/node-exporter:1.8.1'], imagesAfter: ['prom/node-exporter:1.8.2'], referenced: true },
  { id: 'edit/payments/NetworkPolicy/payments-egress/0', kind: 'edit', objectKind: 'NetworkPolicy', namespace: 'payments', name: 'payments-egress', time: at(26), manager: 'kubectl-edit', targets: ['Deployment/payments-worker'], targetCount: 1, referenced: true },
  { id: 'edit/shop/HorizontalPodAutoscaler/checkout-api/0', kind: 'edit', objectKind: 'HorizontalPodAutoscaler', namespace: 'shop', name: 'checkout-api', time: at(18), manager: 'argocd-controller', targets: ['Deployment/checkout-api'], targetCount: 1, referenced: true },
  { id: 'edit/shop/Ingress/storefront/0', kind: 'edit', objectKind: 'Ingress', namespace: 'shop', name: 'storefront', time: at(54), manager: 'argocd-controller', targets: ['Deployment/web', 'Deployment/checkout-api'], targetCount: 2, referenced: true },
  { id: 'edit/shop/Service/legacy-gateway/0', kind: 'edit', objectKind: 'Service', namespace: 'shop', name: 'legacy-gateway', time: at(5), manager: 'helm', targetsPartial: true, referenced: true },
];

function groups(kind: string, namespace: string, prefix: string, n: number, per: number, firstAgo: number, lastAgo: number, message: string, over: Partial<ObjectGroup> = {}): ObjectGroup[] {
  return Array.from({ length: n }, (_, i) => ({
    kind,
    namespace,
    name: `${prefix}${kind === 'Pod' ? `-${String(7000 + i * 13)}-${String.fromCharCode(97 + (i % 26))}x${String(i % 9)}k` : ''}`,
    count: per + ((i * 7) % Math.max(1, per)),
    firstSeen: at(firstAgo - (i % 5)),
    lastSeen: at(lastAgo + (i % 3)),
    message,
    ...over,
  }));
}

function cause(reason: string, type: string, message: string, gs: ObjectGroup[], extra: Partial<Cause> = {}): Cause {
  const count = gs.reduce((s, g) => s + g.count, 0);
  const objects = new Set(gs.map((g) => `${g.kind}/${g.namespace}/${g.name}`)).size;
  return {
    reason,
    message,
    type,
    count,
    objects,
    kinds: [...new Set(gs.map((g) => g.kind))].sort(),
    firstSeen: gs.map((g) => g.firstSeen).sort()[0] ?? at(60),
    lastSeen: gs.map((g) => g.lastSeen).sort().at(-1) ?? at(0),
    examples: [gs[0]?.message ?? ''],
    groups: gs,
    ...extra,
  };
}

const BACKOFF = 'Back-off restarting failed container app in pod checkout-api-*(*)';
const CAUSES: Cause[] = [
  cause('BackOff', 'Warning', BACKOFF, groups('Pod', 'shop', 'checkout-api', 8, 24, 13, 1, BACKOFF, { workloadKind: 'Deployment', workloadName: 'checkout-api', node: 'node-3', since: 'rollout/shop/checkout-api/7' }), { since: 'rollout/shop/checkout-api/7' }),
  cause('FailedScheduling', 'Warning', '0/4 nodes are available: * Insufficient cpu.', groups('Pod', 'payments', 'payments-worker', 5, 9, 30, 12, '0/3 nodes are available: 3 Insufficient cpu.', { workloadKind: 'Deployment', workloadName: 'payments-worker', since: 'scaling/payments/payments-worker/0' }), { since: 'scaling/payments/payments-worker/0' }),
  cause('OOMKilling', 'Warning', 'Memory cgroup out of memory: Killed process * (app)', groups('Pod', 'shop', 'checkout-api', 3, 3, 12, 4, 'Memory cgroup out of memory: Killed process 4121 (app)', { workloadKind: 'Deployment', workloadName: 'checkout-api', node: 'node-3', since: 'rollout/shop/checkout-api/7' }).map((g, i) => ({ ...g, name: `checkout-api-6f9c-q${String(i)}z` })), { since: 'rollout/shop/checkout-api/7' }),
  cause('Unhealthy', 'Warning', 'Readiness probe failed: HTTP probe failed with statuscode: *', groups('Pod', 'shop', 'checkout-api', 6, 12, 14, 2, 'Readiness probe failed: HTTP probe failed with statuscode: 503', { workloadKind: 'Deployment', workloadName: 'checkout-api', since: 'config/shop/checkout-config/0' }).map((g, i) => ({ ...g, name: `checkout-api-6f9c-r${String(i)}w` })), { since: 'config/shop/checkout-config/0' }),
  cause('NodeNotReady', 'Warning', 'Node node-2 status is now: NodeNotReady', [{ kind: 'Node', namespace: '', name: 'node-2', count: 1, firstSeen: at(8), lastSeen: at(8), message: 'Node node-2 status is now: NodeNotReady', since: 'node-notready//node-2/0' }], { since: 'node-notready//node-2/0' }),
  cause('FailedMount', 'Warning', 'MountVolume.SetUp failed for volume "config" : configmap "*" not found', groups('Pod', 'shop', 'web', 2, 4, 52, 49, 'MountVolume.SetUp failed for volume "config" : configmap "web-config" not found', { workloadKind: 'Deployment', workloadName: 'web', since: 'rollback/shop/web/3' }), { since: 'rollback/shop/web/3' }),
  cause('Unhealthy', 'Warning', 'Startup probe failed: dial tcp *:5432: connect: connection refused', groups('Pod', 'shop', 'cart-db', 2, 7, 34, 29, 'Startup probe failed: dial tcp 10.42.1.17:5432: connect: connection refused', { workloadKind: 'StatefulSet', workloadName: 'cart-db', node: 'node-1', since: 'rollout/shop/StatefulSet/cart-db/4' }).map((g, i) => ({ ...g, name: `cart-db-${String(i)}` })), { since: 'rollout/shop/StatefulSet/cart-db/4' }),
  cause('Unhealthy', 'Warning', 'Liveness probe failed: Get "http://*:8080/healthz": dial tcp *:8080: i/o timeout', groups('Pod', 'payments', 'payments-worker', 4, 6, 24, 9, 'Liveness probe failed: Get "http://10.42.2.31:8080/healthz": dial tcp 10.42.2.31:8080: i/o timeout', { workloadKind: 'Deployment', workloadName: 'payments-worker', since: 'edit/payments/NetworkPolicy/payments-egress/0' }).map((g, i) => ({ ...g, name: `payments-worker-5b7d-l${String(i)}v` })), { since: 'edit/payments/NetworkPolicy/payments-egress/0' }),
  cause('Pulled', 'Normal', 'Successfully pulled image "shop/checkout-api:*" in *', groups('Pod', 'shop', 'checkout-api', 8, 1, 14, 12, 'Successfully pulled image "shop/checkout-api:2.14.0" in 1.2s', { workloadKind: 'Deployment', workloadName: 'checkout-api' })),
  cause('Scheduled', 'Normal', 'Successfully assigned */* to *', groups('Pod', 'payments', 'payments-worker', 3, 1, 28, 27, 'Successfully assigned payments/payments-worker to node-4', { workloadKind: 'Deployment', workloadName: 'payments-worker' })),
];

const sum = (reason: string) => CAUSES.filter((c) => c.reason === reason).reduce((n, c) => n + c.count, 0);
const warnings = CAUSES.filter((c) => c.type === 'Warning').reduce((n, c) => n + c.count, 0);
const touched = new Set(CAUSES.filter((c) => c.type === 'Warning').flatMap((c) => c.groups.map((g) => `${g.kind}/${g.namespace}/${g.name}`))).size;

export const EVENTS_PAGE: Answer = {
  cluster: 'production',
  namespace: '',
  window: '1h',
  since: at(60),
  generatedAt: new Date(NOW).toISOString(),
  tiles: {
    warnings: { count: warnings, state: 'read' },
    crashLoop: { count: 8, state: 'read' },
    oomKilled: { count: 3, state: 'read' },
    failedScheduling: { count: sum('FailedScheduling'), state: 'read' },
    objectsTouched: { count: touched, state: 'read' },
  },
  causes: CAUSES,
  changes: CHANGES,
  pods: [
    ...CAUSES[0]!.groups.map((g) => ({ namespace: g.namespace, name: g.name, crashLoop: true, oomKilled: false, workloadKind: 'Deployment', workloadName: 'checkout-api' })),
    ...CAUSES[2]!.groups.map((g) => ({ namespace: g.namespace, name: g.name, crashLoop: false, oomKilled: true, workloadKind: 'Deployment', workloadName: 'checkout-api' })),
  ],
  sources: { events: READ, replicasets: READ, controllerrevisions: READ, pods: READ, configmaps: READ, nodes: READ },
  truncated: false,
  complete: true,
};

/** The page read for the shop namespace alone: its causes, and its own figures. */
export const EVENTS_SHOP: Answer = (() => {
  const causes = CAUSES.filter((c) => c.groups.some((g) => g.namespace === 'shop')).map((c) =>
    cause(c.reason, c.type, c.message, c.groups.filter((g) => g.namespace === 'shop'), c.since === undefined ? {} : { since: c.since }),
  );
  const shopPods = EVENTS_PAGE.pods.filter((p) => p.namespace === 'shop');
  return {
    ...EVENTS_PAGE,
    namespace: 'shop',
    causes,
    pods: shopPods,
    tiles: {
      warnings: { count: causes.filter((c) => c.type === 'Warning').reduce((n, c) => n + c.count, 0), state: 'read' },
      crashLoop: { count: shopPods.filter((p) => p.crashLoop).length, state: 'read' },
      oomKilled: { count: shopPods.filter((p) => p.oomKilled).length, state: 'read' },
      failedScheduling: { count: 0, state: 'read' },
      objectsTouched: { count: new Set(causes.filter((c) => c.type === 'Warning').flatMap((c) => c.groups.map((g) => `${g.kind}/${g.namespace}/${g.name}`))).size, state: 'read' },
    },
  };
})();

/** The Deployment's own view: what its pods and its changes say, and no more. */
export const EVENTS_CHECKOUT: Answer = (() => {
  const keep = (c: Cause) => c.groups.some((g) => g.workloadName === 'checkout-api');
  const causes = CAUSES.filter(keep).map((c) => cause(c.reason, c.type, c.message, c.groups.filter((g) => g.workloadName === 'checkout-api'), c.since === undefined ? {} : { since: c.since }));
  const wanted = new Set(['rollout/shop/checkout-api/7', 'config/shop/checkout-config/0', 'node-notready//node-2/0']);
  return {
    ...EVENTS_PAGE,
    namespace: 'shop',
    object: { kind: 'Deployment', namespace: 'shop', name: 'checkout-api' },
    causes,
    changes: CHANGES.filter((c) => wanted.has(c.id)),
    tiles: { ...EVENTS_PAGE.tiles, warnings: { count: causes.filter((c) => c.type === 'Warning').reduce((n, c) => n + c.count, 0), state: 'read' } },
  };
})();

export const EVENTS_CHECKOUT_LINE: Line = {
  kind: 'Deployment',
  namespace: 'shop',
  name: 'checkout-api',
  warnings: EVENTS_CHECKOUT.tiles.warnings.count,
  lastChange: CHANGES[0]!,
  lastChangeAgeSeconds: 14 * 60,
  generatedAt: EVENTS_PAGE.generatedAt,
  sources: { events: READ, replicasets: READ, controllerrevisions: READ, pods: READ, configmaps: READ, nodes: READ },
  complete: true,
};

/** The answers of the page, by path and query, for a cluster. */
export const EVENTS_ANSWERS = (cluster: string): Readonly<Record<string, unknown>> => ({
  [`${base(cluster)}?window=1h`]: EVENTS_PAGE,
  [`${base(cluster)}?window=15m`]: EVENTS_PAGE,
  [`${base(cluster)}?window=3h`]: EVENTS_PAGE,
  [`${base(cluster)}?window=1h&namespace=shop`]: EVENTS_SHOP,
  [`${base(cluster)}object/deployments/shop/checkout-api?window=1h`]: EVENTS_CHECKOUT,
  [`${base(cluster)}line/deployments/shop/checkout-api`]: EVENTS_CHECKOUT_LINE,
});

/**
 * The page where its reads did not all come back whole, as the route answers:
 * the Events refused or failed end the request, so the page has no figure at
 * all; the pods refused leave two figures unread; `partial` is a person who may
 * list in some namespaces only; `nothing` a cluster where nothing happened yet.
 */
export function eventsOddAnswers(cluster: string, how: 'refused' | 'failed' | 'pods' | 'partial' | 'nothing', problem: (status: number, body: { code: string; message: string }) => unknown): Readonly<Record<string, unknown>> {
  const none = { count: 0, state: 'read' } as const;
  const denied = { count: 0, state: 'denied' } as const;
  const empty = { warnings: none, crashLoop: none, oomKilled: none, failedScheduling: none, objectsTouched: none };
  const { sources } = EVENTS_PAGE;
  const part: Section = { state: 'read', complete: false, note: 'You may not list events in every namespace, so this holds only the namespaces where you may.' };
  const first = CAUSES[0]!;
  const page: unknown =
    how === 'refused'
      ? problem(403, { code: 'list_forbidden', message: 'The cluster says you may not list events here, so none can be shown.' })
      : how === 'failed'
        ? problem(502, { code: 'list_failed', message: "This cluster's events could not be listed, so nothing about them can be said." })
        : how === 'pods'
          ? ({ ...EVENTS_PAGE, pods: [], tiles: { ...EVENTS_PAGE.tiles, crashLoop: denied, oomKilled: denied }, sources: { ...sources, pods: { state: 'denied', complete: false, note: 'The cluster says you may not make this read.' } }, complete: false } satisfies Answer)
          : how === 'partial'
            ? ({ ...EVENTS_PAGE, causes: [first], tiles: { ...empty, warnings: { count: first.count, state: 'read' }, crashLoop: { count: first.groups.length, state: 'read' }, objectsTouched: { count: first.groups.length, state: 'read' } }, sources: { ...sources, events: part, pods: part }, complete: false } satisfies Answer)
            : ({ ...EVENTS_PAGE, causes: [], changes: [], pods: [], tiles: empty, complete: true } satisfies Answer);
  return Object.fromEntries(Object.keys(EVENTS_ANSWERS(cluster)).filter((at) => at.includes('?window=') && !at.includes('object/')).map((at) => [at, page]));
}

/** The crash-looping pod the Activity tab is drawn for. */
export const ACTIVITY_POD = { namespace: 'shop', name: 'checkout-api-6f9c-q0z' };

/** Its address: the Activity tab of the pod, in the panel's page. */
export const activityPath = (cluster: string): string => `/c/${cluster}/pods/${ACTIVITY_POD.namespace}/${ACTIVITY_POD.name}?tab=activity`;

/**
 * What the console reads for that pod beside the extra's own answers: its
 * payload with the events it carries and the Events and Changes tabs it
 * declares, and its changes. `base` is the console's session, clusters and menu.
 */
export function activityAnswers(cluster: string, base: Readonly<Record<string, unknown>>): Readonly<Record<string, unknown>> {
  const ev = (reason: string, message: string, type: string, count: number, last: number) => ({
    type,
    reason,
    message,
    count,
    first: at(last + 12),
    last: at(last),
  });
  return {
    ...base,
    [`/api/c/${cluster}/r/pods/${ACTIVITY_POD.namespace}/${ACTIVITY_POD.name}`]: {
      state: 'ok',
      data: {
        kind: 'pods',
        namespace: ACTIVITY_POD.namespace,
        name: ACTIVITY_POD.name,
        title: 'Pod',
        tabs: [
          { key: 'events', label: 'Events', lazy: false },
          { key: 'changes', label: 'Changes', lazy: true },
          { key: 'manifest', label: 'Manifest', lazy: true },
        ],
        sections: [],
        events: [
          ev('BackOff', 'Back-off restarting failed container app in pod checkout-api-6f9c-q0z', 'Warning', 24, 1),
          ev('Unhealthy', 'Readiness probe failed: HTTP probe failed with statuscode: 503', 'Warning', 12, 3),
          ev('Pulled', 'Successfully pulled image "shop/checkout-api:2.14.0" in 1.2s', 'Normal', 1, 13),
          ev('Scheduled', 'Successfully assigned shop/checkout-api-6f9c-q0z to node-3', 'Normal', 1, 14),
        ],
        eventsNote: '',
      },
    } satisfies ApiAnswer<'/api/c/{cluster}/r/{kind}/{namespace}/{name}'>,
    [`/api/c/${cluster}/changes`]: {
      state: 'ok',
      data: { entries: [{ at: at(22), summary: 'kubectl-edit Update' }] },
    } satisfies ApiAnswer<'/api/c/{cluster}/changes'>,
  };
}

/** The extra's answer for that pod: its own events and the changes before them. */
export const ACTIVITY_EXTRA = (cluster: string): Readonly<Record<string, unknown>> => ({
  [`${base(cluster)}object/pods/${ACTIVITY_POD.namespace}/${ACTIVITY_POD.name}?window=1h`]: {
    ...EVENTS_CHECKOUT,
    object: { kind: 'Pod', namespace: ACTIVITY_POD.namespace, name: ACTIVITY_POD.name },
  } satisfies Answer,
});

/** The extra's answer for that pod when nothing happened to it: no cause, no change. */
export const ACTIVITY_QUIET = (cluster: string): Readonly<Record<string, unknown>> => ({
  [`${base(cluster)}object/pods/${ACTIVITY_POD.namespace}/${ACTIVITY_POD.name}?window=1h`]: {
    ...EVENTS_CHECKOUT,
    object: { kind: 'Pod', namespace: ACTIVITY_POD.namespace, name: ACTIVITY_POD.name },
    causes: [],
    changes: [],
    tiles: { ...EVENTS_CHECKOUT.tiles, warnings: { count: 0, state: 'read' } },
  } satisfies Answer,
});

/**
 * The same hour with names as long as Kubernetes lets them be: a 63-character
 * namespace and workloads whose pods' names run past a hundred characters. The
 * page must keep its columns and draw no sideways scroll; the whole name is
 * on hover.
 */
const LONG: readonly (readonly [string, string])[] = [
  ['checkout-api', 'checkout-api-settlement-reconciliation-orchestrator-eu-west-1-blue'],
  ['payments-worker', 'payments-worker-ledger-synchronisation-batch-processor-canary-v2'],
  ['"shop"', '"team-shop-checkout-production-eu-west-1-primary-cluster-tenant-a"'],
  ['/shop/', '/team-shop-checkout-production-eu-west-1-primary-cluster-tenant-a/'],
  ['"payments"', '"team-payments-settlement-production-eu-west-1-primary-tenant-b"'],
  ['/payments/', '/team-payments-settlement-production-eu-west-1-primary-tenant-b/'],
];
const lengthen = <T>(value: T): T => {
  let text = JSON.stringify(value);
  for (const [from, to] of LONG) text = text.split(from).join(to);
  return JSON.parse(text) as T;
};
/**
 * Every pod named as a ReplicaSet names it, `<workload>-<rs hash>-<pod hash>`:
 * the end that tells two pods of one workload apart is what a cut in the
 * middle must keep, at every width.
 */
const RS_HASH: Record<string, string> = {};
const hashed = (page: Answer): Answer => {
  const renamed = new Map<string, string>();
  let n = 0;
  for (const cause of page.causes) {
    for (const group of cause.groups) {
      if (group.kind !== 'Pod' || group.workloadName === undefined || renamed.has(group.name)) continue;
      const rs = (RS_HASH[group.workloadName] ??= ['7f9c6d8b5', '5d8c7b9f6', '6b7f8d9c4'][Object.keys(RS_HASH).length % 3] ?? '7f9c6d8b5');
      renamed.set(group.name, `${group.workloadName}-${rs}-${(n * 7919 + 12345).toString(36).slice(-5).padStart(5, 'x')}`);
      n += 1;
    }
  }
  let text = JSON.stringify(page);
  // Longest first, so a name that prefixes another is not replaced inside it.
  for (const [from, to] of [...renamed].sort((a, b) => b[0].length - a[0].length)) {
    text = text.split(`"${from}"`).join(`"${to}"`);
  }
  return JSON.parse(text) as Answer;
};
/**
 * A pod whose workload was not resolved is its own lane, named by the pod:
 * the one lane whose name ends in a ReplicaSet and pod hash, which the lane's
 * cut must keep as the object rows do.
 */
const BARE_POD = 'ledger-replay-standalone-reconciliation-runner-6b7f8d9c4-z7k2m';
const withBarePod = (page: Answer): Answer => ({
  ...page,
  causes: page.causes.map((cause, i) => {
    const model = cause.groups[0];
    if (i !== 0 || model === undefined) return cause;
    const bare: ObjectGroup = { ...model, name: BARE_POD, count: 9 };
    delete bare.workloadKind;
    delete bare.workloadName;
    return { ...cause, count: cause.count + bare.count, objects: cause.objects + 1, groups: [...cause.groups, bare] };
  }),
});
/**
 * Two cluster-scoped objects with dotted names, each its own lane: API
 * services whose first DNS label is the same version. A dotted name is cut at
 * its end, its start kept (`headOf`), and the start kept must tell the two
 * apart (#210). The `v1alpha1` pair's second labels are long enough to be
 * cut themselves on a narrow lane.
 */
const API_SERVICES = ['v1beta1.custom.metrics.k8s.io', 'v1beta1.external.metrics.k8s.io', 'v1alpha1.clusterwide.policy.example.io', 'v1alpha1.namespaced.policy.example.io'];
const DISCOVERY = 'failing or missing response from https://10.96.14.2:443/apis/*: context deadline exceeded';
const withApiServices = (page: Answer): Answer => ({
  ...page,
  causes: [
    ...page.causes,
    cause(
      'FailedDiscoveryCheck',
      'Warning',
      DISCOVERY,
      API_SERVICES.map((name, i) => ({ kind: 'APIService', namespace: '', name, count: 2 + i, firstSeen: at(20 + i), lastSeen: at(3 + i), message: DISCOVERY.replace('*', `${name.slice(name.indexOf('.') + 1)}/${name.slice(0, name.indexOf('.'))}`) })),
    ),
  ],
});
export const EVENTS_LONG_PAGE: Answer = withApiServices(withBarePod(hashed(lengthen(EVENTS_PAGE))));

/**
 * Causes whose reason is long, with and without a change before them, read from the
 * review of #584: metrics-server down under three autoscalers, and three
 * claims a provisioner refuses, each × 277 over 14 minutes. And one reason
 * longer than any line of a phone, which has to be cut, and a custom kind whose
 * summary is.
 */
const objectsOf = (kind: string, names: string[], namespace: string, message: string): ObjectGroup[] =>
  names.map((name, i) => ({ kind, namespace, name, count: [92, 92, 93][i] ?? 1, firstSeen: at(40), lastSeen: at(14), message }));
const METRIC = 'failed to get cpu utilization: unable to get metrics for resource cpu: no metrics returned from resource metrics API';
const PROVISION = 'failed to provision volume with StorageClass "fast": rpc error: code = ResourceExhausted';
const SANDBOX = 'Failed to create pod sandbox: rpc error: code = Unknown desc = failed to set up sandbox container network';
export const EVENTS_REASONS_PAGE: Answer = {
  ...EVENTS_PAGE,
  causes: [
    cause('FailedGetResourceMetric', 'Warning', METRIC, objectsOf('HorizontalPodAutoscaler', ['checkout-api', 'payments-worker', 'web'], 'shop', METRIC)),
    cause('ProvisioningFailed', 'Warning', PROVISION, objectsOf('PersistentVolumeClaim', ['data-ledger-0', 'data-ledger-1', 'data-ledger-2'], 'payments', PROVISION)),
    cause('FailedAttachVolumeBecauseTheMultiAttachLimitWasReached', 'Warning', 'Multi-Attach error for volume "pvc-1"', objectsOf('Pod', ['ledger-0'], 'payments', 'Multi-Attach error for volume "pvc-1"')),
    // A custom resource's kind can be as long: the summary, not the reason, is then the wide part.
    cause('ReconcileError', 'Warning', 'conflict on apply', objectsOf('ClusterServiceVersionDeploymentRolloutConfiguration', ['a', 'b'], 'ops', 'conflict on apply')),
    // And two with a change before them, one of them over a custom kind as long.
    cause(
      'FailedCreatePodSandBox',
      'Warning',
      SANDBOX,
      Array.from({ length: 9 }, (_, i) => ({ kind: 'Pod', namespace: 'shop', name: `checkout-api-6f9c-s${String(i)}z`, count: i === 0 ? 37 : 30, firstSeen: at(13), lastSeen: at(2), message: SANDBOX })),
      { since: 'rollout/shop/checkout-api/7' },
    ),
    cause('ReconcileStalled', 'Warning', 'conflict on apply', objectsOf('ClusterServiceVersionDeploymentRolloutConfiguration', ['a', 'b'], 'shop', 'conflict on apply'), { since: 'rollout/shop/checkout-api/7' }),
  ],
};
export const EVENTS_REASONS_ANSWERS = (cluster: string): Readonly<Record<string, unknown>> => ({
  [`${base(cluster)}?window=1h`]: EVENTS_REASONS_PAGE,
  [`${base(cluster)}?window=15m`]: EVENTS_REASONS_PAGE,
  [`${base(cluster)}?window=3h`]: EVENTS_REASONS_PAGE,
});

/** The page with long names, by path and query, for a cluster. */
export const EVENTS_LONG_ANSWERS = (cluster: string): Readonly<Record<string, unknown>> => ({
  [`${base(cluster)}?window=1h`]: EVENTS_LONG_PAGE,
  [`${base(cluster)}?window=15m`]: EVENTS_LONG_PAGE,
  [`${base(cluster)}?window=3h`]: EVENTS_LONG_PAGE,
});

/* -------------------------------------------------------------------------- */
/* The Events column on the Pods and Deployments lists (pods.fixture's rows)  */
/* -------------------------------------------------------------------------- */

const LEDGER_ROLLOUT: Change = {
  id: 'rollout/payments/ledger-api/14',
  kind: 'rollout',
  objectKind: 'Deployment',
  namespace: 'payments',
  name: 'ledger-api',
  time: at(18),
  revision: 14,
  imagesBefore: ['ghcr.io/example/ledger-api:1.14.1'],
  imagesAfter: ['ghcr.io/example/ledger-api:1.14.2'],
  referenced: false,
};

const STOREFRONT_CONFIG: Change = {
  id: 'config/shop-prod/storefront-config/1',
  kind: 'config',
  objectKind: 'ConfigMap',
  namespace: 'shop-prod',
  name: 'storefront-config',
  time: at(6),
  manager: 'kubectl-edit',
  referenced: true,
};

const entry = (warnings: number, change: Change | null) => ({
  state: 'read' as 'read' | 'unreadable' | 'partial',
  warnings,
  lastChange: change,
  lastChangeAgeSeconds: change === null ? null : Math.round((NOW - Date.parse(change.time)) / 1000),
});

const column = (kind: string, objects: Record<string, ReturnType<typeof entry>>) => ({
  kind,
  generatedAt: new Date(NOW).toISOString(),
  objects,
  sources: { events: READ, replicasets: READ, controllerrevisions: READ, pods: READ, configmaps: READ, nodes: READ },
  truncated: false,
  complete: true,
});

/** `GET /column?kind=` for the Pods and Deployments lists of `pods.fixture.ts`. */
export const EVENTS_COLUMN_ANSWERS = (cluster: string): Readonly<Record<string, unknown>> => ({
  [`${base(cluster)}column?kind=pods`]: column('pods', {
    'observability/prometheus-0': entry(0, null),
    'payments/ledger-api-7d9f8b6c4-x2k9p': entry(12, LEDGER_ROLLOUT),
    'payments/ledger-api-7d9f8b6c4-qw4tz': entry(3, LEDGER_ROLLOUT),
    // A namespace whose Events the person may not list: "?", never a 0.
    'argocd/argocd-application-controller-0': { ...entry(0, null), state: 'unreadable' },
    'shop-prod/storefront-web-6f8d7c9b5-lm2xr': entry(1, STOREFRONT_CONFIG),
  }),
  [`${base(cluster)}column?kind=deployments`]: column('deployments', {
    'payments/ledger-api': entry(17, LEDGER_ROLLOUT),
    'shop-prod/storefront-web': entry(1, STOREFRONT_CONFIG),
  }),
});
