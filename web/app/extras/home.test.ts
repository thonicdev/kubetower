import { act, cleanup, waitFor } from '@testing-library/react';
import type { Extension } from '@kubetower/ui';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { extras } from '.';
import { mountApp, stubFetch } from '../../ui/src/testing/harness';
import { argocd as argocdExtra } from './argocd';
import { home as delivery, stateOf as argocd, stateOfReport, wrongOfFlux } from './argocd/home';
import { troublesOf } from './argocd/troubles';
import type { AreaView, View } from './argocd/report';
import type { Application } from './argocd/data';
import type { FluxObject } from './argocd/flux';
import { stateOf as certmanager } from './certmanager/home';
import type { Counts, Overview as Certificates } from './certmanager/data';
import { home as postgres, stateOf as cnpg } from './cnpg/home';
import { cnpg as postgresExtra } from './cnpg';
import type { Overview as Postgres, Summary as PostgresCluster } from './cnpg/data';
import { dns as dnsExtra } from './dns';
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
import { security as securityExtra } from './security';
import { home as securityHome, stateOf as security, stateOfCluster } from './security/home';
import type { Overview as Security } from './security/data';
import { stateOf as storage } from './storage/home';
import type { Overview as Storage } from './storage/data';

/** Each extra's own state, on the pages of the extras and of the favorites. The
 *  answers hold what the rules read, and no more. */

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

/** An extra's requests answered by their path after its own: what it asked, in order. */
function answering(key: string, bodies: Readonly<Record<string, unknown>>): string[] {
  const asked: string[] = [];
  vi.stubGlobal('fetch', (input: string) => {
    const path = input.replace(`/x/prod/${key}/`, '');
    asked.push(path);
    const body = bodies[path];
    if (typeof body === 'function') return (body as () => Promise<Response>)();
    return Promise.resolve(new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } }));
  });
  return asked;
}

/** The page is left while an answer is on its way. */
function leaving(): { signal: AbortSignal; left: () => Promise<Response> } {
  const reading = new AbortController();
  const left = () => {
    reading.abort();
    return Promise.reject(new DOMException('The page was left.', 'AbortError'));
  };
  return { signal: reading.signal, left };
}

it('shares one read of the pods between the four extras that list them all', async () => {
  const marked = new Map<string, string | null>();
  vi.stubGlobal('fetch', (input: string, init: RequestInit) => {
    marked.set(input.split('/')[3] ?? '', new Headers(init.headers).get('X-KubeTower-Round'));
    return Promise.reject(new TypeError('Not read'));
  });
  const four = ['events', 'kubeadjust', 'netinspect', 'storage'];
  for (const one of extras.filter((e) => four.includes(e.key))) await one.home?.('prod', new AbortController().signal).catch(() => undefined);
  expect(Object.fromEntries(marked)).toEqual({ events: '1', kubeadjust: '1', netinspect: '1', storage: '1' });
});

it('is given by every extra of the menu', () => {
  expect(extras.filter((one) => one.nav.menu !== false && one.home === undefined).map((one) => one.key)).toEqual([]);
  expect(extras.filter((one) => one.nav.menu === false && one.home !== undefined).map((one) => one.key)).toEqual([]);
});

