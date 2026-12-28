import { afterEach, describe, expect, it, vi } from 'vitest';

import { extras } from '.';
import { stateOf as argocd, wrongOf, wrongOfFlux } from './argocd/home';
import type { Application } from './argocd/data';
import type { FluxObject } from './argocd/flux';
import { stateOf as certmanager } from './certmanager/home';
import type { Counts, Overview as Certificates } from './certmanager/data';
import { stateOf as cnpg } from './cnpg/home';
import type { Overview as Postgres, Summary as PostgresCluster } from './cnpg/data';
import { stateOf as dns } from './dns/home';
import type { Stats } from './dns/data';
import { stateOf as events } from './events/home';
import type { Answer, SourceState } from './events/data';
import { stateOf as kafka } from './kafka/home';
import type { Overview as Kafka, Summary as KafkaCluster } from './kafka/data';
import { stateOf as kubeadjust } from './kubeadjust/home';
import type { Headline } from './kubeadjust/data';
import { stateOf as kubecron } from './kubecron/home';
import type { BoardAnswer, CronJob } from './kubecron/data';
import { stateOf as netinspect } from './netinspect/home';
import type { Overview as Network } from './netinspect/data';
import { stateOf as redis } from './redis/home';
import type { Inventory } from './redis/data';
import { stateOf as security } from './security/home';
import type { Overview as Security } from './security/data';
import { stateOf as storage } from './storage/home';
import type { Overview as Storage } from './storage/data';

/** Each extra's own state, on the pages of the extras and of the favorites. The
 *  answers hold what the rules read, and no more. */

afterEach(() => vi.unstubAllGlobals());

it('is given by every extra of the menu', () => {
  expect(extras.filter((one) => one.nav.menu !== false && one.home === undefined).map((one) => one.key)).toEqual([]);
  expect(extras.filter((one) => one.nav.menu === false && one.home !== undefined).map((one) => one.key)).toEqual([]);
});

const app = (of: Partial<Application> = {}): Application => ({ namespace: 'argocd', name: 'web', sync: 'Synced', health: 'Healthy', deleting: false, ...of });
const flux = (of: Partial<FluxObject> = {}): FluxObject => ({ kind: 'Kustomization', namespace: 'flux-system', name: 'web', ready: 'True', reconciling: false, stalled: false, suspended: false, deleting: false, ...of });
const engine = (apps: Application[], floor = false) => ({ absent: false, wrong: apps.flatMap(wrongOf), total: apps.length, floor });

describe('Delivery Center', () => {
  it('says the gravest word, and how many have it', () => {
    expect(argocd([engine([app(), app()])])).toEqual({ level: 'ok', text: '2 synced' });
    expect(argocd([engine([app({ sync: 'OutOfSync' }), app({ health: 'Degraded' }), app({ health: 'Degraded' })])])).toEqual({ level: 'bad', text: '2 degraded' });
    expect(argocd([engine([app({ sync: 'OutOfSync' }), app()])])).toEqual({ level: 'warn', text: '1 out of sync' });
    expect(argocd([engine([app({ health: 'Unknown' })])])).toEqual({ level: 'unknown', text: '1 health unknown' });
    expect(argocd([engine([app({ condition: { type: 'ComparisonError', message: 'no', error: true } })])])).toEqual({ level: 'bad', text: '1 comparison error' });
  });
  it('is never fine over a list cut short, and off where no engine is', () => {
    expect(argocd([engine([app()], true)])).toEqual({ level: 'unknown', text: '≥ 1 applications' });
    expect(argocd([{ absent: true, wrong: [], total: 0, floor: false }])).toEqual({ level: 'off', text: 'Not installed' });
  });
  it('judges Flux beside Argo CD', () => {
    expect(argocd([engine([app()]), { absent: false, wrong: wrongOfFlux(flux({ ready: 'False' })), total: 1, floor: false }])).toEqual({ level: 'bad', text: '1 not ready' });
    expect(wrongOfFlux(flux())).toEqual([]);
  });
});

