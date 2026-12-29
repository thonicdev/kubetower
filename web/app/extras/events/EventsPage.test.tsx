import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { Suspense } from 'react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { POLL_MS, pageQuery, type Answer, type Cause, type Change, type ObjectGroup, type Section } from './data';
import { EventsPage } from './EventsPage';
import { PAGE_CAUSES } from './parts';
import { withinCeiling } from '../../../ui/src/testing/ceiling';

afterEach(() => {
  vi.unstubAllGlobals();
});

/** Event Intelligence's page against the body `events.go` writes. */

const NOW = Date.parse('2026-11-15T12:00:00Z');
const MIN = 60_000;
const at = (minutesAgo: number): string => new Date(NOW - minutesAgo * MIN).toISOString();
const READ: Section = { state: 'read', complete: true };

function stub(body: unknown, status = 200) {
  const fetch = vi.fn((input: RequestInfo | URL) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
    if (!url.startsWith('/x/prod/events/')) return Promise.resolve(new Response(`no stub for ${url}`, { status: 599 }));
    return Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }));
  });
  vi.stubGlobal('fetch', fetch);
  return fetch;
}

function mount(entry = '/c/prod/x/events') {
  const router = createMemoryRouter([{ path: '/c/:cluster/x/events', element: <Suspense><EventsPage /></Suspense> }], { initialEntries: [entry] });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return router;
}

/** The route answers cluster-wide, or for the one namespace it is asked. */
function stubByNamespace(whole: Answer, scoped: Record<string, Answer>) {
  const fetch = vi.fn((input: RequestInfo | URL) => {
    const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url, 'http://x');
    const body = scoped[url.searchParams.get('namespace') ?? ''] ?? whole;
    return Promise.resolve(new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } }));
  });
  vi.stubGlobal('fetch', fetch);
  return fetch;
}

const figures = () => ['warnings', 'crashLoop', 'oomKilled', 'failedScheduling', 'objectsTouched'].map((k) => tile(k).getAttribute('data-count'));

function group(name: string, over: Partial<ObjectGroup> = {}): ObjectGroup {
  return { kind: 'Pod', namespace: 'shop', name, count: 5, firstSeen: at(20), lastSeen: at(2), message: 'm', ...over };
}

function cause(reason: string, type: string, groups: ObjectGroup[], over: Partial<Cause> = {}): Cause {
  return {
    reason,
    message: `${reason} message`,
    type,
    count: groups.reduce((n, g) => n + g.count, 0),
    objects: groups.length,
    kinds: ['Pod'],
    firstSeen: at(20),
    lastSeen: at(2),
    examples: [],
    groups,
    ...over,
  };
}

const ROLLOUT: Change = { id: 'rollout/shop/api/7', kind: 'rollout', objectKind: 'Deployment', namespace: 'shop', name: 'api', time: at(15), revision: 7, referenced: true };

function answer(causes: Cause[], over: Partial<Answer> = {}): Answer {
  return {
    namespace: '',
    window: '1h',
    since: at(60),
    generatedAt: new Date(NOW).toISOString(),
    tiles: {
      warnings: { count: 10, state: 'read' },
      crashLoop: { count: 1, state: 'read' },
      oomKilled: { count: 0, state: 'read' },
      failedScheduling: { count: 4, state: 'read' },
      objectsTouched: { count: 3, state: 'read' },
    },
    causes,
    changes: [ROLLOUT],
    pods: [{ namespace: 'shop', name: 'api-1', crashLoop: true, oomKilled: false }],
    sources: { events: READ, replicasets: READ, controllerrevisions: READ, pods: READ, configmaps: READ, nodes: READ },
    truncated: false,
    complete: true,
    ...over,
  };
}

const backoff = cause('BackOff', 'Warning', [group('api-1', { count: 214, firstSeen: at(12), since: ROLLOUT.id }), group('api-2', { firstSeen: at(11), since: ROLLOUT.id })], { since: ROLLOUT.id });
const sched = cause('FailedScheduling', 'Warning', [group('job-1', { namespace: 'batch' })]);
const node = cause('NodeNotReady', 'Warning', [group('node-2', { kind: 'Node', namespace: '' })], { kinds: ['Node'] });
const pulled = cause('Pulled', 'Normal', [group('api-1', { count: 1 })]);

const tile = (key: string): HTMLElement => {
  const found = document.querySelector<HTMLElement>(`[data-tile="${key}"]`);
  if (found === null) throw new Error(`no tile ${key}`);
  return found;
};
const rows = () => [...document.querySelectorAll('[data-cause]')].map((e) => e.getAttribute('data-cause'));
/** A cause's line in the list, once drawn: a correlation card may carry the same reason. */
const findCause = async (name: RegExp): Promise<HTMLElement> => within(await screen.findByRole('region', { name: 'Causes' })).findByRole('button', { name });