const app = (of: Partial<Application> = {}): Application => ({ namespace: 'argocd', name: 'web', sync: 'Synced', health: 'Healthy', deleting: false, ...of });
const flux = (of: Partial<FluxObject> = {}): FluxObject => ({ kind: 'Kustomization', namespace: 'flux-system', name: 'web', ready: 'True', reconciling: false, stalled: false, suspended: false, deleting: false, ...of });
const engine = (apps: Application[], floor = false) => ({ absent: false, wrong: apps.flatMap(troublesOf), total: apps.length, floor });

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

  const view = (of: Partial<View> = {}) => ({ view: { setFailing: 0, areas: [], ...of } as unknown as View });
  const sets = (of: Partial<AreaView>): AreaView => ({ name: 'ApplicationSets', kind: 'applicationsets.argoproj.io', served: true, count: 0, ...of });
  it('is not fine over an ApplicationSet that fails or was not read', () => {
    expect(stateOfReport(view({ areas: [sets({})] }))).toBeUndefined();
    expect(stateOfReport(view({ setFailing: 1 }))).toEqual({ level: 'bad', text: '1 ApplicationSet failing' });
    expect(stateOfReport(view({ areas: [sets({ unavailable: 'forbidden' })] }))).toEqual({ level: 'unknown', text: 'ApplicationSets not read' });
    expect(stateOfReport(view({ areas: [sets({ note: 'stopped' })] }))).toEqual({ level: 'unknown', text: 'Partly read' });
    expect(stateOfReport(undefined)).toEqual({ level: 'unknown', text: 'ApplicationSets not read' });
    // A cluster that does not serve the kind has none.
    expect(stateOfReport(view({ areas: [sets({ served: false, unavailable: 'not served' })] }))).toBeUndefined();
  });

  it('asks for the report unless the rest is in red, and says the graver of the two', async () => {
    const read = async (apps: Application[], report: { status: number; body: unknown }) => {
      const asked: string[] = [];
      vi.stubGlobal('fetch', (input: string) => {
        const path = input.replace('/x/prod/argocd/', '');
        asked.push(path);
        const { status, body } =
          path === '' ? { status: 200, body: { applications: apps, complete: true } } : path === 'settings' ? { status: 200, body: { tool: 'argocd' } } : report;
        return Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }));
      });
      const state = await delivery('prod', new AbortController().signal);
      return { state, report: asked.filter((path) => path === 'report').length };
    };
    expect(await read([app()], { status: 200, body: view().view })).toEqual({ state: { level: 'ok', text: '1 synced' }, report: 1 });
    expect(await read([], { status: 200, body: view({ setFailing: 2 }).view })).toEqual({ state: { level: 'bad', text: '2 ApplicationSets failing' }, report: 1 });
    expect(await read([app()], { status: 502, body: { code: 'kind_unresolved', message: 'no' } })).toEqual({ state: { level: 'unknown', text: 'ApplicationSets not read' }, report: 1 });
    expect(await read([app({ sync: 'OutOfSync' })], { status: 200, body: view().view })).toEqual({ state: { level: 'warn', text: '1 out of sync' }, report: 1 });
    expect(await read([app({ sync: 'OutOfSync' })], { status: 200, body: view({ setFailing: 2 }).view })).toEqual({ state: { level: 'bad', text: '2 ApplicationSets failing' }, report: 1 });
    expect(await read([app({ sync: 'OutOfSync' })], { status: 502, body: { code: 'kind_unresolved', message: 'no' } })).toEqual({ state: { level: 'warn', text: '1 out of sync' }, report: 1 });
    expect(await read([app({ health: 'Degraded' })], { status: 200, body: view().view })).toEqual({ state: { level: 'bad', text: '1 degraded' }, report: 0 });
  });

  const applications = { applications: [app()], complete: true };
  const objects = (complete: boolean) => ({ objects: [flux()], complete });
  it('asks for the engine that was set, and no other', async () => {
    const { signal } = new AbortController();
    const ofFlux = answering('argocd', { settings: { tool: 'flux' }, '': applications, flux: objects(true), report: view().view });
    expect(await delivery('prod', signal)).toEqual({ level: 'ok', text: '1 synced' });
    expect(ofFlux).toEqual(['settings', 'flux']);
    const ofArgo = answering('argocd', { settings: { tool: 'argocd' }, '': applications, flux: objects(true), report: view().view });
    expect(await delivery('prod', signal)).toEqual({ level: 'ok', text: '1 synced' });
    expect(ofArgo).toEqual(['settings', '', 'report']);
  });

  it('is not fine over a Flux list cut short', async () => {
    answering('argocd', { settings: { tool: 'flux' }, flux: objects(false) });
    expect(await delivery('prod', new AbortController().signal)).toEqual({ level: 'unknown', text: '≥ 1 applications' });
  });

  it('gives no state where the page was left before the report answered', async () => {
    const { signal, left } = leaving();
    const asked = answering('argocd', { settings: { tool: 'argocd' }, '': applications, report: left });
    await expect(delivery('prod', signal)).rejects.toThrow();
    expect(asked).toContain('report');
  });

  it('asks for nothing more where the page was left as the applications were read', async () => {
    const page = new AbortController();
    const asked: string[] = [];
    vi.stubGlobal('fetch', (input: string) => {
      const path = input.replace('/x/prod/argocd/', '');
      asked.push(path);
      const body = JSON.stringify({ settings: { tool: 'argocd' }, '': applications, report: view().view }[path]);
      const answer = new Response(body, { status: 200, headers: { 'Content-Type': 'application/json' } });
      if (path === '') {
        const left = () => page.abort();
        answer.json = () => Promise.resolve(JSON.parse(body) as unknown).finally(left);
        answer.text = () => Promise.resolve(body).finally(left);
      }
      return Promise.resolve(answer);
    });
    await expect(delivery('prod', page.signal)).rejects.toThrow();
    expect(asked).toEqual(['settings', '']);
  });

  it('stops the report and lets go of the page where Flux is in red', async () => {
    const { signal } = new AbortController();
    const listening = new Set<unknown>();
    const [add, remove] = [signal.addEventListener.bind(signal), signal.removeEventListener.bind(signal)];
    signal.addEventListener = (...of: Parameters<typeof add>) => {
      listening.add(of[1]);
      add(...of);
    };
    signal.removeEventListener = (...of: Parameters<typeof remove>) => {
      listening.delete(of[1]);
      remove(...of);
    };
    let report: AbortSignal | null | undefined;
    vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
      const path = input.replace('/x/prod/argocd/', '');
      if (path === 'report') {
        report = init?.signal;
        return new Promise<Response>(() => undefined);
      }
      const body = { settings: { tool: 'both' }, '': applications, flux: { objects: [flux({ ready: 'False' })], complete: true } }[path];
      return Promise.resolve(new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } }));
    });
    expect(await delivery('prod', signal)).toEqual({ level: 'bad', text: '1 not ready' });
    expect(report?.aborted).toBe(true);
    await vi.waitFor(() => expect(listening.size).toBe(0));
  });

  it('asks for the report beside Flux so a hung Flux does not hide failing ApplicationSets', async () => {
    vi.useFakeTimers();
    try {
      const asked: string[] = [];
      vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
        const path = input.replace('/x/prod/argocd/', '');
        asked.push(path);
        if (path === 'settings') return Promise.resolve(new Response(JSON.stringify({ tool: 'both' }), { status: 200, headers: { 'Content-Type': 'application/json' } }));
        if (path === '') return Promise.resolve(new Response(JSON.stringify(applications), { status: 200, headers: { 'Content-Type': 'application/json' } }));
        if (path === 'report') return Promise.resolve(new Response(JSON.stringify(view({ setFailing: 2 }).view), { status: 200, headers: { 'Content-Type': 'application/json' } }));
        // Flux never answers until aborted by secondRead's timeout.
        return new Promise<Response>((_resolve, reject) => {
          init?.signal?.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')));
        });
      });
      const pending = delivery('prod', new AbortController().signal);
      await vi.advanceTimersByTimeAsync(28_000);
      expect(await pending).toEqual({ level: 'bad', text: '2 ApplicationSets failing' });
      expect(asked).toContain('flux');
      expect(asked).toContain('report');
    } finally {
      vi.useRealTimers();
    }
  });

  it('surfaces Flux refusal or timeout when no Argo CD is beside it', async () => {
    const { signal } = new AbortController();
    const absent = { status: 404, body: { code: 'kind_unknown', message: 'not served' } };
    vi.stubGlobal('fetch', (input: string) => {
      const path = input.replace('/x/prod/argocd/', '');
      if (path === 'settings') return Promise.resolve(new Response(JSON.stringify({ tool: 'both' }), { status: 200, headers: { 'Content-Type': 'application/json' } }));
      if (path === '') return Promise.resolve(new Response(JSON.stringify(absent.body), { status: absent.status, headers: { 'Content-Type': 'application/json' } }));
      return Promise.resolve(new Response(JSON.stringify({ code: 'forbidden', message: 'denied' }), { status: 403, headers: { 'Content-Type': 'application/json' } }));
    });
    await expect(delivery('prod', signal)).rejects.toThrow();
  });

  it('never asks for the report when Argo CD is absent', async () => {
    const asked: string[] = [];
    vi.stubGlobal('fetch', (input: string) => {
      const path = input.replace('/x/prod/argocd/', '');
      asked.push(path);
      if (path === 'settings') return Promise.resolve(new Response(JSON.stringify({ tool: 'both' }), { status: 200, headers: { 'Content-Type': 'application/json' } }));
      if (path === '') return Promise.resolve(new Response(JSON.stringify({ code: 'kind_unknown', message: 'not served' }), { status: 404, headers: { 'Content-Type': 'application/json' } }));
      return Promise.resolve(new Response(JSON.stringify(objects(true)), { status: 200, headers: { 'Content-Type': 'application/json' } }));
    });
    expect(await delivery('prod', new AbortController().signal)).toEqual({ level: 'ok', text: '1 synced' });
    expect(asked).toEqual(['settings', '', 'flux']);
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
  expect(of({ month: 3 })).toEqual({ level: 'warn', text: '3 expiring within 30 days' });
  expect(of({}, { acme: { state: 'refused', items: [], inFlight: 0 } })).toEqual({ level: 'unknown', text: 'ACME not read' });
  expect(of({}, { complete: false })).toEqual({ level: 'unknown', text: '≥ 9 certificates' });
  expect(of({}, { installed: false })).toEqual({ level: 'off', text: 'Not installed' });
});