it('Cert Manager says what expires, and what it could not read', () => {
  const of = (counts: Partial<Counts>, more: Partial<Certificates> = {}) =>
    certmanager({
      installed: true,
      complete: true,
      counts: { total: 9, expired: 0, week: 0, month: 0, notReady: 0, renewalOverdue: 0, acmeFailing: 0, issuersBroken: 0, ...counts },
      issuers: { state: 'read', items: [], total: 0 },
      acme: { state: 'read', items: [], inFlight: 0 },
      ...more,
    } as unknown as Certificates);
  expect(of({})).toEqual({ level: 'ok', text: '9 ready' });
  expect(of({ month: 3, expired: 1 })).toEqual({ level: 'bad', text: '1 expired' });
  expect(of({ month: 3 })).toEqual({ level: 'warn', text: '3 < 30 days' });
  expect(of({}, { acme: { state: 'refused', items: [], inFlight: 0 } })).toEqual({ level: 'unknown', text: 'ACME not read' });
  expect(of({}, { complete: false })).toEqual({ level: 'unknown', text: '≥ 9 certificates' });
  expect(of({}, { installed: false })).toEqual({ level: 'off', text: 'Not installed' });
});

it('Postgres says what fails before what is late', () => {
  const one = (of: Record<string, unknown> = {}) => ({ namespace: 'shop', name: 'main', health: 'healthy', archive: { state: 'ok' }, backup: { state: 'ok', late: false }, certs: { state: 'ok' }, ...of }) as unknown as PostgresCluster;
  const of = (clusters: PostgresCluster[], complete = true) => cnpg({ clusters, complete, staleAfterHours: 24, certWarnDays: 14 } as unknown as Postgres);
  expect(of([one(), one()])).toEqual({ level: 'ok', text: '2 healthy' });
  expect(of([one({ backup: { state: 'late', late: true } }), one({ health: 'degraded' })])).toEqual({ level: 'bad', text: '1 degraded' });
  expect(of([one({ backup: { state: 'late', late: true } })])).toEqual({ level: 'warn', text: '1 backup > 1 day' });
  expect(of([one({ health: 'switchover' })])).toEqual({ level: 'busy', text: '1 switchover' });
  expect(of([one()], false)).toEqual({ level: 'unknown', text: '≥ 1 clusters' });
  expect(of([])).toEqual({ text: 'No clusters' });
});

it('Kafka says what is not ready before the warnings', () => {
  const one = (of: Partial<KafkaCluster> = {}) => ({ namespace: 'shop', name: 'bus', health: 'ready', warnings: [], ...of }) as unknown as KafkaCluster;
  const of = (clusters: KafkaCluster[], complete = true) => kafka({ clusters, complete, pools: { state: 'read', complete: true } } as Kafka);
  expect(of([one(), one()])).toEqual({ level: 'ok', text: '2 ready' });
  expect(of([one({ warnings: ['old version'] }), one({ health: 'notReady' })])).toEqual({ level: 'bad', text: '1 not ready' });
  expect(of([one({ warnings: ['old version'] })])).toEqual({ level: 'warn', text: '1 with warnings' });
  expect(of([one({ health: 'paused' })])).toEqual({ level: 'ok', text: '1 cluster' });
  expect(of([one({ health: 'notReady' })], false)).toEqual({ level: 'bad', text: '≥ 1 not ready' });
});

it('Redis says which deployments are down', () => {
  const of = (health: string[], complete = true) => redis({ complete, namespaces: [{ name: 'shop', deployments: health.map((one) => ({ health: one, engine: 'Redis' })) }] } as unknown as Inventory);
  expect(of(['healthy', 'healthy'])).toEqual({ level: 'ok', text: '2 healthy' });
  expect(of(['degraded', 'down'])).toEqual({ level: 'bad', text: '1 down' });
  expect(of(['unknown', 'healthy'])).toEqual({ level: 'unknown', text: '1 not read' });
  expect(of(['healthy'], false)).toEqual({ level: 'unknown', text: '≥ 1 deployments' });
});

it('Storage is fine only once a claim was measured', () => {
  const of = (counts: Record<string, number>, complete = true) =>
    storage({ complete, counts: { claims: 9, volumes: 9, bound: 9, pending: 0, lost: 0, orphans: 0, warn: 0, bad: 0, unread: 0, measured: 9, shared: 0, snapshotted: 0, ...counts }, snapshots: { state: 'absent' } } as unknown as Storage);
  expect(of({})).toEqual({ level: 'ok', text: '9 claims' });
  expect(of({ lost: 1, bad: 2 })).toEqual({ level: 'bad', text: '1 lost' });
  expect(of({ warn: 2 })).toEqual({ level: 'warn', text: '2 ≥ 80 %' });
  expect(of({ measured: 0 })).toEqual({ level: 'unknown', text: 'Fill not read' });
  expect(of({}, false)).toEqual({ level: 'unknown', text: '≥ 9 claims' });
  expect(of({ claims: 0, measured: 0 })).toEqual({ text: 'No claims' });
});