describe('Event Intelligence', () => {
  it('says a cause in one line: reason, count, objects, since the change, how long', async () => {
    stub(answer([backoff]));
    mount();
    const line = await findCause(/BackOff/);
    expect(line.textContent).toContain('BackOff × 219');
    expect(line.textContent).toContain('2 pods');
    expect(line.textContent).toContain('since rollout api rev. 7 · 15 min');
  });

  it('files the causes into tiles that filter, and a second press unfilters', async () => {
    stub(answer([backoff, sched, pulled]));
    mount();
    await findCause(/BackOff/);
    expect(tile('failedScheduling').getAttribute('data-count')).toBe('4');
    expect(rows()).toEqual(['BackOff', 'FailedScheduling']);
    fireEvent.click(tile('failedScheduling'));
    await waitFor(() => expect(rows()).toEqual(['FailedScheduling']));
    expect(tile('failedScheduling').getAttribute('aria-pressed')).toBe('true');
    fireEvent.click(tile('failedScheduling'));
    await waitFor(() => expect(rows()).toEqual(['BackOff', 'FailedScheduling']));
    fireEvent.click(tile('warnings'));
    await waitFor(() => expect(rows()).toEqual(['BackOff', 'FailedScheduling']));
  });

  it('filters the crash loop tile by the pods the answer names', async () => {
    stub(answer([backoff, sched]));
    mount();
    await findCause(/BackOff/);
    fireEvent.click(tile('crashLoop'));
    await waitFor(() => expect(rows()).toEqual(['BackOff']));
  });

  it('filters by namespace, type and kind, and recounts what a filter narrowed', async () => {
    stub(answer([backoff, sched, pulled, node]));
    mount();
    await findCause(/BackOff/);
    fireEvent.change(screen.getByLabelText('Type'), { target: { value: 'Normal' } });
    await waitFor(() => expect(rows()).toEqual(['Pulled']));
    fireEvent.change(screen.getByLabelText('Type'), { target: { value: '' } });
    fireEvent.change(screen.getByLabelText('Namespace'), { target: { value: 'batch' } });
    await waitFor(() => expect(rows()).toEqual(['FailedScheduling']));
    fireEvent.change(screen.getByLabelText('Namespace'), { target: { value: '' } });
    fireEvent.change(screen.getByLabelText('Kind'), { target: { value: 'Node' } });
    await waitFor(() => expect(rows()).toEqual(['NodeNotReady']));
  });

  it('places a change before the cells of the group that came after it', async () => {
    stub(answer([backoff]));
    mount();
    await findCause(/BackOff/);
    const change = document.querySelector<HTMLElement>(`[data-change="${ROLLOUT.id}"]`);
    const lane = document.querySelector<HTMLElement>('[data-lane="shop/api-1/BackOff"]');
    expect(change?.closest('[data-changes]')).not.toBeNull();
    expect(lane?.getAttribute('data-since')).toBe(ROLLOUT.id);
    // The first cell with Events is right of the change: cells are 100/40 % wide.
    const firstCell = Number([...(lane?.querySelectorAll('[data-cell][data-count]') ?? [])][0]?.getAttribute('data-cell'));
    expect(Number.parseFloat(change?.style.left ?? 'NaN')).toBeLessThan(((firstCell + 1) * 100) / 40);
  });

  it('names every workload and every change marker', async () => {
    stub(answer([backoff, sched]));
    mount();
    await findCause(/BackOff/);
    const names = [...document.querySelectorAll('[data-workload] [data-cut-name]')].map((e) => e.textContent);
    // Busiest first, then by namespace and name.
    expect(names).toEqual(['api-1', 'job-1', 'api-2']);
    const mark = document.querySelector<HTMLElement>(`[data-change="${ROLLOUT.id}"]`);
    expect(mark?.getAttribute('aria-label')).toBe('rollout api rev.7');
    expect(mark?.getAttribute('title')).toContain('rollout api rev. 7');
  });

  it('draws one row per workload that unfolds to its reasons, each with its total', async () => {
    const cilium = (n: string, count: number) => group(n, { namespace: 'kube-system', workloadKind: 'DaemonSet', workloadName: 'cilium', count });
    stub(answer([cause('BackOff', 'Warning', [cilium('cilium-a', 300), cilium('cilium-b', 200)]), cause('Unhealthy', 'Warning', [cilium('cilium-a', 40)]), sched]));
    mount();
    await findCause(/BackOff/);
    const workloads = () => [...document.querySelectorAll<HTMLElement>('[data-workload]')].map((w) => `${w.getAttribute('data-workload') ?? ''}=${w.lastElementChild?.textContent ?? ''}`);
    expect(workloads()).toEqual(['kube-system/cilium=540', 'batch/job-1=5']);
    const lanes = () => [...document.querySelectorAll('[data-lane]')].map((l) => `${l.getAttribute('data-lane') ?? ''}=${l.lastElementChild?.textContent ?? ''}`);
    // The busiest is open; the others wait for a click.
    expect(lanes()).toEqual(['kube-system/cilium/BackOff=500', 'kube-system/cilium/Unhealthy=40']);
    expect(document.querySelector('[data-lane="kube-system/cilium/BackOff"] [data-lane-name]')?.textContent).toBe('BackOff· 2');
    fireEvent.click(within(document.querySelector('[data-workload="batch/job-1"]') as HTMLElement).getByRole('button'));
    expect(lanes()).toEqual(['kube-system/cilium/BackOff=500', 'kube-system/cilium/Unhealthy=40', 'batch/job-1/FailedScheduling=5']);
    fireEvent.click(within(document.querySelector('[data-workload="kube-system/cilium"]') as HTMLElement).getByRole('button'));
    expect(lanes()).toEqual(['batch/job-1/FailedScheduling=5']);
  });

  it('says on each cell how many Events it holds, when, and that they are spread', async () => {
    stub(answer([cause('BackOff', 'Warning', [group('api-1', { count: 30, firstSeen: at(12), lastSeen: at(2) })])]));
    mount();
    await findCause(/BackOff/);
    const cells = [...document.querySelectorAll<HTMLElement>('[data-lane="shop/api-1/BackOff"] [data-cell][data-count]')];
    expect(cells.length).toBeGreaterThan(1);
    expect(cells.reduce((n, c) => n + Number(c.getAttribute('data-count')), 0)).toBeCloseTo(30, 0);
    expect(cells[0]?.getAttribute('title')).toMatch(/^(<1|(≈ )?\d+) · −\d+ min( \d+ s)? to −\d+ min( \d+ s)?\nSpread evenly from each object’s first to last Event, up to now at the latest$/);
  });

  it('draws an Event dated after the answer was built in the last cell, not outside the row', async () => {
    stub(answer([cause('BackOff', 'Warning', [group('api-1', { count: 1, firstSeen: at(-1), lastSeen: at(-1) })])]));
    mount();
    await findCause(/BackOff/);
    const cells = [...document.querySelectorAll<HTMLElement>('[data-lane="shop/api-1/BackOff"] [data-cell][data-count]')];
    expect(cells.map((c) => [c.getAttribute('data-cell'), c.getAttribute('data-count')])).toEqual([['39', '1']]);
  });

  it('hides Normal causes behind a toggle that says how many, and the Type filter overrides it', async () => {
    stub(answer([backoff, pulled]));
    mount();
    await findCause(/BackOff/);
    const toggle = document.querySelector<HTMLElement>('[data-normal-toggle]') as HTMLElement;
    expect(toggle.textContent).toBe('Normal1');
    expect(toggle.getAttribute('aria-pressed')).toBe('false');
    expect(rows()).toEqual(['BackOff']);
    fireEvent.click(toggle);
    await waitFor(() => expect(rows()).toEqual(['BackOff', 'Pulled']));
    expect(toggle.getAttribute('aria-pressed')).toBe('true');
    expect(document.querySelector('[data-lane="shop/api-1/Pulled"]')).not.toBeNull();
    fireEvent.click(toggle);
    await waitFor(() => expect(rows()).toEqual(['BackOff']));
    fireEvent.change(screen.getByLabelText('Type'), { target: { value: 'Normal' } });
    await waitFor(() => expect(rows()).toEqual(['Pulled']));
    expect(document.querySelector('[data-normal-toggle]')).toBeNull();
  });

  it('draws nodes that came together as one marker that lists them, and a lone node as its own', async () => {
    const nodes = [0, 1, 2].map((i) => ({ id: `node-added//node-${String(i)}/0`, kind: 'node-added' as const, objectKind: 'Node', name: `node-${String(i)}`, time: at(30 - i * 3), referenced: true }));
    const lone = { id: 'node-notready//node-9/0', kind: 'node-notready' as const, objectKind: 'Node', name: 'node-9', time: at(5), referenced: true };
    stub(answer([backoff], { changes: [ROLLOUT, ...nodes, lone] }));
    mount();
    await findCause(/BackOff/);
    const marks = [...document.querySelectorAll<HTMLElement>('[data-node-group]')];
    expect(marks.map((m) => `${m.getAttribute('aria-label') ?? ''}:${m.getAttribute('data-nodes') ?? ''}`)).toEqual(['3 nodes added:3', 'node node-9 not ready:1']);
    // The answer holds when a node came, not its state now.
    expect(marks[0]?.getAttribute('title')).toBe('3 nodes added\nnode-0 · 30 min\nnode-1 · 27 min\nnode-2 · 24 min');
    expect(marks[1]?.getAttribute('title')).toBe('node node-9 not ready\nnode-9 · 5 min');
    expect(marks.map((m) => m.getAttribute('data-track'))).toEqual(['0', '0']);
    const row = document.querySelector('[data-nodes-row]')?.textContent ?? '';
    expect(row).toContain('+3');
    expect(row).toContain('!1');
    // The rollout stays on the changes row, on its own.
    expect([...document.querySelectorAll('[data-change]')].map((c) => c.getAttribute('data-change'))).toEqual([ROLLOUT.id]);
  });

  it('leads with the correlations, and a click on one lights its rows and its node marker', async () => {
    const nodes = [0, 1, 2].map((i) => ({ id: `node-added//node-${String(i)}/0`, kind: 'node-added' as const, objectKind: 'Node', name: `node-${String(i)}`, time: at(30 - i * 3), referenced: true }));
    const cilium = (n: string, i: number) => group(n, { namespace: 'kube-system', workloadName: 'cilium', count: 100 + i, since: nodes[i]?.id ?? '' });
    const crash = cause('BackOff', 'Warning', [cilium('cilium-a', 0), cilium('cilium-b', 1), cilium('cilium-c', 2)], { since: nodes[0]?.id ?? '' });
    // Another reason on another pod: the card's objects are the lead reason's.
    const probe = cause('Unhealthy', 'Warning', [group('cilium-x', { namespace: 'kube-system', workloadName: 'cilium', count: 5, since: nodes[1]?.id ?? '' })]);
    stub(answer([crash, backoff, sched, probe], { changes: [ROLLOUT, ...nodes] }));
    mount();
    await findCause(/FailedScheduling/);
    const cards = [...document.querySelectorAll<HTMLElement>('[data-correlation]')];
    expect(cards.map((c) => c.textContent)).toEqual(['3 nodes added30 minBackOff3033 objectsUnhealthy51 object308', 'rollout api rev. 715 minBackOff2192 objects219']);
    // The cards come before the timeline.
    const timeline = document.querySelector('[data-timeline]') as HTMLElement;
    expect((cards[0] as HTMLElement).compareDocumentPosition(timeline) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    fireEvent.click(cards[0] as HTMLElement);
    fireEvent.mouseLeave(cards[0] as HTMLElement);
    const lit = (sel: string, attr: string) => [...document.querySelectorAll<HTMLElement>(`${sel}[data-lit="true"]`)].map((e) => e.getAttribute(attr));
    expect(lit('[data-workload]', 'data-workload')).toEqual(['kube-system/cilium']);
    expect(lit('[data-node-group]', 'data-nodes')).toEqual(['3']);
    expect(document.querySelector('[data-workload="shop/api-1"]')?.getAttribute('data-dim')).toBe('true');
    expect(document.querySelector(`[data-change="${ROLLOUT.id}"]`)?.getAttribute('data-lit')).toBe('false');
    expect(cards[0]?.getAttribute('aria-pressed')).toBe('true');
    // The list follows: what came after the nodes stays, the rest dims.
    expect((await findCause(/FailedScheduling/)).closest('[data-cause]')?.className).toContain('opacity-50');
    expect((await findCause(/BackOff × 303/)).closest('[data-cause]')?.className).not.toContain('opacity-50');
    fireEvent.click(cards[0] as HTMLElement);
    expect(lit('[data-workload]', 'data-workload')).toEqual([]);
  });

  it('draws on one clock the change, the wait and the Warnings after it', async () => {
    stub(answer([cause('BackOff', 'Warning', [group('api-1', { firstSeen: at(10), lastSeen: at(0), since: ROLLOUT.id })], { since: ROLLOUT.id })]));
    mount();
    await findCause(/BackOff/);
    const [x, from, to] = (document.querySelector('[data-after]')?.getAttribute('data-after') ?? '').split('-').map(Number);
    expect(x).toBeLessThan(from as number);
    expect(from).toBeLessThan(to as number);
  });

  it('keeps to the part of time chosen, says its counts are approximate, and takes the whole back', async () => {
    const early = cause('FailedMount', 'Warning', [group('web-1', { count: 40, firstSeen: at(50), lastSeen: at(45) })]);
    stub(answer([backoff, early]));
    mount();
    await findCause(/BackOff/);
    const workloads = () => [...document.querySelectorAll('[data-workload]')].map((w) => w.getAttribute('data-workload'));
    expect(workloads()).toEqual(['shop/api-1', 'shop/web-1', 'shop/api-2']);
    const from = screen.getByRole('slider', { name: 'Time: from' });
    for (let i = 0; i < 4; i++) fireEvent.keyDown(from, { key: 'PageUp' });
    await waitFor(() => expect(rows()).toEqual(['BackOff']));
    expect(workloads()).toEqual(['shop/api-1', 'shop/api-2']);
    for (let i = 0; i < 3; i++) fireEvent.keyDown(from, { key: 'PageUp' });
    expect(document.querySelector('[data-workload="shop/api-1"]')?.lastElementChild?.textContent).toMatch(/^≈ \d/);
    // Another window is another clock: the part chosen does not carry over.
    fireEvent.click(screen.getByRole('button', { name: '3 h' }));
    await waitFor(() => expect(workloads()).toEqual(['shop/api-1', 'shop/web-1', 'shop/api-2']));
  });

  it('says one count over a part of the time on the row, its reason, the change, the reason of the change and the cause', async () => {
    const early = cause('FailedMount', 'Warning', [group('web-1', { count: 400, firstSeen: at(50), lastSeen: at(45), since: 'config/shop/web' })], { since: 'config/shop/web' });
    const late = cause('BackOff', 'Warning', [group('api-1', { count: 214, firstSeen: at(12), since: ROLLOUT.id })], { since: ROLLOUT.id });
    const edited: Change = { id: 'config/shop/web', kind: 'config', objectKind: 'ConfigMap', namespace: 'shop', name: 'web', time: at(51), referenced: true };
    stub(answer([late, early], { changes: [ROLLOUT, edited] }));
    mount();
    await findCause(/BackOff/);
    const said = () => {
      const row = document.querySelector('[data-workload="shop/api-1"]');
      return [
        row?.lastElementChild?.textContent,
        document.querySelector('[data-lane="shop/api-1/BackOff"]')?.lastElementChild?.textContent,
        document.querySelector(`[data-correlation="${ROLLOUT.id}"] [data-correlation-count]`)?.textContent,
        document.querySelector(`[data-correlation="${ROLLOUT.id}"] [data-reason-count]`)?.textContent,
        document.querySelector('[data-cause="BackOff"] [data-cause-count]')?.textContent?.replace('× ', ''),
      ];
    };
    fireEvent.click(within(document.querySelector('[data-workload="shop/api-1"]') as HTMLElement).getByRole('button'));
    const whole = said();
    expect(new Set(whole)).toEqual(new Set(['214']));
    const from = screen.getByRole('slider', { name: 'Time: from' });
    for (let i = 0; i < 7; i++) fireEvent.keyDown(from, { key: 'PageUp' });
    const part = said();
    expect(new Set(part).size).toBe(1);
    expect(part[0]).toMatch(/^≈ \d+$/);
    expect(Number(part[0]?.slice(2))).toBeLessThan(214);
    // The other change has nothing in this part: it says none, after those that have.
    expect([...document.querySelectorAll('[data-correlation]')].map((e) => e.getAttribute('data-correlation'))).toEqual([ROLLOUT.id, 'config/shop/web']);
    expect(document.querySelector('[data-correlation="config/shop/web"] [data-correlation-count]')?.textContent).toBe('0');
    expect(rows()).toEqual(['BackOff']);
  });

  it('says of the Normal Events too that their count is a share over a part of the time', async () => {
    stub(answer([backoff, cause('Pulled', 'Normal', [group('api-1', { count: 100, firstSeen: at(12) })])]));
    mount();
    await findCause(/BackOff/);
    const said = () => document.querySelector('[data-normal-toggle]')?.textContent?.replace('Normal', '');
    expect(said()).toBe('100');
    const from = screen.getByRole('slider', { name: 'Time: from' });
    for (let i = 0; i < 3; i++) fireEvent.keyDown(from, { key: 'PageUp' });
    expect(said()).toMatch(/^≈ \d+$/);
    expect(Number(said()?.slice(2))).toBeLessThan(100);
  });

  it('draws a line from a change down to the last workload its Warnings are in', async () => {
    stub(answer([backoff, sched]));
    mount();
    await findCause(/BackOff/);
    // api-1, job-1, api-2: the last holds what came after the rollout, so the line crosses all three.
    expect(document.querySelectorAll(`[data-stem="${ROLLOUT.id}"]`)).toHaveLength(3);
  });

  it('says how much of a cut answer the lists hold, in place of truncated', async () => {
    stub(answer([backoff], { truncated: true, tiles: { ...answer([]).tiles, warnings: { count: 2058, state: 'read' } } }));
    mount();
    await findCause(/BackOff/);
    expect(document.querySelector('[data-held]')?.textContent).toBe('219 of 2 058');
    expect(screen.queryByText('truncated')).toBeNull();
  });

  it("counts a namespace's Warnings against its own tiles once the view is filtered to it", async () => {
    const tilesOf = (warnings: number) => ({ ...answer([]).tiles, warnings: { count: warnings, state: 'read' as const } });
    const whole = answer([backoff, sched], { truncated: true, tiles: tilesOf(2058) });
    stubByNamespace(whole, { batch: answer([sched], { namespace: 'batch', truncated: true, tiles: tilesOf(40) }) });
    mount();
    await findCause(/BackOff/);
    expect(document.querySelector('[data-held]')?.textContent).toBe('224 of 2 058');
    fireEvent.change(screen.getByLabelText('Namespace'), { target: { value: 'batch' } });
    await waitFor(() => expect(document.querySelector('[data-held]')?.textContent).toBe('5 of 40'));
  });

  it("takes a namespace's figures and their floor from its own read, in the head and under the chart", async () => {
    const tilesOf = (warnings: number) => ({ ...answer([]).tiles, warnings: { count: warnings, state: 'read' as const } });
    const partial = { ...answer([]).sources, events: { ...READ, complete: false } };
    const heads = () => [tile('warnings').textContent, document.querySelector('[data-held]')?.textContent];
    // The cluster read in part and the namespace whole, then the other way round.
    stubByNamespace(answer([sched], { truncated: true, tiles: tilesOf(9000), sources: partial }), { batch: answer([sched], { namespace: 'batch', truncated: true, tiles: tilesOf(5000) }) });
    mount('/c/demo/x/events?namespace=batch');
    await waitFor(() => expect(heads()).toEqual(['5 000warnings', '5 of 5 000']));
    cleanup();
    stubByNamespace(answer([sched], { truncated: true, tiles: tilesOf(9000) }), { batch: answer([sched], { namespace: 'batch', truncated: true, tiles: tilesOf(5000), sources: partial }) });
    mount('/c/demo/x/events?namespace=batch');
    await waitFor(() => expect(heads()).toEqual(['≥ 5 000warnings', '5 of ≥ 5 000']));
  });

  it('shortens a long workload name on the marker and keeps the whole one in the title', async () => {
    const long = 'checkout-payment-gateway-service-blue';
    stub(answer([backoff], { changes: [{ ...ROLLOUT, name: long }] }));
    mount();
    await findCause(/BackOff/);
    const mark = document.querySelector<HTMLElement>(`[data-change="${ROLLOUT.id}"]`);
    expect(mark?.getAttribute('aria-label')).toBe('rollout checkout-payment-gatewa… rev.7');
    expect(mark?.getAttribute('title')).toContain(long);
  });

  it('shows the tiles of the chosen namespace, read from the route for that namespace', async () => {
    const batch = answer([sched], {
      namespace: 'batch',
      tiles: {
        warnings: { count: 4, state: 'read' },
        crashLoop: { count: 0, state: 'read' },
        oomKilled: { count: 0, state: 'read' },
        failedScheduling: { count: 4, state: 'read' },
        objectsTouched: { count: 1, state: 'read' },
      },
    });
    const fetch = stubByNamespace(answer([backoff, sched]), { batch });
    mount();
    await findCause(/BackOff/);
    expect(figures()).toEqual(['10', '1', '0', '4', '3']);
    fireEvent.change(screen.getByLabelText('Namespace'), { target: { value: 'batch' } });
    await waitFor(() => expect(figures()).toEqual(['4', '0', '0', '4', '1']));
    expect(fetch.mock.calls.some(([u]) => String(u).includes('namespace=batch'))).toBe(true);
    fireEvent.change(screen.getByLabelText('Namespace'), { target: { value: '' } });
    await waitFor(() => expect(figures()).toEqual(['10', '1', '0', '4', '3']));
  });

  it('opens filtered from ?namespace= and writes the choice back by replacing the entry', async () => {
    stubByNamespace(answer([backoff, sched]), {});
    const router = mount('/c/prod/x/events?namespace=batch');
    await waitFor(() => expect(rows()).toEqual(['FailedScheduling']));
    expect((screen.getByLabelText('Namespace') as HTMLSelectElement).value).toBe('batch');
    fireEvent.change(screen.getByLabelText('Namespace'), { target: { value: 'shop' } });
    await waitFor(() => expect(router.state.location.search).toBe('?namespace=shop'));
    expect(router.state.historyAction).toBe('REPLACE');
    fireEvent.change(screen.getByLabelText('Namespace'), { target: { value: '' } });
    await waitFor(() => expect(router.state.location.search).toBe(''));
  });

  it('lights the groups after a change on hover and click, dims the rest, and clears on Escape', async () => {
    stub(answer([backoff, sched]));
    mount();
    await findCause(/BackOff/);
    const mark = document.querySelector<HTMLElement>(`[data-change="${ROLLOUT.id}"]`) as HTMLElement;
    const lanes = () => [...document.querySelectorAll<HTMLElement>('[data-workload]')];
    const state = () => lanes().map((l) => `${l.getAttribute('data-workload') ?? ''}:${l.getAttribute('data-lit') === 'true' ? 'lit' : l.getAttribute('data-dim') === 'true' ? 'dim' : 'plain'}`).sort();
    expect(state().every((s) => s.endsWith('plain'))).toBe(true);
    fireEvent.mouseEnter(mark);
    expect(state()).toEqual(['batch/job-1:dim', 'shop/api-1:lit', 'shop/api-2:lit']);
    fireEvent.mouseLeave(mark);
    expect(state().every((s) => s.endsWith('plain'))).toBe(true);
    fireEvent.click(mark);
    fireEvent.mouseLeave(mark);
    expect(state()).toEqual(['batch/job-1:dim', 'shop/api-1:lit', 'shop/api-2:lit']);
    fireEvent.click(mark);
    expect(state().every((s) => s.endsWith('plain'))).toBe(true);
    fireEvent.click(mark);
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(state().every((s) => s.endsWith('plain'))).toBe(true);
  });

  it('lights a cause and its change from a click on its row', async () => {
    stub(answer([backoff, sched]));
    mount();
    await findCause(/BackOff/);
    const causesList = within(screen.getByRole('region', { name: 'Causes' }));
    fireEvent.click(causesList.getByRole('button', { name: /FailedScheduling/ }));
    const lit = [...document.querySelectorAll('[data-workload][data-lit="true"]')].map((l) => l.getAttribute('data-workload'));
    expect(lit).toEqual(['batch/job-1']);
    expect(document.querySelectorAll('[data-workload][data-dim="true"]')).toHaveLength(2);
    fireEvent.click(causesList.getByRole('button', { name: /BackOff/ }));
    const next = [...document.querySelectorAll('[data-workload][data-lit="true"]')].map((l) => l.getAttribute('data-workload'));
    expect(next).toEqual(['shop/api-1', 'shop/api-2']);
    expect(document.querySelector(`[data-change="${ROLLOUT.id}"]`)?.getAttribute('data-lit')).toBe('true');
    fireEvent.click(causesList.getByRole('button', { name: /BackOff/ }));
    expect(document.querySelectorAll('[data-workload][data-dim="true"]')).toHaveLength(0);
  });

  it('starts the axis at the earliest drawn activity, not at the window', async () => {
    stub(answer([backoff, sched]));
    mount();
    await findCause(/BackOff/);
    const section = document.querySelector<HTMLElement>('[data-timeline]') as HTMLElement;
    const start = Number(section.getAttribute('data-axis-start'));
    // The earliest drawn time is a group first seen 20 min ago; the window began 60 min ago.
    expect(start).toBeGreaterThan(NOW - 25 * MIN);
    expect(start).toBeLessThanOrEqual(NOW - 20 * MIN);
    const first = within(section).getAllByText(/^−\d+ min$/)[0];
    expect(first?.textContent).not.toBe('−60 min');
    expect(within(section).getByText('now')).toBeTruthy();
  });

  it('unfolds a cause per object', async () => {
    stub(answer([backoff]));
    mount();
    fireEvent.click(await findCause(/BackOff/));
    expect(document.querySelectorAll('[data-group]')).toHaveLength(2);
    expect(document.querySelector('[data-group="shop/api-1"]')?.textContent).toContain('× 214');
  });

  it('keeps a kind of twelve characters on one line on a phone, and lets one of thirteen wrap', async () => {
    const kinds = ['ControlPlane', 'NetworkPolicy'];
    expect(kinds.map((kind) => kind.length)).toEqual([12, 13]);
    stub(answer([cause('Odd', 'Warning', kinds.map((kind, i) => group(`one-${String(i)}`, { kind })))]));
    mount();
    fireEvent.click(await findCause(/Odd/));
    const drawn = [...document.querySelectorAll('[data-group-kind]')];
    expect(drawn.map((one) => [one.textContent, one.classList.contains('max-sm:whitespace-nowrap')])).toEqual([
      ['ControlPlane', true],
      ['NetworkPolicy', false],
    ]);
  });

  it('says since when a count repeats that began before the window, and nothing for one that began inside it', async () => {
    const early = group('api-1', { count: 300, firstSeen: at(130), lastSeen: at(2) });
    stub(answer([cause('BackOff', 'Warning', [early, group('api-2', { firstSeen: at(11) })], { firstSeen: at(130) })]));
    mount();
    const row = await findCause(/BackOff/);
    expect(within(row).getByText(/× 305/).getAttribute('title')).toBe('since first seen 2 h ago');
    fireEvent.click(row);
    const count = (name: string) => document.querySelector(`[data-group="shop/${name}"] [data-group-count]`);
    expect(count('api-1')?.getAttribute('title')).toBe('since first seen 2 h ago');
    expect(count('api-2')?.hasAttribute('title')).toBe(false);
  });

  it.each([
    [403, 'list_forbidden', 'The cluster says you may not list events here, so none can be shown.'],
    [502, 'list_failed', "This cluster's events could not be listed, so nothing about them can be said."],
  ])('says why and gives no figure where the Events answer %i', async (status, code, message) => {
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(new Response(JSON.stringify({ code, message }), { status, headers: { 'Content-Type': 'application/json' } }))));
    mount();
    expect(await screen.findByText(message, { exact: false })).toBeTruthy();
    expect(document.querySelectorAll('[data-tile]').length).toBe(0);
    expect(document.querySelector('[data-none]')).toBeNull();
    expect(document.querySelector('[data-timeline]')).toBeNull();
    // A refusal is not a failure, and is not drawn as one.
    expect(document.querySelector('[data-refused]') !== null).toBe(status === 403);
    expect(screen.queryByText(/request failed/) !== null).toBe(status !== 403);
    expect(screen.getByRole('button', { name: 'Try again' })).toBeTruthy();
  });

  it('keeps every tile where one source was refused and the other read, and says which', async () => {
    const refused: Section = { state: 'denied', complete: false, note: 'The cluster says you may not make this read.' };
    stub(
      answer([backoff], {
        tiles: { warnings: { count: 2, state: 'read' }, crashLoop: { count: 0, state: 'denied' }, oomKilled: { count: 0, state: 'unreviewable' }, failedScheduling: { count: 1, state: 'read' }, objectsTouched: { count: 1, state: 'read' } },
        sources: { events: READ, replicasets: READ, controllerrevisions: READ, pods: refused, configmaps: READ, nodes: READ },
      }),
    );
    mount();
    await screen.findByText('Pods: refused');
    expect(tile('warnings').textContent).toBe('2warnings');
    expect(tile('crashLoop').textContent).toBe('refusedCrashLoop');
    expect(tile('oomKilled').textContent).toBe('not readOOMKilled');
    expect(['crashLoop', 'oomKilled'].map((k) => tile(k).dataset['level'])).toEqual(['unknown', 'unknown']);
  });

  it('gives a floor over a partial read, and calls none of it calm', async () => {
    const part: Section = { state: 'read', complete: false, note: 'Two namespaces were read.' };
    const zero = { count: 0, state: 'read' as const };
    stub(
      answer([], {
        changes: [],
        complete: false,
        tiles: { warnings: zero, crashLoop: zero, oomKilled: zero, failedScheduling: { count: 1, state: 'read' }, objectsTouched: { count: 1, state: 'read' } },
        sources: { events: part, replicasets: READ, controllerrevisions: READ, pods: part, configmaps: READ, nodes: READ },
      }),
    );
    mount();
    await screen.findByText('Events: partial');
    expect(tile('warnings').textContent).toBe('≥ 0warnings');
    expect(tile('objectsTouched').textContent).toBe('/ ≥ 1 objects');
    expect(tile('crashLoop').textContent).toBe('≥ 0CrashLoop');
    expect(['warnings', 'crashLoop', 'oomKilled', 'failedScheduling'].map((k) => tile(k).dataset['level'])).toEqual(['unknown', 'unknown', 'unknown', 'warn']);
    expect(document.querySelector('[data-none]')).toBeNull();
  });

  it('is calm, neither well nor wrong, where nothing has happened yet', async () => {
    const zero = { count: 0, state: 'read' as const };
    stub(answer([], { changes: [], pods: [], tiles: { warnings: zero, crashLoop: zero, oomKilled: zero, failedScheduling: zero, objectsTouched: zero } }));
    mount();
    expect(await screen.findByText('None')).toBeTruthy();
    expect(tile('warnings').textContent).toBe('0warnings');
    for (const key of ['warnings', 'crashLoop', 'oomKilled', 'failedScheduling']) {
      expect(tile(key).dataset['level'], key).toBe('off');
      // The mark of what is off is a pause, which none counted is not.
      expect(tile(key).querySelector('svg'), key).toBeNull();
    }
    expect(document.querySelector('[data-timeline]')).toBeNull();
  });

  it.each([
    [403, 'list_forbidden', 'refused'],
    [502, 'list_failed', 'not read'],
  ])("says a namespace's figures %i %s as they are, in place of waiting for them", async (status, code, word) => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url, 'http://x');
        const none = url.searchParams.get('namespace') === 'batch';
        const body = none ? { code, message: 'No events here.' } : answer([backoff, sched]);
        return Promise.resolve(new Response(JSON.stringify(body), { status: none ? status : 200, headers: { 'Content-Type': 'application/json' } }));
      }),
    );
    mount('/c/demo/x/events?namespace=batch');
    await waitFor(() => expect(tile('warnings').textContent).toBe(`Warnings${word}`));
    expect(document.querySelectorAll('[data-tile]').length).toBe(1);
    cleanup();
    // A pressed one stays, to be released.
    mount('/c/demo/x/events?namespace=batch&tile=crashLoop');
    await waitFor(() => expect(tile('crashLoop').textContent).toBe(`${word}CrashLoop`));
    fireEvent.click(tile('crashLoop'));
    await waitFor(() => expect(document.querySelector('[data-tile="crashLoop"]')).toBeNull());
  });

  it('says each refused read of the edits, and still draws the rest', async () => {
    const refused: Section = { state: 'denied', complete: false, note: 'The cluster says you may not make this read.' };
    const base = { events: READ, replicasets: READ, controllerrevisions: READ, pods: READ, configmaps: READ, nodes: READ };
    for (const [source, word] of [
      ['horizontalpodautoscalers', 'HPAs'],
      ['poddisruptionbudgets', 'PDBs'],
      ['networkpolicies', 'NetworkPolicies'],
      ['ingresses', 'Ingresses'],
      ['services', 'Services'],
    ] as const) {
      stub(answer([backoff], { sources: { ...base, [source]: refused } }));
      mount();
      await screen.findByText(`${word}: refused`);
      expect(document.querySelector(`[data-source="${word}"]`)?.getAttribute('title')).toBe(refused.note);
      expect(document.querySelectorAll('[data-source]')).toHaveLength(1);
      expect(tile('warnings').textContent).toContain('10');
      cleanup();
    }
  });

  it('draws an edit that concerns a workload, or whose workloads are partial, and leaves out one that concerns none', async () => {
    const edit = (name: string, over: Partial<Change>): Change => ({
      id: `edit/shop/Service/${name}/1`,
      kind: 'edit',
      objectKind: 'Service',
      namespace: 'shop',
      name,
      time: at(10),
      referenced: false,
      ...over,
    });
    const concerns = edit('api', { targets: ['Deployment/api'], targetCount: 1, referenced: true });
    const partial = edit('gateway', { targetsPartial: true, referenced: true, time: at(8) });
    const none = edit('orphan', { time: at(6) });
    stub(answer([backoff], { changes: [ROLLOUT, concerns, partial, none] }));
    mount();
    await findCause(/BackOff/);
    const drawn = [...document.querySelectorAll('[data-change]')].map((c) => c.getAttribute('data-change'));
    expect(drawn).toContain(concerns.id);
    expect(drawn).toContain(partial.id);
    expect(drawn).not.toContain(none.id);
    const mark = document.querySelector<HTMLElement>(`[data-change="${partial.id}"]`);
    expect(mark?.getAttribute('data-kind')).toBe('edit');
    expect(mark?.getAttribute('aria-label')).toBe('service gateway');
    expect(mark?.getAttribute('title')).toContain('(partial)');
  });

  it('says a refused controllerrevisions read, and still draws the rest', async () => {
    const refused: Section = { state: 'denied', complete: false, note: 'The cluster says you may not make this read.' };
    stub(answer([], { sources: { events: READ, replicasets: READ, controllerrevisions: refused, pods: READ, configmaps: READ, nodes: READ } }));
    mount();
    await screen.findByText('ControllerRevisions: refused');
    expect(document.querySelector('[data-source="ControllerRevisions"]')?.getAttribute('title')).toBe(refused.note);
    expect(tile('warnings').textContent).toContain('10');
  });

  it('reads an empty answer over a read source as none', async () => {
    stub(answer([], { changes: [] }));
    mount();
    expect(await screen.findByText('None')).toBeTruthy();
    expect(tile('warnings').textContent).toContain('10');
    expect(document.querySelector('[data-source]')).toBeNull();
  });

  it('says nothing is none when only Normal Events are there, and offers the toggle', async () => {
    stub(answer([pulled]));
    mount();
    await waitFor(() => expect(document.querySelector('[data-normal-toggle]')).not.toBeNull());
    const toggle = document.querySelector<HTMLElement>('[data-normal-toggle]') as HTMLElement;
    expect(toggle.textContent).toBe('Normal1');
    expect(document.querySelector('[data-none]')).toBeNull();
    fireEvent.click(toggle);
    expect(await findCause(/Pulled/)).toBeTruthy();
  });

  it('loses no press on a tile made before the last is drawn', async () => {
    stub(answer([backoff, sched]));
    mount();
    await findCause(/BackOff/);
    act(() => {
      tile('failedScheduling').click();
      tile('failedScheduling').click();
    });
    expect(tile('failedScheduling').getAttribute('aria-pressed')).toBe('false');
    expect(await findCause(/BackOff/)).toBeTruthy();
  });

  it('says a refusal of the whole read in its own words', async () => {
    stub({ code: 'list_forbidden', message: 'The cluster says you may not list events here, so none can be shown.' }, 403);
    mount();
    expect(await screen.findByText(/may not list events here/)).toBeTruthy();
    expect(document.querySelector('[data-none]')).toBeNull();
  });

  it('draws no explanatory sentence', async () => {
    stub(answer([backoff, sched, pulled]));
    mount();
    await findCause(/BackOff/);
    const text = document.getElementById('events')?.textContent ?? '';
    // Labels, figures and short states only: no run of prose.
    expect(text).not.toMatch(/\b(this|which|because|shows|are the)\b/i);
  });

  it('asks the window it is given, and again only on the poll', async () => {
    const fetch = stub(answer([backoff]));
    mount();
    await findCause(/BackOff/);
    const on = () => screen.getByRole('group', { name: 'Window' }).querySelector('[aria-pressed="true"]')?.textContent;
    expect(on()).toBe('1 h');
    fireEvent.click(screen.getByRole('button', { name: '3 h' }));
    await waitFor(() => expect(fetch.mock.calls.some(([u]) => String(u).endsWith('?window=3h'))).toBe(true));
    expect(on()).toBe('3 h');
  });

  it('polls every 30 s and only while it is visible', () => {
    const options = pageQuery('prod', '1h');
    expect(options.refetchInterval).toBe(POLL_MS);
    expect(POLL_MS).toBe(30_000);
    expect(options.refetchIntervalInBackground).toBe(false);
  });

  it('draws 2 000 groups and 200 changes within a time ceiling, one screen of causes', async () => {
    const causes: Cause[] = Array.from({ length: 400 }, (_, c) =>
      cause(
        `Reason${String(c)}`,
        c % 3 === 0 ? 'Normal' : 'Warning',
        Array.from({ length: 5 }, (_, i) =>
          group(`pod-${String(c)}-${String(i)}`, { count: 1 + ((c * 7 + i) % 90), firstSeen: at(55 - ((c + i) % 50)), lastSeen: at(2 + (i % 5)) }),
        ),
      ),
    );
    const changes: Change[] = Array.from({ length: 200 }, (_, i) => ({
      id: `rollout/shop/d${String(i)}/1`,
      kind: i % 2 === 0 ? 'rollout' : 'scaling',
      objectKind: 'Deployment',
      namespace: 'shop',
      name: `d${String(i)}`,
      time: at(1 + (i % 58)),
      referenced: true,
    }));
    const fetch = stub(answer(causes, { changes }));
    const started = performance.now();
    mount();
    await findCause(/Reason1 ×/);
    expect(document.querySelectorAll('[data-cause]')).toHaveLength(PAGE_CAUSES);
    expect(document.querySelectorAll('[data-change]')).toHaveLength(200);
    // Normal causes wait behind the toggle: 266 Warning causes of 5 pods each.
    expect(document.querySelectorAll('[data-workload]')).toHaveLength(24);
    expect(document.querySelector('[data-rows-shown]')?.textContent).toBe('24 of 1330');
    fireEvent.click(screen.getByRole('button', { name: '+24' }));
    expect(document.querySelectorAll('[data-workload]')).toHaveLength(48);
    withinCeiling(performance.now() - started, 5000);
    await new Promise((resolve) => setTimeout(resolve, 200));
    expect(fetch).toHaveBeenCalledTimes(1);
  });
});