it('Postgres says what fails before what is late', () => {
  const one = (of: Record<string, unknown> = {}) => ({ namespace: 'shop', name: 'main', health: 'healthy', archive: { state: 'ok' }, backup: { state: 'ok', late: false }, certs: { state: 'ok' }, ...of }) as unknown as PostgresCluster;
  const of = (clusters: PostgresCluster[], complete = true, sources: unknown[] = []) => cnpg({ clusters, complete, sources, staleAfterHours: 24, certWarnDays: 14 } as unknown as Postgres);
  expect(of([one(), one()])).toEqual({ level: 'ok', text: '2 healthy' });
  expect(of([one({ backup: { state: 'late', late: true } }), one({ health: 'degraded' })])).toEqual({ level: 'bad', text: '1 degraded' });
  expect(of([one({ backup: { state: 'late', late: true } })])).toEqual({ level: 'warn', text: '1 backup > 1 day' });
  expect(of([one({ health: 'switchover' })])).toEqual({ level: 'busy', text: '1 switchover' });
  expect(of([one()], false)).toEqual({ level: 'unknown', text: '≥ 1 clusters' });
  expect(of([])).toEqual({ text: 'No clusters' });
  const source = (kind: string, state: string) => ({ kind: `${kind}.postgresql.cnpg.io`, state, complete: state === 'read' });
  expect(of([one()], true, [source('backups', 'refused')])).toEqual({ level: 'unknown', text: 'Backups not read' });
  expect(of([one()], true, [source('scheduledbackups', 'failed')])).toEqual({ level: 'unknown', text: 'Backups not read' });
  expect(of([one()], true, [source('poolers', 'refused')])).toEqual({ level: 'unknown', text: 'Partly read' });
  expect(of([one()], true, [source('poolers', 'absent'), source('backups', 'read')])).toEqual({ level: 'ok', text: '1 healthy' });
  expect(of([one({ backup: { state: 'never', late: false } }), one()])).toEqual({ level: 'warn', text: '1 never backed up' });
});

/** The page of the extras, with a healthy one beside `one`, whose first request answers `reply`. */
async function pageBeside(one: Extension, replies: Parameters<typeof stubFetch>[0], meanwhile: () => Promise<void> = () => Promise.resolve()): Promise<{ said: string; fine: boolean }> {
  const calm: Extension = { key: 'calm', nav: { label: 'Calm', path: 'x/calm' }, routes: [], home: () => Promise.resolve({ level: 'ok', text: '9 healthy' }) };
  const items = [calm, one].map((each) => ({ text: each.nav.label, href: `/c/prod/x/${each.key}` }));
  stubFetch({
    '/api/session': { body: { identity: 'alice', idleExpiresAt: '2999-01-01T00:00:00Z', absoluteExpiresAt: '2999-01-01T00:00:00Z' } },
    '/api/clusters': { body: { state: 'ok', items: [{ name: 'prod', label: 'prod', state: 'ok' }] } },
    '/api/c/prod/extensions': { body: { state: 'empty', items: [] } },
    '/api/c/prod/nav': { body: { state: 'ok', data: { groups: [{ key: 'extra', label: 'Extra', deferred: false, items }] } } },
    '/api/c/prod/nav/occupancy': { body: { state: 'ok', data: { kinds: {} } } },
    '/api/c/prod/namespaces': { body: { state: 'ok', items: [] } },
    ...replies,
  });
  mountApp('/c/prod/group/extra', [calm, one]);
  await meanwhile();
  const tile = await waitFor(() => {
    expect(document.querySelector('[aria-label="Extras"]')?.getAttribute('aria-busy')).toBe('false');
    const found = document.querySelector(`[data-extra-tile="${one.key}"]`);
    if (found === null) throw new Error('no tile yet');
    return found;
  });
  return { said: tile.textContent, fine: document.querySelector('[data-group-fine]') !== null };
}