it('KubeCron says what was missed, and nothing of a run in flight', () => {
  const one = (of: Partial<CronJob> = {}): CronJob => ({ namespace: 'shop', name: 'sync', schedule: '* * * * *', suspended: false, verdict: 'ok', activeCount: 0, runs: [], ...of });
  const of = (items: CronJob[], complete = true) => kubecron({ board: { complete }, list: { state: 'ok', items } } as unknown as BoardAnswer);
  expect(of([one({ activeCount: 1 }), one()])).toEqual({ level: 'ok', text: '2 on time' });
  expect(of([one({ activeCount: 2 }), one({ verdict: 'missed' })])).toEqual({ level: 'bad', text: '1 missed' });
  expect(of([one({ activeCount: 2 })])).toEqual({ level: 'warn', text: '1 overlapping' });
  expect(of([one({ verdict: 'suspended', suspended: true }), one()])).toEqual({ level: 'ok', text: '2 CronJobs' });
  expect(of([one()], false)).toEqual({ level: 'unknown', text: '≥ 1 CronJobs' });
});

it('DNS says the figure past its threshold', () => {
  const now = { qps: 120, nxdomain: 0.1, servfail: 0, p50: 0.001, p99: 0.02, cacheHit: 0.9 };
  const of = (more: Partial<Stats> = {}) => dns({ state: 'read', span: '1h', pods: [], upstreams: [], now, ...more });
  expect(of()).toEqual({ level: 'ok', text: '120 QPS' });
  expect(of({ now: { ...now, servfail: 0.02, p99: 2 } })).toEqual({ level: 'bad', text: 'p99 2 s' });
  expect(of({ now: { ...now, servfail: 0.02 } })).toEqual({ level: 'warn', text: 'SERVFAIL 2 %' });
  expect(of({ upstreams: [{ to: '10.0.0.2', qps: 0, errQps: 0, p99: null, healthFailPs: 1, answers: false }] })).toEqual({ level: 'bad', text: '1 upstream not answering' });
  expect(of({ partial: 'one pod left out' })).toEqual({ level: 'unknown', text: '120 QPS' });
  expect(of({ now: { ...now, servfail: null } })).toEqual({ level: 'unknown', text: '120 QPS' });
  expect(of({ state: 'no-prometheus' })).toEqual({ level: 'off', text: 'Prometheus absent' });
  expect(of({ state: 'unreadable' })).toEqual({ level: 'unknown', text: 'Unreadable' });
});

it('Event Intelligence calls no figure fine', () => {
  const of = (counts: Record<string, number>, states: { events?: SourceState; pods?: SourceState; complete?: boolean } = {}) => {
    const { events: e = 'read', pods = 'read', complete = true } = states;
    const tile = (key: string, state: SourceState) => ({ count: counts[key] ?? 0, state });
    return events({
      tiles: { warnings: tile('warnings', e), crashLoop: tile('crashLoop', pods), oomKilled: tile('oomKilled', pods), failedScheduling: tile('failedScheduling', e), objectsTouched: tile('objectsTouched', e) },
      sources: { events: { state: e, complete }, pods: { state: pods, complete: true } } as unknown as Answer['sources'],
    });
  };
  expect(of({})).toEqual({ text: 'No warnings' });
  expect(of({ warnings: 502, crashLoop: 3 })).toEqual({ level: 'bad', text: '3 CrashLoop' });
  expect(of({ warnings: 1 })).toEqual({ level: 'warn', text: '1 warning' });
  expect(of({ warnings: 500 }, { complete: false })).toEqual({ level: 'warn', text: '≥ 500 warnings' });
  expect(of({}, { complete: false })).toEqual({ level: 'unknown', text: 'Partly read' });
  expect(of({}, { events: 'denied' })).toEqual({ level: 'unknown', text: 'Partly read' });
  expect(of({}, { events: 'denied', pods: 'denied' })).toEqual({ level: 'unknown', text: 'Refused' });
});