describe('Postgres with no list to judge', () => {
  const refusal = (status: number, code: string) => ({ status, body: { code, message: 'no' } });
  const answered = ({ status, body }: ReturnType<typeof refusal>) => {
    answering('cnpg', { '': () => Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })) });
    return postgres('prod', new AbortController().signal);
  };
  it.each(['kind_unknown', 'kind_not_served'])('is off where the operator is not there: %s', async (code) => {
    expect(await answered(refusal(404, code))).toEqual({ level: 'off', text: 'Not installed' });
  });
  it('is not read where nothing could tell whether the operator is there', async () => {
    await expect(answered(refusal(502, 'kind_unresolved'))).rejects.toMatchObject({ status: 502, code: 'kind_unresolved' });
  });

  it.each([
    [404, 'kind_unknown', 'Not installed', true],
    [502, 'kind_unresolved', 'Not read', false],
  ] as const)('leaves the page of the extras fine only where it is known to be absent: %i %s', async (status, code, said, fine) => {
    const page = await pageBeside(postgresExtra, { ['/x/prod/cnpg/']: refusal(status, code) });
    expect(page.said).toContain(said);
    expect(page.fine).toBe(fine);
  });
});

it('Kafka says what is not ready before the warnings', () => {
  const one = (of: Partial<KafkaCluster> = {}) => ({ namespace: 'shop', name: 'bus', health: 'ready', warnings: [], ...of }) as unknown as KafkaCluster;
  const of = (clusters: KafkaCluster[], complete = true, pools: Kafka['pools'] = { state: 'read', complete: true }) => kafka({ clusters, complete, pools } as Kafka);
  expect(of([one(), one()])).toEqual({ level: 'ok', text: '2 ready' });
  expect(of([one({ warnings: ['old version'] }), one({ health: 'notReady' })])).toEqual({ level: 'bad', text: '1 not ready' });
  expect(of([one({ warnings: ['old version'] })])).toEqual({ level: 'warn', text: '1 with warnings' });
  expect(of([one({ health: 'paused' })])).toEqual({ level: 'ok', text: '1 cluster' });
  expect(of([one({ health: 'notReady' })], false)).toEqual({ level: 'bad', text: '≥ 1 not ready' });
  expect(of([one()], true, { state: 'refused', complete: false })).toEqual({ level: 'unknown', text: 'Node pools not read' });
  expect(of([one()], true, { state: 'failed', complete: false })).toEqual({ level: 'unknown', text: 'Node pools not read' });
  expect(of([one()], true, { state: 'absent', complete: true })).toEqual({ level: 'ok', text: '1 ready' });
  expect(of([one({ cut: ['listeners'] }), one()])).toEqual({ level: 'unknown', text: 'Partly read' });
});

it('Redis says which deployments are down', () => {
  const of = (health: string[], complete = true, more: Partial<Inventory> = {}) => redis({ complete, ...more, namespaces: [{ name: 'shop', deployments: health.map((one) => ({ health: one, engine: 'Redis' })) }] } as unknown as Inventory);
  expect(of(['healthy', 'healthy'])).toEqual({ level: 'ok', text: '2 healthy' });
  expect(of(['degraded', 'down'])).toEqual({ level: 'bad', text: '1 down' });
  expect(of(['unknown', 'healthy'])).toEqual({ level: 'unknown', text: '1 not read' });
  expect(of(['healthy'], false)).toEqual({ level: 'unknown', text: '≥ 1 deployments' });
  expect(of(['healthy'], true, { podsNotes: ['pods in shop not read'] })).toEqual({ level: 'unknown', text: 'Partly read' });
});

it('Storage is fine only once a claim was measured', () => {
  const read = { volumesRead: { state: 'read' }, classesRead: { state: 'read' } };
  const of = (counts: Record<string, number>, complete = true, more: Record<string, unknown> = {}) =>
    storage({ complete, ...read, ...more, counts: { claims: 9, volumes: 9, bound: 9, pending: 0, lost: 0, orphans: 0, warn: 0, bad: 0, unread: 0, measured: 9, shared: 0, snapshotted: 0, ...counts }, snapshots: { state: 'absent' } } as unknown as Storage);
  expect(of({})).toEqual({ level: 'ok', text: '9 claims' });
  expect(of({ lost: 1, bad: 2 })).toEqual({ level: 'bad', text: '1 lost' });
  expect(of({ warn: 2 })).toEqual({ level: 'warn', text: '2 at 80 % or more' });
  expect(of({ warn: 2 }, false)).toEqual({ level: 'warn', text: '≥ 2 at 80 % or more' });
  expect(of({ measured: 0 })).toEqual({ level: 'unknown', text: 'Fill not read' });
  expect(of({}, false)).toEqual({ level: 'unknown', text: '≥ 9 claims' });
  expect(of({ claims: 0, measured: 0 })).toEqual({ text: 'No claims' });
  expect(of({}, true, { volumesRead: { state: 'refused' } })).toEqual({ level: 'unknown', text: 'Volumes not read' });
  expect(of({}, true, { classesRead: { state: 'refused' } })).toEqual({ level: 'unknown', text: 'Classes not read' });
});

it('KubeCron says what was missed, and nothing of a run in flight', () => {
  const one = (of: Partial<CronJob> = {}): CronJob => ({ namespace: 'shop', name: 'sync', schedule: '* * * * *', suspended: false, verdict: 'ok', activeCount: 0, runs: [], ...of });
  const of = (items: CronJob[], complete = true, more: Record<string, unknown> = {}) =>
    kubecron({ board: { complete, collector: { state: 'ok' }, history: { ok: true }, retained: { ok: true }, ...more }, list: { state: 'ok', items } } as unknown as BoardAnswer);
  expect(of([one({ activeCount: 1 }), one()])).toEqual({ level: 'ok', text: '2 on time' });
  expect(of([one({ activeCount: 2 }), one({ verdict: 'missed' })])).toEqual({ level: 'bad', text: '1 missed' });
  expect(of([one({ activeCount: 2 })])).toEqual({ level: 'warn', text: '1 overlapping' });
  expect(of([one({ verdict: 'suspended', suspended: true }), one()])).toEqual({ level: 'ok', text: '2 CronJobs' });
  expect(of([one()], false)).toEqual({ level: 'unknown', text: '≥ 1 CronJobs' });
  const unread = { level: 'unknown', text: 'History not read' };
  expect(of([one()], true, { collector: { state: 'unusable' } })).toEqual(unread);
  expect(of([one()], true, { collector: { state: 'misconfigured' } })).toEqual(unread);
  expect(of([one()], true, { collector: { state: 'absent', configured: 'tools/collector' } })).toEqual(unread);
  expect(of([one()], true, { history: { ok: false } })).toEqual(unread);
  expect(of([one()], true, { retained: { ok: false } })).toEqual({ level: 'unknown', text: 'Runs not read' });
  // Failing is said by the collector, whatever the share: the page counts it the same way.
  expect(of([one({ history: { runs: 9, failed: 3, failing: true } })])).toEqual({ level: 'bad', text: '1 failing' });
  expect(of([one({ history: { runs: 1, failed: 1, failing: false } })])).toEqual({ level: 'warn', text: '1 with every run failed' });
  // A few failures are noise, as its page says: what is said is that they fire on time.
  expect(of([one({ history: { runs: 4609, failed: 4, failing: false } })])).toEqual({ level: 'ok', text: '1 on time' });
  // No collector is the ordinary case, and with no CronJob it is asked nothing.
  expect(of([one()], true, { collector: { state: 'absent' }, history: { ok: false } })).toEqual({ level: 'ok', text: '1 on time' });
  expect(of([], true, { history: { ok: false } })).toEqual({ text: 'No CronJobs' });
});

it('DNS says the figure past its threshold', () => {
  const now = { qps: 120, nxdomain: 0.1, servfail: 0, p50: 0.001, p99: 0.02, cacheHit: 0.9 };
  const of = (more: Partial<Stats> = {}) => dns({ state: 'read', span: '1h', pods: [], upstreams: [], now, ...more });
  expect(of()).toEqual({ level: 'ok', text: '120 QPS' });
  expect(of({ now: { ...now, servfail: 0.02, p99: 2 } })).toEqual({ level: 'bad', text: 'p99 2 s' });
  expect(of({ now: { ...now, servfail: 0.02 } })).toEqual({ level: 'warn', text: 'SERVFAIL 2 %' });
  expect(of({ upstreams: [{ to: '10.0.0.2', qps: 0, errQps: 0, p99: null, healthFailPs: 1, answers: false }] })).toEqual({ level: 'bad', text: '1 upstream not answering' });
  expect(of({ partial: 'one pod left out' })).toEqual({ level: 'unknown', text: 'Partial' });
  expect(of({ now: { ...now, servfail: null } })).toEqual({ level: 'unknown', text: 'Partial' });
  const upstream = (errQps: number) => ({ to: '10.0.0.2', qps: 100, errQps, p99: null, healthFailPs: 0, answers: true });
  expect(of({ upstreams: [upstream(6)] })).toEqual({ level: 'bad', text: 'Errors > 5 %: 1 upstream' });
  expect(of({ upstreams: [upstream(2)] })).toEqual({ level: 'warn', text: 'Errors > 1 %: 1 upstream' });
  const pod = (figures: Partial<typeof now> | null) => ({ pod: 'coredns-1', figures: figures === null ? null : { ...now, ...figures } });
  expect(of({ pods: [pod({ servfail: 0.06 }), pod({})] })).toEqual({ level: 'bad', text: 'SERVFAIL > 5 %: 1 pod' });
  expect(of({ pods: [pod({ p99: 0.2 }), pod({ p99: 0.3 })] })).toEqual({ level: 'warn', text: 'p99 > 100 ms: 2 pods' });
  expect(of({ pods: [pod(null)] })).toEqual({ level: 'unknown', text: 'Partial' });
  const zone = { zone: 'example.com.', qps: 1, servfail: 0, p99: 0.01 };
  expect(of({ zones: [{ ...zone, p99: 2 }] })).toEqual({ level: 'bad', text: 'p99 > 1 s: 1 zone' });
  expect(of({ zones: [{ ...zone, servfail: 0.02 }] })).toEqual({ level: 'warn', text: 'SERVFAIL > 1 %: 1 zone' });
  expect(of({ zones: [zone], zonesLeftOut: 3 })).toEqual({ level: 'unknown', text: 'Partial' });
  expect(of({ zones: [], zonesFailed: 'timed out' })).toEqual({ level: 'unknown', text: 'Partial' });
  expect(of({ pods: [pod({})], zones: [zone], upstreams: [upstream(0)] })).toEqual({ level: 'ok', text: '120 QPS' });
  expect(of({ state: 'no-prometheus' })).toEqual({ level: 'off', text: 'Prometheus absent' });
  expect(of({ state: 'unreadable' })).toEqual({ level: 'unknown', text: 'Unreadable' });
});