it('Network Inspector says what is not enforced', () => {
  const of = (summary: Record<string, number>, more: Record<string, unknown> = {}) =>
    netinspect({ cni: { name: 'cilium', enforces: 'yes', detail: '' }, complete: true, unevaluated: [], summary: { policies: 12, idle: 0, ...summary }, ...more } as unknown as Network);
  expect(of({})).toEqual({ level: 'ok', text: '12 policies' });
  expect(of({ idle: 1 })).toEqual({ level: 'warn', text: '1 policy selecting nothing' });
  expect(of({ idle: 1 }, { cni: { name: 'flannel', enforces: 'no', detail: '' } })).toEqual({ level: 'bad', text: 'Not enforced: flannel' });
  expect(of({}, { cni: { name: 'other', enforces: 'unknown', detail: '' } })).toEqual({ level: 'unknown', text: '12 policies' });
  expect(of({}, { complete: false })).toEqual({ level: 'unknown', text: '≥ 12 policies' });
  expect(of({ policies: 0 })).toEqual({ text: 'No policies' });
});

it('KubeAdjust is fine only over a history that was read', () => {
  const of = (headline: Partial<Headline> | null, more: Partial<Parameters<typeof kubeadjust>[0]> = {}) =>
    kubeadjust({ ready: headline !== null, headline: headline === null ? null : ({ atRisk: 0, worth: 0, over: 4, ...headline } as Headline), window: 'read', partial: '', workloads: 30, ...more });
  expect(of({})).toEqual({ level: 'ok', text: '30 workloads' });
  expect(of({ atRisk: 2, worth: 5 })).toEqual({ level: 'bad', text: '2 at risk' });
  expect(of({ worth: 5 }, { partial: 'your namespaces' })).toEqual({ level: 'warn', text: '≥ 5 worth a look' });
  expect(of({}, { window: 'no-prometheus' })).toEqual({ level: 'unknown', text: 'Prometheus absent' });
  expect(of({}, { window: 'pending' })).toEqual({ level: 'unknown', text: '30 workloads' });
  expect(of(null)).toEqual({ level: 'unknown', text: 'Not measured' });
});

it('Security Center calls clean only what was scanned', () => {
  const scanned = { scanned: '2026-12-01T00:00:00Z' };
  const of = (more: Record<string, unknown> = {}) =>
    security({
      operator: true,
      sources: [{ kind: 'vulnerabilityreports', state: 'read', complete: true, reports: 2 }],
      totals: { critical: 0, high: 0, medium: 0, low: 3, unknown: 0 },
      exposedCount: 0,
      secretCount: 0,
      workloads: [scanned, scanned],
      total: 2,
      ...more,
    } as unknown as Security);
  expect(of()).toEqual({ level: 'ok', text: '2 clean' });
  expect(of({ totals: { critical: 12, high: 4, medium: 0, low: 0, unknown: 0 } })).toEqual({ level: 'bad', text: '12 critical' });
  expect(of({ totals: { critical: 0, high: 4, medium: 9, low: 0, unknown: 0 } })).toEqual({ level: 'warn', text: '4 high' });
  expect(of({ workloads: [scanned, {}] })).toEqual({ level: 'unknown', text: '1 not scanned' });
  expect(of({ sources: [{ kind: 'vulnerabilityreports', state: 'denied', complete: false, reports: 0 }] })).toEqual({ level: 'unknown', text: '≥ 2 workloads' });
  expect(of({ sources: [{ kind: 'vulnerabilityreports', state: 'off', complete: true, reports: 0 }] })).toEqual({ level: 'unknown', text: 'Not scanned' });
  expect(of({ operator: false })).toEqual({ level: 'off', text: 'trivy-operator absent' });
});

describe('a list the person may not read', () => {
  // The tile says "Refused" from these two, whatever error the extra makes of the answer.
  const lists = extras.filter((one) => one.home !== undefined).map((one) => [one.key, one] as const);
  it.each(lists)('is an error with its status and its code, from %s', async (_, one) => {
    vi.stubGlobal('fetch', () => Promise.resolve(new Response(JSON.stringify({ code: 'list_forbidden', message: 'You may not list this.' }), { status: 403, headers: { 'Content-Type': 'application/json' } })));
    await expect(one.home?.('prod', new AbortController().signal)).rejects.toMatchObject({ status: 403, code: 'list_forbidden' });
  });
});