it('DNS is not known where CoreDNS is there and nothing measures it, and the page is not fine over it', async () => {
  const empty = { state: 'empty', span: '1h', pods: [], upstreams: [] } as unknown as Stats;
  expect(dns({ ...empty, namespace: 'kube-system' })).toEqual({ level: 'unknown', text: 'No metrics' });
  expect(dns(empty)).toEqual({ level: 'off', text: 'No CoreDNS' });
  for (const [namespace, said, fine] of [['kube-system', 'No metrics', false], ['', 'No CoreDNS', true]] as const) {
    const page = await pageBeside(dnsExtra, { ['/x/prod/dns/stats']: { status: 200, body: { ...empty, namespace } } });
    expect(page.said).toContain(said);
    expect(page.fine).toBe(fine);
    cleanup();
  }
});

it('Event Intelligence is fine only over all the events and the pods', () => {
  const of = (counts: Record<string, number>, states: { events?: SourceState; pods?: SourceState; complete?: boolean } = {}) => {
    const { events: e = 'read', pods = 'read', complete = true } = states;
    const tile = (key: string, state: SourceState) => ({ count: counts[key] ?? 0, state });
    return events({
      tiles: { warnings: tile('warnings', e), crashLoop: tile('crashLoop', pods), oomKilled: tile('oomKilled', pods), failedScheduling: tile('failedScheduling', e), objectsTouched: tile('objectsTouched', e) },
      sources: { events: { state: e, complete }, pods: { state: pods, complete: true } } as unknown as Answer['sources'],
    });
  };
  expect(of({})).toEqual({ level: 'ok', text: 'No warnings' });
  expect(of({ warnings: 502, crashLoop: 3 })).toEqual({ level: 'bad', text: '3 CrashLoop' });
  expect(of({ warnings: 1 })).toEqual({ level: 'warn', text: '1 warning' });
  expect(of({ warnings: 500 }, { complete: false })).toEqual({ level: 'warn', text: '≥ 500 warnings' });
  expect(of({}, { complete: false })).toEqual({ level: 'unknown', text: 'Partly read' });
  expect(of({}, { events: 'denied' })).toEqual({ level: 'unknown', text: 'Partly read' });
  expect(of({}, { events: 'denied', pods: 'denied' })).toEqual({ level: 'unknown', text: 'Refused' });
});

it('Network Inspector says what is not enforced', () => {
  const of = (summary: Record<string, number>, more: Record<string, unknown> = {}) =>
    netinspect({ cni: { name: 'cilium', enforces: 'yes', detail: '' }, complete: true, notes: [], unevaluated: [], summary: { policies: 12, idle: 0, ...summary }, ...more } as unknown as Network);
  expect(of({})).toEqual({ level: 'ok', text: '12 policies' });
  expect(of({ idle: 1 })).toEqual({ level: 'warn', text: '1 policy selecting nothing' });
  expect(of({ idle: 1 }, { cni: { name: 'flannel', enforces: 'no', detail: '' } })).toEqual({ level: 'bad', text: 'Not enforced: flannel' });
  expect(of({}, { cni: { name: 'other', enforces: 'unknown', detail: '' } })).toEqual({ level: 'unknown', text: '12 policies' });
  expect(of({}, { complete: false })).toEqual({ level: 'unknown', text: '≥ 12 policies' });
  expect(of({ policies: 0 })).toEqual({ text: 'No policies' });
  expect(of({ policies: 0 }, { cni: { name: 'flannel', enforces: 'no', detail: '' } })).toEqual({ level: 'bad', text: 'Not enforced: flannel' });
  expect(of({}, { unevaluated: [{}] })).toEqual({ level: 'warn', text: '1 kind not evaluated' });
  expect(of({}, { unevaluated: [{}, {}] })).toEqual({ level: 'warn', text: '2 kinds not evaluated' });
  expect(of({}, { notes: ['Calico policies were not read.'] })).toEqual({ level: 'unknown', text: 'Partly read' });
  expect(of({}, { cilium: { notEvaluated: ['L7 rules'] } as unknown as NonNullable<Network['cilium']> })).toEqual({ level: 'unknown', text: 'Partly read' });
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
  const scanned = { scanned: '2026-12-01T00:00:00Z', config: null };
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
  expect(of({ workloads: [scanned, { config: null }] })).toEqual({ level: 'unknown', text: '1 not scanned' });
  expect(of({ capped: true, total: 5000 })).toEqual({ level: 'unknown', text: '2 of 5,000 workloads' });
  const none = { critical: 0, high: 0, medium: 0, low: 0, unknown: 0 };
  expect(of({ workloads: [{ ...scanned, config: { ...none, high: 3 } }, scanned] })).toEqual({ level: 'bad', text: '1 with failed checks' });
  expect(of({ workloads: [{ ...scanned, config: { ...none, low: 3 } }, { ...scanned, config: none }] })).toEqual({ level: 'warn', text: '1 with failed checks' });
  expect(of({ signatures: { kind: 'signatures', state: 'denied', complete: false, reports: 0 } })).toEqual({ level: 'unknown', text: '≥ 2 workloads' });
  expect(of({ sources: [{ kind: 'vulnerabilityreports', state: 'denied', complete: false, reports: 0 }] })).toEqual({ level: 'unknown', text: '≥ 2 workloads' });
  expect(of({ sources: [{ kind: 'vulnerabilityreports', state: 'off', complete: true, reports: 0 }] })).toEqual({ level: 'unknown', text: 'Not scanned' });
  // Read, and cut short: what was left out may be critical.
  expect(of({ sources: [{ kind: 'vulnerabilityreports', state: 'read', complete: false, reports: 2 }] })).toEqual({ level: 'unknown', text: '≥ 2 workloads' });
  expect(of({ operator: false })).toEqual({ level: 'off', text: 'trivy-operator absent' });
});

describe('Security Center over the reports of the cluster itself', () => {
  const none = { critical: 0, high: 0, medium: 0, low: 0, unknown: 0 };
  const source = (of: object = {}) => ({ kind: 'clustervulnerabilityreports', state: 'read', complete: true, reports: 1, ...of });
  const reports = (totals: object = {}, ...sources: object[]) => ({ sources, rows: [], totals: { ...none, ...totals } }) as unknown as Parameters<typeof stateOfCluster>[0];
  it('says them in the colors of their rows, and what was not read of them', () => {
    expect(stateOfCluster(reports({ low: 7 }, source()))).toBeUndefined();
    expect(stateOfCluster(reports({}, source({ state: 'absent' }), source({ state: 'off' })))).toBeUndefined();
    expect(stateOfCluster(reports({ critical: 4, high: 9 }, source()))).toEqual({ level: 'bad', text: '4 critical in the cluster' });
    expect(stateOfCluster(reports({ high: 9 }, source(), source({ state: 'denied', complete: false })))).toEqual({ level: 'warn', text: '≥ 9 high in the cluster' });
    expect(stateOfCluster(reports({ medium: 2 }, source()))).toEqual({ level: 'warn', text: '2 medium in the cluster' });
    const unread = { level: 'unknown', text: 'Cluster reports not read' };
    for (const cut of [{ state: 'denied', complete: false }, { state: 'unreadable', complete: false }, { complete: false }]) expect(stateOfCluster(reports({}, source(), source(cut)))).toEqual(unread);
    expect(stateOfCluster(undefined)).toEqual(unread);
  });

  it('reads them unless the workloads are in red, and says the graver of the two', async () => {
    const read = async (totals: object, cluster: { status: number; body: unknown }) => {
      const asked: string[] = [];
      const scanned = { scanned: '2026-12-01T00:00:00Z', config: null };
      const overview = { operator: true, sources: [source({ kind: 'vulnerabilityreports' })], totals: { ...none, ...totals }, exposedCount: 0, secretCount: 0, workloads: [scanned, scanned], total: 2 };
      vi.stubGlobal('fetch', (input: string) => {
        const path = input.replace('/x/prod/security/', '');
        asked.push(path);
        const { status, body } = path === 'cluster' ? cluster : { status: 200, body: overview };
        return Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }));
      });
      const state = await securityHome('prod', new AbortController().signal);
      return { state, cluster: asked.filter((path) => path === 'cluster').length };
    };
    const refused = { status: 403, body: { code: 'list_forbidden', message: 'no' } };
    expect(await read({}, { status: 200, body: reports({}, source()) })).toEqual({ state: { level: 'ok', text: '2 clean' }, cluster: 1 });
    expect(await read({}, { status: 200, body: reports({ critical: 4 }, source()) })).toEqual({ state: { level: 'bad', text: '4 critical in the cluster' }, cluster: 1 });
    expect(await read({}, refused)).toEqual({ state: { level: 'unknown', text: 'Cluster reports not read' }, cluster: 1 });
    expect(await read({ high: 3 }, { status: 200, body: reports({ critical: 4 }, source()) })).toEqual({ state: { level: 'bad', text: '4 critical in the cluster' }, cluster: 1 });
    expect(await read({ high: 3 }, refused)).toEqual({ state: { level: 'warn', text: '3 high' }, cluster: 1 });
    expect(await read({ critical: 1 }, { status: 200, body: reports({}, source()) })).toEqual({ state: { level: 'bad', text: '1 critical' }, cluster: 0 });
  });

  it('gives no state where the page was left before they answered', async () => {
    const { signal, left } = leaving();
    const scanned = { scanned: '2026-12-01T00:00:00Z', config: null };
    const overview = { operator: true, sources: [source({ kind: 'vulnerabilityreports' })], totals: none, exposedCount: 0, secretCount: 0, workloads: [scanned], total: 1 };
    vi.stubGlobal('fetch', (input: string) =>
      input.endsWith('/cluster') ? left() : Promise.resolve(new Response(JSON.stringify(overview), { status: 200, headers: { 'Content-Type': 'application/json' } })),
    );
    await expect(securityHome('prod', signal)).rejects.toThrow();
    expect(signal.aborted).toBe(true);
  });
});

describe('a second read that never comes', () => {
  afterEach(() => {
    vi.useRealTimers();
  });
  let asked = false;
  const never = {
    status: 200,
    body: {},
    get after() {
      asked = true;
      return new Promise<void>(() => undefined);
    },
  };
  const none = { critical: 0, high: 0, medium: 0, low: 0, unknown: 0 };
  const overview = (high: number) => ({
    operator: true,
    sources: [{ kind: 'vulnerabilityreports', state: 'read', complete: true, reports: 1 }],
    totals: { ...none, high },
    exposedCount: 0,
    secretCount: 0,
    workloads: [{ scanned: '2026-12-01T00:00:00Z', config: null }],
    total: 1,
  });
  const securityWith = (high: number) => ({ '/x/prod/security/': { status: 200, body: overview(high) }, '/x/prod/security/cluster': never });
  const argoWith = (of: Partial<Application>, tool = 'argocd') => ({
    '/x/prod/argocd/settings': { status: 200, body: { tool } },
    '/x/prod/argocd/': { status: 200, body: { applications: [app(of)], complete: true } },
    '/x/prod/argocd/report': never,
  });
  /** Once `begun` says that a read is under way, lets `ms` go by. */
  const pass = (ms: number, begun: () => boolean) => async () => {
    await waitFor(() => {
      expect(begun()).toBe(true);
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(ms);
    });
  };
  it.each([
    ['Security Center', securityExtra, securityWith(3), '3 high'],
    ['Security Center, in good health', securityExtra, securityWith(0), 'Cluster reports not read'],
    ['Delivery Center', argocdExtra, argoWith({ sync: 'OutOfSync' }), '1 out of sync'],
    ['Delivery Center, in good health', argocdExtra, argoWith({}), 'ApplicationSets not read'],
  ])('keeps what the first one said: %s', async (_, one, replies, said) => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    asked = false;
    const page = await pageBeside(one, replies, pass(30_000, () => asked));
    expect(page.said).toContain(said);
    expect(page.fine).toBe(false);
  });

  it.each([
    ['late', never, { sync: 'OutOfSync' }, '1 out of sync'],
    ['late, Argo CD in good health', never, {}, 'Flux not read'],
    ['failing', { status: 500, body: {} }, { sync: 'OutOfSync' }, '1 out of sync'],
    ['refused', { status: 403, body: { code: 'list_forbidden', message: 'no' } }, { sync: 'OutOfSync' }, '1 out of sync'],
    ['refused, Argo CD in good health', { status: 403, body: { code: 'list_forbidden', message: 'no' } }, {}, 'Flux not read'],
  ] as const)('keeps what Argo CD said beside a Flux that is %s', async (_, flux, of, said) => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    asked = false;
    const page = await pageBeside(argocdExtra, { ...argoWith(of, 'auto'), '/x/prod/argocd/flux': flux }, pass(30_000, () => asked));
    expect(page.said).toContain(said);
    expect(page.fine).toBe(false);
  });

  const noArgo = { '/x/prod/argocd/': { status: 404, body: { code: 'kind_unknown', message: 'none' } } };
  const denied = { status: 403, body: { code: 'list_forbidden', message: 'no' } };
  it.each([
    ['late, no Argo CD', 'auto', noArgo, never, 'Not read'],
    ['refused, the tool set to Flux', 'flux', {}, denied, 'Refused'],
    ['late, the tool set to Flux', 'flux', {}, never, 'Not read'],
  ] as const)('says of a Flux alone what became of it: %s', async (_, tool, argo, flux, said) => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    asked = false;
    let report = false;
    const replies = {
      ...argoWith({}, tool),
      ...argo,
      '/x/prod/argocd/flux': flux,
      '/x/prod/argocd/report': {
        status: 200,
        body: { setFailing: 2, areas: [] },
        get after() {
          report = true;
          return Promise.resolve();
        },
      },
    };
    const page = await pageBeside(argocdExtra, replies, flux === never ? pass(31_000, () => asked) : undefined);
    expect(page.said).toContain(said);
    expect(page.fine).toBe(false);
    expect(report).toBe(false);
  });

  it('does not speak of a Flux that is not installed', async () => {
    const page = await pageBeside(argocdExtra, {
      ...argoWith({}, 'auto'),
      '/x/prod/argocd/flux': { status: 200, body: { objects: [], complete: true, absent: 'kind_unknown', message: 'none' } },
      '/x/prod/argocd/report': { status: 200, body: { setFailing: 0, areas: [] } },
    });
    expect(page.said).toContain('1 synced');
    expect(page.fine).toBe(true);
  });

  it.each([
    ['Security Center', securityExtra, securityWith(3), '/x/prod/security/', '3 high'],
    ['Delivery Center', argocdExtra, argoWith({ sync: 'OutOfSync' }), '/x/prod/argocd/', '1 out of sync'],
  ] as const)('counts the time the first one took: %s', async (_, one, replies, first, said) => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    asked = false;
    let begun = false;
    const slow = {
      ...(replies as Record<string, { status: number; body: unknown }>)[first],
      get after() {
        begun = true;
        return new Promise<void>((done) => setTimeout(done, 5_000));
      },
    };
    const page = await pageBeside(one, { ...replies, [first]: slow }, pass(31_000, () => begun));
    expect(asked).toBe(true);
    expect(page.said).toContain(said);
  });
});

describe('a list the person may not read', () => {
  // The tile says "Refused" from these two, whatever error the extra makes of the answer.
  const lists = extras.filter((one) => one.home !== undefined).map((one) => [one.key, one] as const);
  it.each(lists)('is an error with its status and its code, from %s', async (_, one) => {
    vi.stubGlobal('fetch', () => Promise.resolve(new Response(JSON.stringify({ code: 'list_forbidden', message: 'You may not list this.' }), { status: 403, headers: { 'Content-Type': 'application/json' } })));
    await expect(one.home?.('prod', new AbortController().signal)).rejects.toMatchObject({ status: 403, code: 'list_forbidden' });
  });
});
