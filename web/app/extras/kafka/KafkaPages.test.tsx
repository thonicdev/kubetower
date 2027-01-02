import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { kafkaAclsCutAnswers, kafkaAclsRefusedAnswers, kafkaAnswers, kafkaClosedAnswers, kafkaGoneAnswers, kafkaGroupsUnreadAnswers, kafkaLockedAnswers, kafkaNoAclAnswers, kafkaNoGroupAnswers, kafkaSearchAnswers, kafkaSecretRefusedAnswers, kafkaTopicsHiddenAnswers, kafkaUnreadAnswers } from '../../../measure/kafka.fixture';
import { ClusterPage } from './ClusterPage';
import { clusterShortcut } from './extension';
import { GroupPage } from './GroupPage';
import { KafkaPage } from './KafkaPage';
import { TopicPage } from './TopicPage';
import { askedAs, groupHref, type Detail, type GroupDetail, type Groups, type Messages as Page, type Overview, type Rules, type State } from './data';
import { topicLevel } from './figures';
import { readAs } from './values';

const BASE = '/x/demo/kafka/';
const EVENTS = `${BASE}clusters/shop/events`;

interface Asked {
  method: string;
  path: string;
  body: string | undefined;
}

let client: QueryClient;
let router: ReturnType<typeof createMemoryRouter>;

/** Draws the page at `path`, its routes answered from `answers`; a Response is
 *  answered as it is, and a promise once it is kept. */
function draw(path: string, answers: Readonly<Record<string, unknown>> = kafkaAnswers('demo')): Asked[] {
  const asked: Asked[] = [];
  vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(input instanceof Request ? input.url : String(input), 'http://kubetower.test').pathname;
    asked.push({ method: init?.method ?? 'GET', path: url, body: typeof init?.body === 'string' ? init.body : undefined });
    const answer = answers[url];
    if (answer instanceof Response) return Promise.resolve(answer.clone());
    if (answer instanceof Promise) return answer.then(json);
    return Promise.resolve(answer === undefined ? json({ code: 'not_found', message: 'nothing here' }, 404) : json(answer));
  });
  router = createMemoryRouter(
    [
      { path: '/c/:cluster/x/kafka', Component: KafkaPage },
      { path: '/c/:cluster/x/kafka/clusters/:namespace/:name', Component: ClusterPage },
      { path: '/c/:cluster/x/kafka/clusters/:namespace/:name/topics/:topic', Component: TopicPage },
      { path: '/c/:cluster/x/kafka/clusters/:namespace/:name/group', Component: GroupPage },
    ],
    { initialEntries: [`/c/demo/x/kafka${path}`] },
  );
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return asked;
}

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
const all = (selector: string) => [...document.querySelectorAll(selector)];
const drawn = (selector: string) => waitFor(() => expect(document.querySelector(selector)).not.toBeNull());
/** The head of a list: how many, then each filter. */
const counts = () => all('[data-list-head] [data-total], [data-list-head] [data-part]').map((e) => [/(≥ )?\d+/.exec(e.textContent)?.[0].replace(' ', ''), ...(e.hasAttribute('data-part') ? [e.getAttribute('data-part')] : [])].join(' '));
const topics = () => all('[data-topic]').map((e) => e.getAttribute('data-topic'));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('the way back of a Kafka page', () => {
  const back = () => screen.findByRole('button', { name: 'Back' });
  const here = () => `${router.state.location.pathname}${router.state.location.search}`;
  const pages = [
    ['a cluster', '/clusters/shop/events', '/c/demo/x/kafka'],
    ['a topic', '/clusters/shop/events/topics/orders', '/c/demo/x/kafka/clusters/shop/events'],
    ['a group', '/clusters/shop/events/group?id=billing', '/c/demo/x/kafka/clusters/shop/events?tab=groups'],
  ] as const;

  it.each(pages)('gives back what %s was opened from, with its filter', async (_, path) => {
    draw('?q=event');
    await act(() => router.navigate(`/c/demo/x/kafka${path}`));
    await drawn('[aria-busy="false"]:is([data-kafka-cluster], [data-kafka-topic], [data-kafka-group])');
    fireEvent.click(await back());
    await waitFor(() => expect(here()).toBe('/c/demo/x/kafka?q=event'));
  });

  it.each(pages)('is a link above %s that is the first page of the tab', async (_, path, up) => {
    draw(path);
    expect((await screen.findByRole('link', { name: 'Back' })).getAttribute('href')).toBe(up);
  });

  it.each(pages)('is there, once, while %s is read and when it cannot be', async (_, path) => {
    draw(path, {});
    expect(screen.getAllByRole('link', { name: 'Back' })).toHaveLength(1);
    await drawn('[aria-busy="false"]');
    expect(screen.getAllByRole('link', { name: 'Back' })).toHaveLength(1);
  });

  it('keeps the keyboard when the answer of a cluster comes', async () => {
    draw('/clusters/shop/events');
    const arrow = screen.getByRole('link', { name: 'Back' });
    expect(document.querySelector('[data-health]')).toBeNull();
    arrow.focus();
    await drawn('[data-health]');
    expect(document.activeElement).toBe(arrow);
  });

  it('goes from one group to the one before, whose own way back is still the list', async () => {
    draw('?q=event');
    const group = (id: string) => `/c/demo/x/kafka/clusters/shop/events/group?id=${id}`;
    await act(() => router.navigate(group('one')));
    await act(() => router.navigate(group('two')));
    fireEvent.click(await back());
    await waitFor(() => expect(here()).toBe(group('one')));
    fireEvent.click(await back());
    await waitFor(() => expect(here()).toBe('/c/demo/x/kafka?q=event'));
  });

  it('is the link on the first group of the tab, and a step back on the next', async () => {
    draw('/clusters/shop/events/group?id=one');
    await screen.findByRole('link', { name: 'Back' });
    await act(() => router.navigate('/c/demo/x/kafka/clusters/shop/events/group?id=two'));
    fireEvent.click(await back());
    await waitFor(() => expect(here()).toContain('id=one'));
  });
});

describe('the Kafka clusters', () => {
  it('are drawn from the operator alone, and a part of the head filters them', async () => {
    const asked = draw('');
    await drawn('[data-kafka-card]');
    expect(all('[data-kafka-card]')).toHaveLength(4);
    expect(asked.map((a) => `${a.method} ${a.path}`)).toEqual([`GET ${BASE}`]);
    fireEvent.click(document.querySelector('[data-part="warnings"]') as Element);
    await waitFor(() => expect(all('[data-kafka-card]').map((e) => e.getAttribute('data-kafka-card'))).toEqual(['billing/ledger']));
  });

  it('count their brokers as unknown where the node pools were not read', async () => {
    const o = kafkaAnswers('demo')[BASE] as Overview;
    draw('', { [BASE]: { ...o, pools: { state: 'refused', note: 'You may not list them.', complete: false }, clusters: o.clusters.map((c) => ({ ...c, brokers: null, controllers: null })) } });
    await drawn('[data-kafka-card]');
    expect(document.querySelector('[data-kafka-card] [data-facts]')?.textContent).toContain('—');
    expect(document.querySelector('[data-notes]')?.textContent).toContain('You may not list them.');
  });

  it.each([
    ['kind_unknown', 404, 'absent'],
    ['list_forbidden', 403, 'refused'],
  ])('%s is drawn as %s', async (code, status, state) => {
    draw('', { [BASE]: json({ code, message: 'said by the server' }, status) });
    await drawn(`[data-state="${state}"]`);
    expect(document.querySelector('pre') !== null).toBe(code === 'list_forbidden');
    // Nothing to read is not a read that was refused, and neither is a zero.
    expect(document.querySelector('[data-total]')?.getAttribute('data-total')).toBe(state === 'absent' ? undefined : 'unread');
  });

  it('draws first what needs a look, and counts a paused cluster apart from a failed one', async () => {
    const o = kafkaAnswers('demo')[BASE] as Overview;
    const [one] = o.clusters;
    if (one === undefined) throw new Error('the fixture holds no cluster');
    const as = (name: string, health: Overview['clusters'][number]['health'], warnings: string[] = []) => ({ ...one, name, health, warnings });
    draw('', { [BASE]: { ...o, clusters: [as('a', 'ready'), as('b', 'paused'), as('c', 'ready', ['Old version.']), as('d', 'notReady'), as('e', 'unknown')] } });
    await drawn('[data-kafka-card]');
    expect(all('[data-kafka-card]').map((e) => e.getAttribute('data-level'))).toEqual(['bad', 'warn', 'unknown', 'off', 'ok']);
    expect(all('[data-total], [data-part]').map((e) => e.textContent)).toEqual(['5clusters', '1Not ready', '1With warnings', '1No status', '1Paused']);
    fireEvent.click(document.querySelector('[data-part="notReady"]') as Element);
    await waitFor(() => expect(all('[data-kafka-card]')).toHaveLength(1));
  });

  it('draws in green the brokers of a ready cluster alone, and in red those the operator names', async () => {
    const o = kafkaAnswers('demo')[BASE] as Overview;
    const [one] = o.clusters;
    if (one === undefined) throw new Error('the fixture holds no cluster');
    const pools = [{ name: 'main', roles: ['broker'], replicas: 3 }, { name: 'quorum', roles: ['controller'], replicas: 3 }];
    const down = (name: string, reason?: string) => ({ ...one, name, health: 'notReady' as const, brokers: 3, pools, ...(reason === undefined ? { reason: '' } : { reason }) });
    const clusters = [
      { ...one, name: 'fine', health: 'ready' as const, brokers: 3 },
      down('silent'),
      down('named', 'Exceeded the timeout waiting for Pods named-main-2, named-main-0 to be ready.'),
      // Said twice, once at the end of a sentence.
      down('twice', 'Pod twice-main-1 is not ready: see twice-main-1.'),
      // A controller's pod, another cluster's, and a Service: no broker of this one.
      down('others', 'Pods others-quorum-4, named-main-2 and others-main-bootstrap'),
      { ...one, name: 'mute', health: 'unknown' as const, brokers: 3 },
      { ...one, name: 'unread', brokers: null },
      { ...one, name: 'zero', brokers: 0 },
    ];
    draw('', { [BASE]: { ...o, clusters } });
    await drawn('[data-kafka-card]');
    const plates = (name: string) => all(`[data-kafka-card$="/${name}"] [data-plate]`).map((e) => e.getAttribute('data-plate')).reverse();
    expect(Object.fromEntries(clusters.map((c) => [c.name, plates(c.name).join(' ')]))).toEqual({
      fine: 'ok ok ok',
      silent: 'unknown unknown unknown',
      named: 'bad bad unknown',
      twice: 'bad unknown unknown',
      others: 'unknown unknown unknown',
      mute: 'unknown unknown unknown',
      unread: 'unknown',
      zero: 'off',
    });
    expect(document.querySelector('[data-kafka-card$="/zero"] [data-facts]')?.textContent).toContain('0 brokers');
  });

  it.each([
    ['notReady', ['shop/failed']],
    ['warnings', ['shop/warned']],
    ['unknown', ['shop/unsaid']],
    ['paused', ['shop/asleep']],
    ['ready', ['shop/warned', 'shop/calm']],
    ['nonsense', ['shop/failed', 'shop/warned', 'shop/unsaid', 'shop/asleep', 'shop/calm']],
  ])('an address that shows %s draws those and no other', async (show, names) => {
    const o = kafkaAnswers('demo')[BASE] as Overview;
    const [one] = o.clusters;
    if (one === undefined) throw new Error('the fixture holds no cluster');
    const as = (name: string, health: Overview['clusters'][number]['health'], warnings: string[] = []) => ({ ...one, namespace: 'shop', name, health, warnings });
    draw(`?show=${show}`, { [BASE]: { ...o, clusters: [as('calm', 'ready'), as('warned', 'ready', ['Old version.']), as('asleep', 'paused'), as('unsaid', 'unknown'), as('failed', 'notReady')] } });
    await drawn('[data-kafka-card]');
    expect(all('[data-kafka-card]').map((e) => e.getAttribute('data-kafka-card'))).toEqual(names);
  });

  it('counts at least as many where the list was cut short, and exactly where it was not', async () => {
    const o = kafkaAnswers('demo')[BASE] as Overview;
    const total = () => document.querySelector('[data-total]')?.textContent;
    draw('', { [BASE]: { ...o, complete: false, note: 'Two namespaces were not read.' } });
    await drawn('[data-kafka-card]');
    expect(total()).toBe('≥ 4clusters');
    expect(document.querySelector('[data-part="notReady"]')?.textContent).toContain('≥ 1');
    expect(document.querySelector('[data-notes]')?.textContent).toContain('Two namespaces were not read.');
    cleanup();
    draw('', { [BASE]: { ...o, complete: true } });
    await drawn('[data-kafka-card]');
    expect(total()).toBe('4clusters');
  });

  it('calls them all ready only where none has a warning', async () => {
    const o = kafkaAnswers('demo')[BASE] as Overview;
    const calm = o.clusters.find((c) => c.health === 'ready' && c.warnings.length === 0);
    if (calm === undefined) throw new Error('the fixture holds no calm cluster');
    draw('', { [BASE]: { ...o, clusters: [calm, { ...calm, name: 'warned', warnings: ['Old version.'] }] } });
    await drawn('[data-kafka-card]');
    expect(document.querySelector('[data-total]')?.textContent).toBe('2clusters');
  });

  it('draws the plates of a paused cluster as off', async () => {
    const o = kafkaAnswers('demo')[BASE] as Overview;
    const [one] = o.clusters;
    if (one === undefined) throw new Error('the fixture holds no cluster');
    draw('', { [BASE]: { ...o, clusters: [{ ...one, health: 'paused' as const, brokers: 2 }] } });
    await drawn('[data-kafka-card]');
    expect(all('[data-kafka-card] [data-plate]').map((e) => e.getAttribute('data-plate'))).toEqual(['off', 'off']);
  });

  it('draws three hundred by the hundred', async () => {
    const o = kafkaAnswers('demo')[BASE] as Overview;
    const calm = o.clusters.find((c) => c.health === 'ready' && c.warnings.length === 0);
    if (calm === undefined) throw new Error('the fixture holds no calm cluster');
    draw('', { [BASE]: { ...o, clusters: Array.from({ length: 300 }, (_, i) => ({ ...calm, name: `events-${String(i)}` })) } });
    await drawn('[data-kafka-card]');
    expect(document.querySelector('[data-total]')?.textContent).toBe('300clusters, all ready');
    expect(all('[data-kafka-card]')).toHaveLength(100);
  });

  it('names two warnings on every tile, and counts the others', async () => {
    const o = kafkaAnswers('demo')[BASE] as Overview;
    const calm = o.clusters.find((c) => c.health === 'ready' && c.warnings.length === 0);
    if (calm === undefined) throw new Error('the fixture holds no calm cluster');
    const some = Array.from({ length: 30 }, (_, i) => ({ ...calm, name: `warned-${String(i)}`, warnings: ['Old version.', 'One listener is open.', 'A third.', 'A fourth.'] }));
    draw('', { [BASE]: { ...o, clusters: [...some, { ...calm, name: 'asleep', health: 'paused' as const, warnings: ['Old version.'] }, { ...calm, name: 'calm' }] } });
    await drawn('[data-kafka-card]');
    const said = (name: string) => document.querySelector(`[data-kafka-card$="/${name}"] [data-troubles]`)?.textContent;
    expect(new Set(some.map((c) => said(c.name)))).toEqual(new Set(['Old version. · One listener is open. · +2 warnings']));
    expect([said('asleep'), said('calm')]).toEqual(['Old version. · Paused', undefined]);
    expect(document.querySelector('[data-kafka-card$="/warned-7"] a')?.getAttribute('title')).toContain('A fourth.');
  });

  it('says why one is not ready, and grays an old answer', async () => {
    const o = kafkaAnswers('demo')[BASE] as Overview;
    const failed = o.clusters.find((c) => c.health === 'notReady');
    const answers: Record<string, unknown> = { [BASE]: { ...o, clusters: [{ ...failed, reason: 'Pod events-0 is unschedulable.' }] } };
    draw('', answers);
    await drawn('[data-kafka-card]');
    expect(document.querySelector('[data-kafka-card]')?.textContent).toContain('Pod events-0 is unschedulable.');
    expect(document.querySelector('[data-kafka-card] a')?.getAttribute('title')).toContain('Not ready: Pod events-0 is unschedulable.');
    expect(document.querySelector('[data-kafka-card] .grayscale')).toBeNull();
    answers[BASE] = json({ code: 'unreachable', message: 'no answer' }, 502);
    await act(() => client.refetchQueries());
    await waitFor(() => expect(document.querySelector('[data-kafka-card] .grayscale')).not.toBeNull());
  });

  it('none at all is an empty page, not a refusal', async () => {
    draw('', { [BASE]: { complete: true, clusters: [], pools: { state: 'read', complete: true } } });
    await drawn('[data-empty]');
    expect(document.querySelector('[data-state]')).toBeNull();
    expect(document.querySelector('[data-total]')?.textContent).toBe('0clusters');
  });
});

describe('one Kafka cluster', () => {
  it('lists its topics, the internal ones behind their filter', async () => {
    const asked = draw('/clusters/shop/events?as=list');
    await drawn('[data-topic]');
    expect(asked.map((a) => a.method)).toEqual(['GET', 'POST']);
    expect(topics()).toHaveLength(10);
    expect(topics()).not.toContain('__consumer_offsets');
    fireEvent.click(document.querySelector('[data-part="internal"]') as Element);
    await waitFor(() => expect(topics()).toEqual(['__consumer_offsets']));
    fireEvent.click(document.querySelector('[data-part="under"]') as Element);
    await waitFor(() => expect(topics()).toEqual(['invoice.created', 'stock.level']));
  });

  it('says under-replicated, on the filter and on the topic', async () => {
    draw('/clusters/shop/events?as=list');
    await drawn('[data-topic]');
    expect(document.querySelector('[data-part="under"]')?.textContent).toBe('2Under-replicated');
    expect(document.querySelector('[data-topic="stock.level"]')?.textContent).toContain('2 under-replicated · KafkaTopic not ready');
    expect(document.body.textContent).not.toMatch(/out of sync/i);
  });

  it('draws them as a map where the surface is the size, and what has no size beside it', async () => {
    draw('/clusters/shop/events?as=map');
    await drawn('[data-topic-map]');
    const state = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    const own = state.topics.filter((t) => !t.internal);
    const flat = own.filter((t) => (t.bytes ?? 0) === 0);
    expect(document.querySelector('[data-treemap]')?.getAttribute('data-treemap')).toBe(String(own.length - flat.length));
    expect(all('[data-topic-flat]')).toHaveLength(flat.length);
    const on = () => screen.getByRole('group', { name: 'Topics as' }).querySelector('[aria-pressed="true"]')?.textContent;
    expect(on()).toBe('Map');
    fireEvent.click(document.querySelector('[data-choice="list"]') as Element);
    await waitFor(() => expect(topics()).toHaveLength(own.length));
    expect(on()).toBe('List');
    fireEvent.click(document.querySelector('[data-choice="map"]') as Element);
    await drawn('[data-topic-map]');
  });

  it('has no map to choose where no topic has a size', async () => {
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    draw('/clusters/shop/events', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, topics: s.topics.map((t) => ({ ...t, bytes: null })) } });
    await drawn('[data-topic]');
    expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Map' }).disabled).toBe(true);
    expect(screen.getByRole<HTMLButtonElement>('button', { name: 'List' }).disabled).toBe(false);
  });

  it('keeps every topic that has something to say on the map, and counts what it leaves out', async () => {
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    const like = s.topics.find((t) => !t.internal && t.under === 0 && t.offline === 0 && t.unread === undefined);
    if (like === undefined) throw new Error('the fixture holds no calm topic');
    const many = Array.from({ length: 200 }, (_, i) => ({ ...like, name: `t-${String(i)}`, bytes: 1000 - i, under: i === 199 ? 1 : 0 }));
    draw('/clusters/shop/events?as=map', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, topics: many, totals: { unread: 0, topics: 200, internal: 0, under: 1, offline: 0 } } });
    await drawn('[data-more-topics]');
    expect(document.querySelector('[data-treemap]')?.getAttribute('data-treemap')).toBe('81');
    expect(document.querySelector('[data-more-topics]')?.textContent).toBe('+119');
  });

  it('names every topic that is offline or under-replicated, however small, the worst first', async () => {
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    const like = s.topics.find((t) => !t.internal && t.under === 0 && t.offline === 0 && t.unread === undefined);
    if (like === undefined) throw new Error('the fixture holds no calm topic');
    // One hundred under-replicated and large, one offline of a single byte.
    const many = [...Array.from({ length: 300 }, (_, i) => ({ ...like, name: `t-${String(i)}`, bytes: 1_000_000 - i, under: i < 100 ? 2 : 0 })), { ...like, name: 'tiny', bytes: 1, offline: 1 }];
    const answers: Record<string, unknown> = { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, topics: many, totals: { unread: 0, topics: 301, internal: 0, under: 100, offline: 1 } } };
    draw('/clusters/shop/events?as=map', answers);
    await drawn('[data-small-area]');
    expect(document.querySelector('[data-small-area]')?.getAttribute('data-small-area')).toBe('tiny');
    expect(document.querySelector('[data-small-area="tiny"]')?.textContent).toBe('tiny1 offline');
    expect(document.querySelector('[data-small-area="tiny"] a')?.getAttribute('href')).toContain('/topics/tiny');
    // What is not named is a number that leads to the list.
    expect(all('[data-small-area]')).toHaveLength(24);
    expect(document.querySelector('[data-treemap]')?.className).not.toContain('grayscale');
    expect(document.querySelector('[data-sort]')).toBeNull();
    answers[`${EVENTS}/brokers`] = json({ code: 'unreachable', message: 'no answer' }, 502);
    await act(() => client.refetchQueries());
    await waitFor(() => expect(document.querySelector('[data-treemap]')?.className).toContain('grayscale'));
    fireEvent.click(document.querySelector('[data-more-small]') as Element);
    await waitFor(() => expect(topics().length).toBeGreaterThan(24));
  });

  it('draws a few brokers as a line each, and many as a cell each with their lines behind a tab', async () => {
    draw('/clusters/shop/events');
    await drawn('[data-broker="1"] [data-pod]');
    expect(document.querySelector('[data-tab="brokers"]')).toBeNull();
    cleanup();
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    const [one] = s.brokers;
    if (one === undefined) throw new Error('the fixture holds no broker');
    const brokers = Array.from({ length: 40 }, (_, i) => ({ ...one, id: i, pod: `events-main-${String(i)}` }));
    draw('/clusters/shop/events', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, brokers } });
    await drawn('[data-brokers="40"] [data-field-group="7"]');
    fireEvent.click(document.querySelector('[data-tab="brokers"]') as Element);
    await drawn('[data-broker="7"]');
    expect(document.querySelector('[data-broker="7"]')?.textContent).toContain('events-main-7');
  });

  it('lists first what is wrong, the worst before, then by name or by size when asked', async () => {
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    const calm = s.topics.find((t) => !t.internal && topicLevel(t) === 'ok');
    if (calm === undefined) throw new Error('the fixture holds no calm topic');
    const list = [{ ...calm, name: 'a', bytes: 5 }, { ...calm, name: 'b', bytes: 9 }, { ...calm, name: 'c', bytes: 1, under: 1 }, { ...calm, name: 'd', bytes: 2, offline: 1 }];
    draw('/clusters/shop/events', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, topics: list } });
    await drawn('[data-topic]');
    expect(topics()).toEqual(['d', 'c', 'a', 'b']);
    const order = async (k: string, names: string[]) => {
      fireEvent.click(document.querySelector('[data-sort]') as Element);
      await waitFor(() => expect(document.querySelector('[data-sort]')?.getAttribute('data-sort')).toBe(k));
      expect(topics()).toEqual(names);
    };
    await order('name', ['a', 'b', 'c', 'd']);
    await order('size', ['b', 'a', 'd', 'c']);
    await order('state', ['d', 'c', 'a', 'b']);
  });

  it('keeps the order an address asks for', async () => {
    draw('/clusters/shop/events?sort=size');
    await drawn('[data-topic]');
    expect(topics()[0]).toBe('order.confirmed');
  });

  it('counts at least as many where a topic was not read for it, and lists those that were not', async () => {
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    const one = s.topics.find((t) => t.under > 0);
    if (one === undefined) throw new Error('the fixture holds no topic under-replicated');
    const denied = { ...one, name: 'denied', under: 0, unread: { code: 'denied', message: 'no' } };
    draw('/clusters/shop/events', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, topics: [one, denied], totals: { unread: 1, topics: 2, internal: 0, under: 1, offline: 0 } } });
    await drawn('[data-topic]');
    expect(counts()).toEqual(['2', '≥1 under', '1 unread']);
    fireEvent.click(document.querySelector('[data-part="unread"]') as Element);
    await waitFor(() => expect(topics()).toEqual(['denied']));
  });

  it('says of a topic that was not read that its KafkaTopic is not ready too, and names it on hover', async () => {
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    const one = { ...(s.topics[0] as State['topics'][number]), name: 'denied', internal: false, offline: 0, under: 0, declared: { name: 'denied-topic', ready: false }, unread: { code: 'denied', message: 'no' } };
    draw('/clusters/shop/events', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, topics: [one] } });
    await drawn('[data-topic="denied"]');
    expect(document.querySelector('[data-topic="denied"]')?.textContent).toContain('Not read · KafkaTopic not ready');
    expect(document.querySelector('[data-topic="denied"] [title="KafkaTopic denied-topic"]')?.textContent).toBe('KafkaTopic not ready');
  });

  it('says on the map too that a topic was not read and that its KafkaTopic is not ready', async () => {
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    // The map is drawn where a topic has a size.
    const sized = { ...(s.topics[0] as State['topics'][number]), name: 'read', internal: false, bytes: 1000 };
    const one = { ...(s.topics[0] as State['topics'][number]), name: 'denied', internal: false, offline: 0, under: 0, bytes: null, declared: { name: 'denied-topic', ready: false }, unread: { code: 'denied', message: 'no' } };
    draw('/clusters/shop/events?as=map', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, topics: [sized, one] } });
    await drawn('[data-topic-flat="denied"]');
    expect(document.querySelector('[data-topic-flat="denied"] a')?.getAttribute('title')).toMatch(/^Not read: .+ · KafkaTopic not ready$/);
  });

  it('says so of one that has a size too', async () => {
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    const one = { ...(s.topics[0] as State['topics'][number]), name: 'denied', internal: false, offline: 0, under: 0, bytes: 1000, unread: { code: 'denied', message: 'no' } };
    // The map draws its tiles in the width it is given.
    const room = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 0, 900, 300));
    try {
      draw('/clusters/shop/events?as=map', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, topics: [one] } });
      await drawn('[data-treemap] [data-area] a');
      expect(document.querySelector('[data-treemap] [data-area] a')?.getAttribute('title')).toMatch(/^denied · Not read: ./);
    } finally {
      room.mockRestore();
    }
  });

  it('draws the state of its cluster, each broker once they answer, and every listener', async () => {
    const d = kafkaAnswers('demo')[EVENTS] as Detail;
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    const marked = () => all('header [data-tower] [data-plate]').map((e) => e.getAttribute('data-plate'));
    draw('/clusters/shop/events', { [EVENTS]: { ...d, listener: null, cluster: { ...d.cluster, health: 'notReady', reason: 'No quorum.', brokers: 2 } } });
    await drawn('header [data-health="notReady"] [data-mark="bad"]');
    // No broker is blamed for it, and none is said to be fine.
    expect(marked()).toEqual(['unknown', 'unknown']);
    cleanup();
    draw('/clusters/shop/events', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, brokers: s.brokers.map((b) => (b.id === 0 ? { ...b, registered: false } : b)) } });
    await drawn('[data-broker="0"]');
    // Drawn from the bottom up.
    expect(marked()).toEqual(['warn', 'ok', 'bad']);
    expect(all('[data-listener]').map((e) => e.textContent)).toEqual(['plain 9092', 'tls 9093 TLS tls', 'scram 9094 TLS scram-sha-512']);
    expect(all('[data-listener][data-used]').map((e) => e.getAttribute('data-listener'))).toEqual(['plain']);
    expect(document.querySelector('[data-broker="1"]')?.textContent).toContain('events-main-1');
  });

  it('says in its head the namespace, the version and the state, and why a listener is refused on hover', async () => {
    const d = kafkaAnswers('demo')[EVENTS] as Detail;
    const listeners = d.cluster.listeners.map((l) => (l.name === 'tls' ? { ...l, refused: 'unverified' as const } : l));
    draw('/clusters/shop/events', { ...kafkaAnswers('demo'), [EVENTS]: { ...d, cluster: { ...d.cluster, listeners } } });
    await drawn('[data-broker="0"]');
    const head = document.querySelector('header')?.textContent;
    expect(head).toContain('shop');
    expect(head).toContain('Kafka 4.4.0');
    expect(document.querySelector('header [data-health]')?.textContent).toBe('Ready');
    expect(document.querySelector('[data-listener="tls"]')?.getAttribute('title')).toBe('No certificate published: no credentials are sent');
    expect(document.querySelector('[data-listener="plain"]')?.getAttribute('title')).toBe('The listener this page reads through');
  });

  it("gives a broker's rack and what is taken of its disk, at least what was read where topics were not", async () => {
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    const GIB = 1024 ** 3;
    const brokers = s.brokers.map((b) => ({ ...b, disk: b.id === 1 ? { used: 3 * GIB, total: null, usable: null } : { used: GIB, total: 100 * GIB, usable: 60 * GIB } }));
    const lines = { ...s, brokers, totals: { ...s.totals, unread: 1 } };
    draw('/clusters/shop/events', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: lines });
    await drawn('[data-broker="0"]');
    const line = (id: number) => document.querySelector(`[data-broker="${String(id)}"]`)?.textContent.replaceAll('\u00a0', ' ');
    expect(line(0)).toContain('zone-a');
    expect(line(0)).toMatch(/(?<!≥ )40(\.0)? GiB \/ 100(\.0)? GiB$/);
    // Its size is not known: what its topics hold is all there is, and some were not read.
    expect(line(1)).toContain('zone-b');
    expect(line(1)).toMatch(/≥ 3(\.0)? GiB$/);
  });

  it('marks a topic no KafkaTopic declares, where the others have one', async () => {
    draw('/clusters/shop/events');
    await drawn('[data-topic]');
    expect(all('[data-topic]').filter((e) => e.textContent.includes('No KafkaTopic')).map((e) => e.getAttribute('data-topic'))).toEqual(['tmp-replay-orders']);
  });

  it('lets go of the sort on the way back to the map', async () => {
    draw('/clusters/shop/events?as=list&sort=size');
    await drawn('[data-topic]');
    fireEvent.click(document.querySelector('[data-choice="map"]') as Element);
    await drawn('[data-topic-map]');
    fireEvent.click(document.querySelector('[data-choice="list"]') as Element);
    await drawn('[data-topic]');
    expect(topics()[0]).not.toBe('order.confirmed');
  });

  it('says what is wrong with a topic that has no size', async () => {
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    const one = s.topics.find((t) => !t.internal && (t.bytes ?? 0) > 0);
    if (one === undefined) throw new Error('the fixture holds no topic with a size');
    const bare = { ...one, under: 0, offline: 0, bytes: null, disk: null };
    draw('/clusters/shop/events?as=map', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, topics: [one, { ...bare, name: 'quiet' }, { ...bare, name: 'gone', offline: 1 }] } });
    await drawn('[data-topic-flat]');
    expect(all('[data-topic-flat]').map((e) => e.textContent)).toEqual(['gone1 offline', 'quiet—']);
  });

  it('names the broker that was not read, and leaves what it holds unknown', async () => {
    draw('/clusters/shop/events?as=list', kafkaUnreadAnswers('demo'));
    await drawn('[data-topic]');
    expect(document.querySelector('[data-notes]')?.textContent).toContain('Broker 2: You may not port-forward');
    expect(document.querySelector('[data-topic="order.confirmed"]')?.textContent).toContain('—');
    await drawn('[data-broker="2"]');
    expect(document.querySelector('[data-broker="2"]')?.textContent).toContain('Not read');
    expect(document.querySelector('[data-broker="1"]')?.textContent).toContain('controller');
  });

  it('names a controller that is a node of its own, and none it was not told of', async () => {
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    draw('/clusters/shop/events?tab=brokers', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, controller: 8 } });
    await drawn('[data-controller="8"]');
    cleanup();
    draw('/clusters/shop/events?tab=brokers', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, controller: null } });
    await drawn('[data-broker="1"]');
    expect(document.body.textContent).not.toMatch(/controller/i);
  });

  it("fills a broker's bar in the color of its disk, where there are too many to draw whole", async () => {
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    const [one] = s.brokers;
    if (one === undefined) throw new Error('the fixture holds no broker');
    const used = (id: number) => (id === 1 ? 80 : id === 2 ? 95 : 10);
    const brokers = Array.from({ length: 14 }, (_, id) => ({ ...one, id, ready: id !== 3, disk: { used: used(id), total: 100, usable: 100 - used(id) } }));
    draw('/clusters/shop/events?tab=brokers', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, brokers } });
    await drawn('li[data-broker="3"]');
    const color = (id: number) => document.querySelector<HTMLElement>(`li[data-broker="${String(id)}"] .h-1\\.5 > span`)?.style.background;
    // The pod of the last is not ready, and its disk is fine.
    expect([0, 1, 2, 3].map(color)).toEqual(['var(--color-ok)', 'var(--color-warn)', 'var(--color-bad)', 'var(--color-ok)']);
  });

  it('draws a stopped broker once, as not registered', async () => {
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    const brokers = s.brokers.map((b) => (b.id === 2 ? { ...b, registered: false, disk: null, unread: { code: 'not_registered', message: 'Broker 2 is not registered.' } } : b));
    draw('/clusters/shop/events?tab=brokers', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, brokers } });
    await drawn('[data-broker="2"]');
    const card = document.querySelector('[data-broker="2"]')?.textContent;
    expect(card).toContain('Not registered');
    expect(card).not.toContain('Not read');
  });

  it('asks no broker when every listener asks for credentials', async () => {
    const d = kafkaAnswers('demo')[EVENTS] as Detail;
    const asked = draw('/clusters/shop/events?as=list', { [EVENTS]: { ...d, listener: null } });
    await drawn('[data-state="no-listener"]');
    expect(asked).toHaveLength(1);
    expect((document.querySelector('[data-refresh]') as HTMLButtonElement).disabled).toBe(true);
  });

  it.each([
    ['groups', '/clusters/shop/events?tab=groups', '[data-group]', [`${EVENTS}/brokers`, `${EVENTS}/groups`]],
    ['ACLs', '/clusters/shop/events?tab=acls', '[data-principal]', [`${EVENTS}/acls`, `${EVENTS}/brokers`]],
    ['topics', '/clusters/shop/events', '[data-topic]', [`${EVENTS}/brokers`]],
    ['groups of a topic', '/clusters/shop/events/topics/invoice.created?tab=groups', '[data-group]', [`${EVENTS}/groups`, `${EVENTS}/topic`]],
    ['partitions of a topic', '/clusters/shop/events/topics/invoice.created', '[data-partition]', [`${EVENTS}/topic`]],
  ])('has one Refresh over the %s, which reads the page and the open tab', async (_, path, row, reads) => {
    const asked = draw(path);
    await drawn(row);
    const refresh = () => screen.getByRole<HTMLButtonElement>('button', { name: 'Refresh' });
    await waitFor(() => expect(refresh().disabled).toBe(false));
    asked.length = 0;
    fireEvent.click(refresh());
    await waitFor(() => expect(asked).toHaveLength(reads.length));
    await waitFor(() => expect(refresh().disabled).toBe(false));
    expect(asked.map((a) => a.path).sort()).toEqual(reads);
  });

  it('does not read a tab that was left', async () => {
    const asked = draw('/clusters/shop/events?tab=groups');
    await drawn('[data-group]');
    fireEvent.click(document.querySelector('[data-tab="acls"]') as Element);
    await drawn('[data-principal]');
    const refresh = () => screen.getByRole<HTMLButtonElement>('button', { name: 'Refresh' });
    await waitFor(() => expect(refresh().disabled).toBe(false));
    asked.length = 0;
    fireEvent.click(refresh());
    await waitFor(() => expect(asked).toHaveLength(2));
    await waitFor(() => expect(refresh().disabled).toBe(false));
    expect(asked.map((a) => a.path).sort()).toEqual([`${EVENTS}/acls`, `${EVENTS}/brokers`]);
  });

  it('does not read a tab that was closed for the topics, which have no read of their own', async () => {
    const asked = draw('/clusters/shop/events?tab=groups');
    await drawn('[data-group]');
    fireEvent.click(document.querySelector('[data-tab="topics"]') as Element);
    await drawn('[data-topic]');
    const refresh = () => screen.getByRole<HTMLButtonElement>('button', { name: 'Refresh' });
    await waitFor(() => expect(refresh().disabled).toBe(false));
    asked.length = 0;
    fireEvent.click(refresh());
    await waitFor(() => expect(asked).not.toHaveLength(0));
    await waitFor(() => expect(refresh().disabled).toBe(false));
    expect(asked.map((a) => a.path)).toEqual([`${EVENTS}/brokers`]);
  });

  it.each([
    ['cluster', '/clusters/shop/events?tab=groups', `${EVENTS}/brokers`],
    ['topic', '/clusters/shop/events/topics/invoice.created?tab=groups', `${EVENTS}/topic`],
  ])('keeps the Refresh of a %s busy until its tab is read too', async (_, path, page) => {
    const answers: Record<string, unknown> = { ...kafkaAnswers('demo') };
    const groups = answers[`${EVENTS}/groups`];
    const asked = draw(path, answers);
    await drawn('[data-group]');
    const refresh = () => screen.getByRole<HTMLButtonElement>('button', { name: 'Refresh' });
    await waitFor(() => expect(refresh().disabled).toBe(false));
    let keep: (v: unknown) => void = () => undefined;
    answers[`${EVENTS}/groups`] = new Promise((done) => (keep = done));
    asked.length = 0;
    fireEvent.click(refresh());
    await waitFor(() => expect(asked).toHaveLength(2));
    await waitFor(() => expect(client.isFetching()).toBe(1));
    expect(asked.map((a) => a.path)).toContain(page);
    expect(refresh().disabled).toBe(true);
    await act(async () => {
      keep(groups);
      await Promise.resolve();
    });
    await waitFor(() => expect(refresh().disabled).toBe(false));
  });

  it.each([
    ['groups=empty', '?tab=groups&groups=empty', '[data-group]', 'empty', 1],
    ['rules=denied', '?tab=acls&rules=denied', '[data-rule]', 'denied', 1],
    ['rules=undeclared', '?tab=acls&rules=undeclared', '[data-rule]', 'undeclared', 1],
  ])('opens on the filter of an address with %s', async (_, search, row, part, n) => {
    draw(`/clusters/shop/events${search}`);
    await drawn(row);
    expect(all(row)).toHaveLength(n);
    expect(document.querySelector(`[data-part="${part}"]`)?.getAttribute('aria-pressed')).toBe('true');
  });

  it('says when TLS could not be checked, and only then', async () => {
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    draw('/clusters/shop/events?as=list', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, via: { listener: 'tls', tls: true, verified: false } } });
    await screen.findByText('TLS unverified');
    cleanup();
    draw('/clusters/shop/events?as=list');
    await drawn('[data-topic]');
    expect(screen.queryByText('TLS unverified')).toBeNull();
  });
});

describe('a refresh that fails', () => {
  it.each([
    ['one Kafka cluster', '/clusters/shop/events?tab=brokers', `${EVENTS}/brokers`, '[data-broker="1"]'],
    ['one topic', '/clusters/shop/events/topics/invoice.created', `${EVENTS}/topic`, '[data-partition="1"]'],
    ['the groups', '/clusters/shop/events?tab=groups', `${EVENTS}/groups`, '[data-group="billing-service"]'],
    ['the ACLs', '/clusters/shop/events?tab=acls', `${EVENTS}/acls`, '[data-rule="invoice."]'],
  ])('is said on %s, over what was read before', async (_, path, route, row) => {
    const answers: Record<string, unknown> = { ...kafkaAnswers('demo') };
    draw(path, answers);
    await drawn(row);
    expect(document.querySelector('[data-stale]')).toBeNull();
    const before = answers[route];
    answers[route] = json({ code: 'unreachable', message: 'events-main-0 did not answer on port 9092.' }, 502);
    fireEvent.click(document.querySelector('[data-refresh]') as Element);
    await drawn('[data-stale]');
    expect(document.querySelector('[data-stale]')?.textContent).toMatch(/Old: read at \d\d:\d\d:\d\d.*events-main-0 did not answer/);
    expect(document.querySelector(row)).not.toBeNull();
    if (row.startsWith('[data-broker')) {
      // What was read before is gray: the tower, the lines and the topics.
      expect(document.querySelector('header [data-tower]')?.hasAttribute('data-old')).toBe(true);
      expect(document.querySelector(row)?.closest('.grayscale')).not.toBeNull();
      expect(document.querySelector('[data-topic]')?.closest('.grayscale')).not.toBeNull();
    }
    answers[route] = before;
    fireEvent.click(document.querySelector('[data-refresh]') as Element);
    await waitFor(() => expect(document.querySelector('[data-stale]')).toBeNull());
  });
});

describe('what was not read', () => {
  it('leaves the filters counting every topic, listed or not', async () => {
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    draw('/clusters/shop/events?as=list', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, totals: { unread: 0, topics: 6000, internal: 4, under: 31, offline: 7 } } });
    await drawn('[data-topic]');
    expect(counts()).toEqual(['5996', '7 offline', '31 under', '4 internal']);
    expect(document.querySelector('[data-notes]')?.textContent).toContain('11 of 6,000 topics');
  });

  it('a topic the brokers did not describe has no size and no partitions, not zero', async () => {
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    const denied = { name: 'denied', internal: false, partitions: 0, replicas: 0, under: 0, offline: 0, bytes: null, disk: null, unread: { code: 'kafka_refused', message: 'The brokers did not describe this topic.' } };
    draw('/clusters/shop/events?as=list', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, topics: [denied], totals: { unread: 1, topics: 1, internal: 0, under: 0, offline: 0 } } });
    await drawn('[data-topic="denied"]');
    expect(counts()).toEqual(['1', '1 unread']);
    expect(document.querySelector('[data-topic="denied"]')?.textContent).toBe('deniedNot read——');
  });

  it('counts the topics an ACL may hide as a floor, on both pages', async () => {
    draw('/clusters/shop/events?as=list', kafkaTopicsHiddenAnswers('demo', 2));
    await drawn('[data-topic]');
    expect(document.querySelector('[data-notes]')?.textContent).toBe('An ACL may hide some topics');
    expect(document.querySelector('[data-tab="topics"]')?.textContent).toBe('Topics ≥ 2');
    expect(counts()).toEqual(['≥2']);
    await drawn('[data-broker="1"]');
    expect(document.querySelector('[data-broker="1"]')?.textContent).toMatch(/≥ 46 leaders≥ 137 replicas/);
    expect(document.querySelector('[data-notes]')?.textContent).toBe('An ACL may hide some topics');
    fireEvent.click(document.querySelector('[data-tab="acls"]') as Element);
    await drawn('[data-rule]');
    expect(document.body.textContent).not.toContain('may hide some topics');
  });

  it('does not say there is no topic where one may be hidden', async () => {
    draw('/clusters/shop/events?as=list', kafkaTopicsHiddenAnswers('demo', 0));
    await drawn('[data-notes]');
    expect(document.body.textContent).toContain('No topic seen.');
    expect(document.body.textContent).not.toContain('No topic.');
    cleanup();
    draw('/clusters/shop/events?as=list', kafkaAnswers('demo'));
    await drawn('[data-topic]');
    expect(document.body.textContent).not.toMatch(/≥|may hide/);
  });

  it('says which lists are cut', async () => {
    const answers = kafkaAnswers('demo');
    const d = answers[EVENTS] as Detail;
    draw('/clusters/shop/events?tab=brokers', {
      ...answers,
      [EVENTS]: { ...d, cluster: { ...d.cluster, cut: ['listeners', 'warnings'] } },
      [`${EVENTS}/brokers`]: { ...(answers[`${EVENTS}/brokers`] as State), brokersCut: true },
    });
    await drawn('[data-broker="1"]');
    expect(all('[data-notes] li').map((e) => e.textContent)).toEqual(['Not all listed: listeners, warnings', 'Only 3 brokers listed']);
    cleanup();
    const o = answers[BASE] as Overview;
    draw('', { ...answers, [BASE]: { ...o, clusters: o.clusters.map((c) => (c.name === 'events' ? { ...c, cut: ['listeners', 'warnings'], listeners: [] } : c)) } });
    await drawn('[data-kafka-card="shop/events"]');
    const tile = document.querySelector('[data-kafka-card="shop/events"]');
    expect(tile?.textContent).toContain('Partial · Not all listed: listeners, warnings');
    expect(tile?.closest('[title]')?.getAttribute('title') ?? tile?.querySelector('[title]')?.getAttribute('title')).toContain('— listeners');
    expect(document.querySelector('[data-kafka-card="billing/ledger"]')?.textContent).not.toContain('Partial');
  });

  it('names a stopped broker once', async () => {
    draw('/clusters/shop/events?tab=brokers', kafkaGoneAnswers('demo'));
    await drawn('[data-broker="1"]');
    expect(all('[data-notes] li').map((e) => e.textContent)).toEqual(['Broker 1 is not registered: it is stopped, or starting.']);
  });

  it('names three brokers at most, and counts the others', async () => {
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    const brokers = [0, 1, 2, 3, 4].map((id) => ({ id, ready: true, registered: true, leaders: 1, replicas: 1, disk: null, unread: { code: 'tunnel_failed', message: 'No tunnel.', detail: 'every tunnel you have is in use' } }));
    draw('/clusters/shop/events?as=list', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, brokers } });
    await drawn('[data-notes]');
    expect(all('[data-notes] li').map((e) => e.textContent)).toEqual([
      ...[0, 1, 2].map((id) => `Broker ${String(id)}: No tunnel. every tunnel you have is in use`),
      '+2 brokers not read',
    ]);
  });
});

describe('one topic', () => {
  it('is named in the body, and draws each copy of each partition', async () => {
    const asked = draw('/clusters/shop/events/topics/invoice.created');
    await drawn('[data-partition]');
    expect(asked).toEqual([{ method: 'POST', path: `${EVENTS}/topic`, body: '{"topic":"invoice.created"}' }]);
    expect(all('[data-partition]')).toHaveLength(12);
    expect(all('[data-replica="leader"]')).toHaveLength(12);
    expect(all('[data-replica="not in sync"]')).toHaveLength(2);
  });

  it('draws its own settings first, and hides a sensitive one', async () => {
    const path = `${EVENTS}/topic`;
    const t = kafkaAnswers('demo')[path] as { config: unknown[] };
    draw('/clusters/shop/events/topics/invoice.created?tab=config', {
      [path]: { ...t, config: [...t.config, { name: 'some.password', value: null, own: false, source: '', sensitive: true }] },
    });
    await drawn('[data-setting]');
    expect(document.querySelector('[data-setting="some.password"]')?.textContent).toContain('Hidden');
    expect(document.querySelector('[data-setting="retention.ms"]')?.textContent).toContain('604800000');
  });

  it('says where a setting comes from, and when its value was cut', async () => {
    const path = `${EVENTS}/topic`;
    const t = kafkaAnswers('demo')[path] as { config: unknown[] };
    const row = (name: string, source: string, over = {}) => ({ name, value: '1', own: false, source, sensitive: false, ...over });
    draw('/clusters/shop/events/topics/invoice.created?tab=config', {
      [path]: { ...t, configCount: 900, config: [row('a', 'STATIC_BROKER_CONFIG'), row('b', 'DEFAULT_CONFIG'), row('c', 'UNKNOWN', { cut: true })] },
    });
    await drawn('[data-setting]');
    expect(all('[data-setting]').map((e) => e.textContent)).toEqual(['a1broker', 'b1default', 'c1Cut—']);
    expect(document.querySelector('[data-notes]')?.textContent).toContain('3 of 900 settings');
  });

  it('that does not exist is absent', async () => {
    draw('/clusters/shop/events/topics/nowhere', { [`${EVENTS}/topic`]: json({ code: 'no_such_topic', message: 'There is no topic nowhere.' }, 404) });
    await drawn('[data-state="absent"]');
  });
});

it('a Kafka resource has a tile to its page', async () => {
  expect((await clusterShortcut({ cluster: 'demo', kind: 'kafkas.kafka.strimzi.io', namespace: 'shop', name: 'events' } as never))?.to).toBe('/c/demo/x/kafka/clusters/shop/events');
});

describe('the messages of a topic', () => {
  const ROUTE = `${EVENTS}/messages`;
  const page = '/clusters/shop/events/topics/invoice.created?tab=messages';
  const some = () => kafkaAnswers('demo')[ROUTE] as Page;
  const asks = (asked: Asked[]) => asked.filter((a) => a.path === ROUTE).map((a) => JSON.parse(a.body ?? '') as Record<string, unknown>);
  const notes = () => all('[data-notes] li').map((e) => e.textContent);

  it('are not asked for until their tab is opened', async () => {
    const asked = draw('/clusters/shop/events/topics/invoice.created');
    await drawn('[data-partition]');
    expect(asks(asked)).toEqual([]);
    fireEvent.click(document.querySelector('[data-tab="messages"]') as Element);
    await drawn('[data-message]');
    expect(asks(asked)).toEqual([{ topic: 'invoice.created', from: 'newest', at: [] }]);
  });

  it('go on from where the last page says, in the order it gave', async () => {
    const next = [
      { partition: 7, at: -1 },
      { partition: 4, at: 223_690 },
    ];
    const asked = draw(page, { ...kafkaAnswers('demo'), [ROUTE]: { ...some(), next } });
    await drawn('[data-more]');
    expect(document.querySelector('[data-more]')?.textContent).toBe('Older');
    fireEvent.click(document.querySelector('[data-more]') as Element);
    await waitFor(() => expect(asks(asked)).toHaveLength(2));
    expect(asks(asked)[1]).toEqual({ topic: 'invoice.created', from: 'newest', at: next });
  });

  it('asked again start from the first page', async () => {
    const asked = draw(page);
    await drawn('[data-message]');
    fireEvent.change(screen.getByLabelText('Search in keys and values'), { target: { value: 'INV' } });
    fireEvent.click(document.querySelector('[data-read]') as Element);
    await waitFor(() => expect(asks(asked)).toHaveLength(2));
    await drawn('[data-message]');
    fireEvent.click(document.querySelector('[data-read]') as Element);
    await waitFor(() => expect(asks(asked)).toHaveLength(3));
    expect(asks(asked).slice(1)).toEqual([1, 2].map(() => ({ topic: 'invoice.created', from: 'newest', search: 'INV', at: [] })));
    expect(window.location.href).not.toContain('INV');
  });

  it('draw a deletion and an empty value as two things', async () => {
    draw(page);
    await drawn('[data-message]');
    const value = (id: string) => document.querySelector(`[data-message="${id}"] [data-value]`)?.textContent;
    expect(value('9/232031')).toBe('Deleted');
    expect(value('11/233932')).toBe('Empty');
  });

  it('say what stopped them, what was skipped, and which broker gave nothing', async () => {
    draw(page, kafkaSearchAnswers('demo'));
    await drawn('[data-message]');
    expect(document.querySelector('[data-messages]')?.textContent).toMatch(/2 shown.*50,000 read.*Stopped: message limit/);
    expect(notes()).toEqual(['Broker 2: You may not port-forward to shop/events-main-2.', 'Partition 7: offsets 228101–228164 skipped, batch too large']);
  });

  it('name three skipped batches at most, and count the others', async () => {
    const skipped = [1, 2, 3, 4, 5].map((n) => ({ partition: 0, first: n * 10, last: n * 10 + 9 }));
    draw(page, { ...kafkaAnswers('demo'), [ROUTE]: { ...some(), skipped } });
    await drawn('[data-message]');
    expect(notes()).toHaveLength(4);
    expect(notes()[3]).toBe('+2 batches skipped');
  });

  it('keep saying which partition stopped on an earlier page', async () => {
    const answers: Record<string, unknown> = { ...kafkaAnswers('demo'), [ROUTE]: { ...some(), partitions: { 3: { code: 'batch_corrupt', message: 'A batch of this partition does not read.' } } } };
    const asked = draw(page, answers);
    await drawn('[data-more]');
    answers[ROUTE] = { ...some(), messages: [], next: [] };
    fireEvent.click(document.querySelector('[data-more]') as Element);
    await waitFor(() => expect(asks(asked)).toHaveLength(2));
    await waitFor(() => expect(document.querySelector('[data-more]')).toBeNull());
    expect(notes()).toEqual(['Partition 3: A batch of this partition does not read.']);
  });

  it('stop saying that a leader was moving once its partition was asked again', async () => {
    const moving = { 3: { code: 'kafka_refused', message: 'This partition has no leader.' } };
    const answers: Record<string, unknown> = { ...kafkaAnswers('demo'), [ROUTE]: { ...some(), messages: [], next: [{ partition: 3, at: 12 }], partitions: moving } };
    draw(page, answers);
    await drawn('[data-more]');
    expect(document.querySelector('[data-more]')?.textContent).toBe('Retry');
    expect(notes()).toEqual(['Partition 3: This partition has no leader.']);
    answers[ROUTE] = { ...some(), next: [] };
    fireEvent.click(document.querySelector('[data-more]') as Element);
    await drawn('[data-message]');
    expect(notes()).toEqual([]);
  });

  it('draw a time no date holds, and the messages beside it', async () => {
    const [one, two] = some().messages as [Page['messages'][0], Page['messages'][0]];
    draw(page, { ...kafkaAnswers('demo'), [ROUTE]: { ...some(), messages: [{ ...one, timestamp: 1.7e18 }, { ...two, timestamp: -1 }] } });
    await drawn('[data-message]');
    expect(all('[data-message]').map((e) => e.querySelector('span')?.textContent)).toEqual(['Not a date', '—']);
  });

  it('keep the form and what was asked after a failure', async () => {
    const answers: Record<string, unknown> = { ...kafkaAnswers('demo') };
    const asked = draw(page, answers);
    await drawn('[data-message]');
    answers[ROUTE] = json({ code: 'unreachable', message: 'No broker answered.' }, 502);
    fireEvent.change(screen.getByLabelText('Search in keys and values'), { target: { value: 'INV' } });
    fireEvent.click(document.querySelector('[data-read]') as Element);
    await waitFor(() => expect(document.body.textContent).toContain('No broker answered.'));
    expect(screen.getByLabelText<HTMLInputElement>('Search in keys and values').value).toBe('INV');
    answers[ROUTE] = some();
    fireEvent.change(screen.getByLabelText('Search in keys and values'), { target: { value: '' } });
    fireEvent.click(document.querySelector('[data-read]') as Element);
    await drawn('[data-message]');
    expect(asks(asked).map((a) => a.search)).toEqual([undefined, 'INV', undefined]);
  });

  it('are never those of another topic, however it was left', async () => {
    const topic = kafkaAnswers('demo')[`${EVENTS}/topic`] as object;
    const names: string[] = [];
    vi.stubGlobal('fetch', (input: string, init: RequestInit) => {
      const asked = JSON.parse(typeof init.body === 'string' ? init.body : '{}') as { topic: string };
      if (!input.endsWith('/messages')) return Promise.resolve(json({ ...topic, name: asked.topic }));
      names.push(asked.topic);
      return Promise.resolve(json({ ...some(), topic: asked.topic }));
    });
    const at = (name: string) => `/c/demo/x/kafka/clusters/shop/events/topics/${name}?tab=messages`;
    const router = createMemoryRouter([{ path: '/c/:cluster/x/kafka/clusters/:namespace/:name/topics/:topic', Component: TopicPage }], { initialEntries: [at('one'), at('two')] });
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })}>
        <RouterProvider router={router} />
      </QueryClientProvider>,
    );
    await waitFor(() => expect(names).toEqual(['two']));
    await act(() => router.navigate(-1));
    await waitFor(() => expect(names).toEqual(['two', 'one']));
    // The topic itself is known now: nothing but its name tells the page it changed.
    await act(() => router.navigate(1));
    await waitFor(() => expect(names).toEqual(['two', 'one', 'two']));
  });

  it('are not said to be none where a broker gave nothing', async () => {
    const why = { code: 'unreachable', message: 'events-main-1 did not answer on port 9092.' };
    draw(page, { ...kafkaAnswers('demo'), [ROUTE]: { ...some(), messages: [], next: [], unread: { 1: why } } });
    await waitFor(() => expect(notes()).toHaveLength(1));
    expect(document.querySelector('[data-empty]')).toBeNull();
    cleanup();
    draw(page, { ...kafkaAnswers('demo'), [ROUTE]: { ...some(), messages: [], next: [], skipped: [{ partition: 0, first: 5, last: 20 }] } });
    await waitFor(() => expect(notes()).toHaveLength(1));
    expect(document.querySelector('[data-empty]')).toBeNull();
    cleanup();
    draw(page, { ...kafkaAnswers('demo'), [ROUTE]: { ...some(), messages: [], next: [] } });
    await drawn('[data-empty]');
  });

  it('say how much of a cut value is there, and that a key is empty', async () => {
    const one = some().messages[0] as Page['messages'][0];
    draw(page, { ...kafkaAnswers('demo'), [ROUTE]: { ...some(), messages: [{ ...one, key: '', keySize: 0, value: btoa('x'.repeat(2048)), valueSize: 1 << 20 }] } });
    await drawn('[data-message]');
    expect(document.querySelector('[data-key]')?.textContent).toBe('Empty');
    fireEvent.click(document.querySelector('[data-message] button') as Element);
    expect(screen.getByRole('region', { name: 'Value' }).textContent).toContain('2.0 KiB of 1.0 MiB');
    expect(screen.getByRole('region', { name: 'Key' }).textContent).not.toContain(' of ');
  });

  it('are not asked for from a date the server refuses', async () => {
    draw(page);
    await drawn('[data-message]');
    fireEvent.change(screen.getByLabelText('From'), { target: { value: 'time' } });
    const date = (value: string) => {
      fireEvent.change(screen.getByLabelText('Date'), { target: { value } });
      return document.querySelector<HTMLButtonElement>('[data-read]')?.disabled;
    };
    expect([date('1969-06-01T00:00:00'), date('2026-06-01T00:00:00')]).toEqual([true, false]);
  });

  it('go on, and do not retry, beside a partition that is over', async () => {
    const over = { 0: { code: 'batch_corrupt', message: 'A batch of this partition does not read.' } };
    draw(page, { ...kafkaAnswers('demo'), [ROUTE]: { ...some(), messages: [], stopped: 'bytes', partitions: over, next: [{ partition: 1, at: 5 }] } });
    await drawn('[data-more]');
    expect(document.querySelector('[data-more]')?.textContent).toBe('Older');
  });

  it('offer to retry when only silent brokers are left', async () => {
    draw(page, { ...kafkaAnswers('demo'), [ROUTE]: { ...some(), messages: [], unread: { 1: { code: 'unreachable', message: 'events-main-1 did not answer on port 9092.' } } } });
    await drawn('[data-more]');
    expect(document.querySelector('[data-more]')?.textContent).toBe('Retry');
  });

  it('are read on the way back from the settings that turned them on', async () => {
    let answers = kafkaClosedAnswers('demo', (status, body) => json(body, status));
    vi.stubGlobal('fetch', (input: string) => {
      const answer = answers[new URL(input, 'http://kubetower.test').pathname];
      return Promise.resolve(answer instanceof Response ? answer.clone() : json(answer));
    });
    const router = createMemoryRouter([{ path: '/c/:cluster/x/kafka/clusters/:namespace/:name/topics/:topic', Component: TopicPage }, { path: '/settings/extra', element: null }], { initialEntries: [`/c/demo/x/kafka${page}`] });
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })}>
        <RouterProvider router={router} />
      </QueryClientProvider>,
    );
    await drawn('[data-extra-settings]');
    fireEvent.click(document.querySelector('[data-extra-settings]') as Element);
    await waitFor(() => expect(router.state.location.pathname).toBe('/settings/extra'));
    answers = kafkaAnswers('demo');
    await act(() => router.navigate(-1));
    await drawn('[data-message]');
  });

  it('are absent where the setting is off, and have no tab on an internal topic', async () => {
    draw(page, kafkaClosedAnswers('demo', (status, body) => json(body, status)));
    await drawn('[data-code="messages_off"] [data-extra-settings]');
    expect(document.querySelector('[data-extra-settings]')?.getAttribute('href')).toBe('/settings/extra?cluster=demo&extra=kafka');
    cleanup();
    draw(page, kafkaClosedAnswers('demo', (status, body) => json(body, status), true));
    await waitFor(() => expect(document.querySelector('[data-code="messages_off"]')?.textContent).toContain('KT_KAFKA_MESSAGES'));
    expect(document.querySelector('[data-extra-settings]')).toBeNull();
    cleanup();
    const t = kafkaAnswers('demo')[`${EVENTS}/topic`] as object;
    draw(page, { ...kafkaAnswers('demo'), [`${EVENTS}/topic`]: { ...t, internal: true } });
    await drawn('[data-partition]');
    expect(document.querySelector('[data-tab="messages"]')).toBeNull();
  });
});

const groups = () => all('[data-group]').map((e) => e.getAttribute('data-group'));
const GROUPS = kafkaAnswers('demo')[`${EVENTS}/groups`] as Groups;
const GROUP = kafkaAnswers('demo')[`${EVENTS}/group`] as GroupDetail;

describe('the consumer groups', () => {
  it('are not asked for until their tab is opened', async () => {
    const asked = draw('/clusters/shop/events?as=list');
    await drawn('[data-topic]');
    expect(asked.some((a) => a.path.endsWith('/groups'))).toBe(false);
    fireEvent.click(screen.getByRole('tab', { name: /Groups/ }));
    await drawn('[data-group]');
    expect(asked.filter((a) => a.path.endsWith('/groups')).map((a) => [a.method, a.body])).toEqual([['POST', '{}']]);
  });

  it('come with the furthest behind first, one of unknown lag last and with a dash', async () => {
    draw('/clusters/shop/events?tab=groups');
    await drawn('[data-group]');
    expect(groups()).toEqual(['nightly-export', 'billing-service', 'search-indexer', 'mail-sender', 'stock-projection']);
    const lag = (id: string) => document.querySelector(`[data-group="${id}"] [data-lag]`)?.textContent;
    expect(lag('stock-projection')).toBe('—+12 ?');
    expect(lag('mail-sender')).toBe('0');
    expect(lag('billing-service')).toContain('+2 ?');
    fireEvent.click(document.querySelector('[data-sort]') as Element);
    await waitFor(() => expect(groups()[0]).toBe('billing-service'));
    fireEvent.click(document.querySelector('[data-part="empty"]') as Element);
    await waitFor(() => expect(groups()).toEqual(['nightly-export']));
  });

  it('on a topic are asked for that topic', async () => {
    const asked = draw('/clusters/shop/events/topics/invoice.created?tab=groups');
    await drawn('[data-group]');
    expect(asked.find((a) => a.path.endsWith('/groups'))?.body).toBe('{"topic":"invoice.created"}');
  });

  it('that were not all read say so, and name the one that was not', async () => {
    draw('/clusters/shop/events?tab=groups', kafkaGroupsUnreadAnswers('demo'));
    await drawn('[data-group]');
    expect(counts()[0]).toBe('≥6');
    expect(document.querySelector('[data-group="mail-sender"]')?.textContent).toContain('Not read');
    expect(document.querySelector('[data-group="mail-sender"] [data-lag]')?.textContent).toBe('—');
    expect(document.body.textContent).toContain('An ACL may hide some groups');
    expect(document.body.textContent).toContain('1 group reads a topic not seen here: deleted, or hidden by an ACL');
    expect(document.body.textContent).toContain('Broker 2');
  });

  it('are said to be none only where that is known', async () => {
    draw('/clusters/shop/events?tab=groups', kafkaNoGroupAnswers('demo', true));
    await drawn('[data-empty="none"]');
    expect(document.body.textContent).toContain('No consumer group.');
    cleanup();
    draw('/clusters/shop/events?tab=groups', kafkaNoGroupAnswers('demo', false));
    await drawn('[data-empty="unknown"]');
    expect(document.body.textContent).not.toContain('No consumer group.');
  });

  it('are named when their members are not read, and share groups counted', async () => {
    const streams = { ...GROUP.group, id: 'word-count', protocol: 'streams' as const, state: undefined, members: 0, membersUnread: true };
    draw('/clusters/shop/events?tab=groups', { ...kafkaAnswers('demo'), [`${EVENTS}/groups`]: { ...GROUPS, groups: [streams], total: 1, share: 2 } });
    await drawn('[data-group="word-count"]');
    expect(document.querySelector('[data-group]')?.textContent).toContain('Streams—');
    expect(document.querySelector('[data-group]')?.textContent).not.toContain('0 members');
    // A group whose members were not read is not one without a member.
    expect(counts()).toEqual(['1', '1 behind']);
    expect(document.body.textContent).toContain('2 share groups not listed');
    cleanup();
    draw('/clusters/shop/events/group?id=word-count&tab=members', { ...kafkaAnswers('demo'), [`${EVENTS}/group`]: { ...GROUP, group: streams, members: [] } });
    await drawn('[data-empty]');
    expect(document.body.textContent).toContain('Members not read');
    expect(document.body.textContent).not.toContain('No member.');
  });

  it('count what is listed of them all', async () => {
    draw('/clusters/shop/events?tab=groups', { ...kafkaAnswers('demo'), [`${EVENTS}/groups`]: { ...GROUPS, total: 1200, past: 200, complete: false, offline: 3, unplaced: true } });
    await drawn('[data-group]');
    expect(document.body.textContent).toContain('Limit reached: 1,000 of 1,200 groups read');
    expect(document.body.textContent).toContain('__consumer_offsets not seen here');
    cleanup();
    draw('/clusters/shop/events/topics/invoice.created?tab=groups', { ...kafkaAnswers('demo'), [`${EVENTS}/groups`]: { ...GROUPS, total: 1200, past: 200, complete: false, offline: 3 } });
    await drawn('[data-group]');
    expect(document.body.textContent).toContain('Limit reached: 1,000 of 1,200 groups read');
    expect(document.body.textContent).toContain('3 partitions of __consumer_offsets have no leader');
  });
});

describe('one consumer group', () => {
  it('draws its lag by partition, a dash where nothing was committed', async () => {
    const asked = draw('/clusters/shop/events/group?id=billing-service');
    await drawn('[data-spot]');
    expect(asked.map((a) => a.body)).toEqual(['{"group":"billing-service"}']);
    const lag = (at: string) => document.querySelector(`[data-spot="${at}"] [data-lag]`)?.textContent;
    expect([lag('invoice.created/3'), lag('invoice.created/1'), lag('order.confirmed/11')]).toEqual(['9,310', '0', '—']);
    fireEvent.click(screen.getByRole('tab', { name: /Members/ }));
    await waitFor(() => expect(all('[data-member]')).toHaveLength(3));
  });

  it('names a topic the brokers do not, and leads nowhere from it', async () => {
    draw('/clusters/shop/events/group?id=billing-service', kafkaGroupsUnreadAnswers('demo'));
    await drawn('[data-unseen]');
    expect(document.querySelector('[data-unseen]')?.textContent).toBe('order.confirmedNot seen');
    expect(screen.queryByRole('link', { name: 'order.confirmed' })).toBeNull();
    expect(screen.getByRole('link', { name: 'invoice.created' })).toBeTruthy();
  });

  it('says what a lag leaves out', async () => {
    draw('/clusters/shop/events/group?id=billing-service');
    await drawn('[data-spot]');
    expect(screen.getByTitle('2 partitions not in this sum: never committed, or not read').textContent).toBe('+2 ?');
  });

  it('says so too where no lag is known, and nothing where the group was not read', async () => {
    const none = { ...GROUP.group, lag: null, unknown: 4 };
    draw('/clusters/shop/events?tab=groups', { ...kafkaAnswers('demo'), [`${EVENTS}/groups`]: { ...GROUPS, groups: [none], total: 1 } });
    await drawn('[data-group]');
    expect(document.querySelector('[data-group] [data-lag]')?.textContent).toBe('—+4 ?');
    expect(screen.getByTitle('4 partitions not in this sum: never committed, or not read').textContent).toBe('+4 ?');
    cleanup();
    draw('/clusters/shop/events/group?id=billing-service', { ...kafkaAnswers('demo'), [`${EVENTS}/group`]: { ...GROUP, group: none } });
    await drawn('[data-spot]');
    expect(document.querySelector('dd [data-lag]')?.textContent).toBe('—+4 ?');
    cleanup();
    draw('/clusters/shop/events?tab=groups', kafkaGroupsUnreadAnswers('demo'));
    await drawn('[data-group="mail-sender"]');
    expect(document.querySelector('[data-group="mail-sender"] [data-lag]')?.textContent).toBe('—');
  });

  it('keeps a name that is no path', async () => {
    const asked = draw(groupHref('demo', 'shop', 'events', '../a b/ü?&').replace('/c/demo/x/kafka', ''));
    await drawn('[data-spot]');
    expect(asked.map((a) => a.body)).toEqual(['{"group":"../a b/ü?&"}']);
  });

  it('with an assignment that is not a consumer\'s has no number of partitions', async () => {
    const members = GROUP.members.slice(0, 1).map((m) => ({ ...m, partitions: null }));
    draw('/clusters/shop/events/group?id=billing-service&tab=members', { ...kafkaAnswers('demo'), [`${EVENTS}/group`]: { ...GROUP, members } });
    await drawn('[data-member]');
    expect(document.querySelector('[data-member]')?.textContent).toContain('— partitions');
    expect(document.body.textContent).toContain('1 of 3 members');
  });

  it('that does not exist is absent', async () => {
    draw('/clusters/shop/events/group?id=gone', { ...kafkaAnswers('demo'), [`${EVENTS}/group`]: json({ code: 'no_such_group', message: 'There is no group gone.' }, 404) });
    await drawn('[data-state]');
    expect(document.body.textContent).toContain('There is no group gone.');
  });
});

describe('a cluster whose listeners ask for credentials', () => {
  const bodies = (asked: Asked[]) => asked.filter((a) => a.method === 'POST').map((a) => a.body);
  const pick = () => document.querySelector<HTMLSelectElement>('[data-user]');

  it('is read as its only KafkaUser, and so is what it leads to', async () => {
    const asked = draw('/clusters/shop/events?as=list', kafkaLockedAnswers('demo', 1));
    await drawn('[data-topic]');
    expect(bodies(asked)).toEqual(['{"user":"billing-service"}']);
    expect(pick()?.value).toBe('billing-service');
    expect(document.querySelector('[data-listener="tls"]')?.hasAttribute('data-used')).toBe(true);
    fireEvent.click(document.querySelector('[data-topic="invoice.created"] a') as Element);
    await drawn('[data-partition]');
    expect(bodies(asked)[1]).toBe('{"topic":"invoice.created","user":"billing-service"}');
    fireEvent.click(document.querySelector('[data-tab="groups"]') as Element);
    await drawn('[data-group]');
    expect(bodies(asked)[2]).toBe('{"topic":"invoice.created","user":"billing-service"}');
    fireEvent.click(document.querySelector('[data-group="billing-service"] a') as Element);
    await drawn('[data-spot]');
    expect(bodies(asked)[3]).toBe('{"group":"billing-service","user":"billing-service"}');
  });

  it('asks nothing until one of several is picked', async () => {
    const asked = draw('/clusters/shop/events?as=list', kafkaLockedAnswers('demo', 3));
    await drawn('[data-state="pick-user"]');
    expect(bodies(asked)).toEqual([]);
    expect(pick()?.textContent).toContain('platform-admin (tls), not ready');
    fireEvent.change(pick() as Element, { target: { value: 'nightly-export' } });
    await drawn('[data-topic]');
    expect(bodies(asked)).toEqual(['{"user":"nightly-export"}']);
  });

  it('is who the page and its open tab are read again as', async () => {
    const asked = draw('/clusters/shop/events?tab=groups&user=nightly-export', kafkaLockedAnswers('demo', 3));
    await drawn('[data-group]');
    const refresh = () => screen.getByRole<HTMLButtonElement>('button', { name: 'Refresh' });
    await waitFor(() => expect(refresh().disabled).toBe(false));
    asked.length = 0;
    fireEvent.click(refresh());
    await waitFor(() => expect(asked).toHaveLength(2));
    await waitFor(() => expect(refresh().disabled).toBe(false));
    expect(asked.map((a) => [a.path, a.body]).sort()).toEqual([
      [`${EVENTS}/brokers`, '{"user":"nightly-export"}'],
      [`${EVENTS}/groups`, '{"user":"nightly-export"}'],
    ]);
  });

  it.each([
    ['the ACLs', '/clusters/shop/events?tab=acls&user=nightly-export', '[data-principal]', 'acls', '{"user":"nightly-export"}'],
    ['the groups of a topic', '/clusters/shop/events/topics/invoice.created?tab=groups&user=nightly-export', '[data-group]', 'groups', '{"topic":"invoice.created","user":"nightly-export"}'],
  ])('is who %s are read again as', async (_, path, row, route, body) => {
    const asked = draw(path, kafkaLockedAnswers('demo', 3));
    await drawn(row);
    const refresh = () => screen.getByRole<HTMLButtonElement>('button', { name: 'Refresh' });
    await waitFor(() => expect(refresh().disabled).toBe(false));
    asked.length = 0;
    fireEvent.click(refresh());
    await waitFor(() => expect(asked).toHaveLength(2));
    expect(asked.find((a) => a.path === `${EVENTS}/${route}`)?.body).toBe(body);
  });

  it.each([
    ['the ACLs', '/clusters/shop/events?tab=acls&user=nightly-export', '[data-principal]', 'acls', '{"user":"billing-service"}'],
    ['the groups', '/clusters/shop/events?tab=groups&user=nightly-export', '[data-group]', 'groups', '{"user":"billing-service"}'],
  ])('is who %s are asked for again as, once another is picked', async (_, path, row, route, body) => {
    const asked = draw(path, kafkaLockedAnswers('demo', 3));
    await drawn(row);
    fireEvent.change(pick() as Element, { target: { value: 'billing-service' } });
    await waitFor(() => expect(asked.filter((a) => a.path === `${EVENTS}/${route}`).at(-1)?.body).toBe(body));
  });

  it('names the Secret that was refused, and leaves another to be picked', async () => {
    draw('/clusters/shop/events?user=nightly-export', kafkaSecretRefusedAnswers('demo', (status, body) => json(body, status)));
    await drawn('[data-code="secret_denied"]');
    expect(document.querySelector('[data-state="refused"]')?.textContent).toContain('shop/nightly-export');
    expect(pick()?.disabled).toBe(false);
  });

  it('says there is none where none fits', async () => {
    draw('/clusters/shop/events?as=list', kafkaLockedAnswers('demo', 0));
    await drawn('[data-state="no-listener"]');
    expect(pick()).toBeNull();
  });

  it('takes the only one for the only one where the list was all read', () => {
    const d = kafkaLockedAnswers('demo', 1)[EVENTS] as Detail;
    expect(askedAs(d, '')).toBe('billing-service');
    expect(askedAs({ ...d, userRead: { state: 'read', complete: false } }, '')).toBeNull();
    expect(askedAs({ ...d, listener: d.cluster.listeners[0] ?? null }, '')).toBe('');
    expect(askedAs(d, 'other')).toBe('other');
  });
});

describe('the ACLs', () => {
  const acls = `${EVENTS}/acls`;
  const rules = () => all('[data-principal]').map((p) => [p.getAttribute('data-principal'), [...p.querySelectorAll('[data-rule]')].map((r) => r.getAttribute('data-rule'))]);

  it('are not asked for until their tab is opened, then drawn by principal', async () => {
    const asked = draw('/clusters/shop/events?as=list');
    await drawn('[data-topic]');
    expect(asked.some((a) => a.path === acls)).toBe(false);
    fireEvent.click(document.querySelector('[data-tab="acls"]') as Element);
    await drawn('[data-principal]');
    expect(asked.filter((a) => a.path === acls)).toHaveLength(1);
    expect(rules()).toHaveLength(4);
    expect(document.querySelector('[data-supers]')?.textContent).toContain('User:CN=mirror-maker');
    expect(document.querySelector('[data-principal="User:CN=platform-admin"]')?.textContent).toContain('Super user');
    expect(document.querySelector('[data-rule="invoice."]')?.textContent).toContain('prefix');
    expect(document.querySelector('[data-rule="stock.level"]')?.textContent).toContain('from 10.0.3.41');
  });

  it('are filtered by what they do, and by a principal or a resource', async () => {
    draw('/clusters/shop/events?tab=acls');
    await drawn('[data-principal]');
    fireEvent.click(document.querySelector('[data-part="denied"]') as Element);
    await waitFor(() => expect(rules()).toEqual([['User:CN=nightly-export', ['payment.authorized']]]));
    expect(document.querySelector('[data-rule]')?.textContent).toContain('Denied');
    fireEvent.click(document.querySelector('[data-part="undeclared"]') as Element);
    await waitFor(() => expect(rules()).toEqual([['User:old-importer', ['stock.level']]]));
    fireEvent.click(document.querySelector('[data-part="undeclared"]') as Element);
    fireEvent.change(screen.getByLabelText('Filter the rules by principal or resource'), { target: { value: 'ORDER.' } });
    await waitFor(() => expect(rules()).toEqual([['User:CN=billing-service', ['order.confirmed']]]));
    fireEvent.change(screen.getByLabelText('Filter the rules by principal or resource'), { target: { value: 'billing-service' } });
    await waitFor(() => expect(rules()).toEqual([['User:CN=billing-service', ['billing-service', 'invoice.', 'order.confirmed', 'billing-']]]));
  });

  it('have one drawing on "Denied", the lock', async () => {
    draw('/clusters/shop/events?tab=acls');
    await drawn('[data-principal]');
    expect(all('[data-part="denied"] svg').map((e) => e.querySelector('use')?.getAttribute('href'))).toEqual(['#i-lock']);
  });

  it('say nothing of what declares them where the KafkaUsers were not read, and what was left out', async () => {
    draw('/clusters/shop/events?tab=acls', kafkaAclsCutAnswers('demo'));
    await drawn('[data-principal]');
    expect(document.body.textContent).not.toContain('Not declared');
    expect(document.querySelector('[data-notes]')?.textContent).toContain('KafkaUsers: You may not list');
    expect(document.body.textContent).toContain('Limit reached: 5,010 of 6,320 rules listed');
    expect(counts()[0]).toBe('≥9');
  });

  it('without a rule, without authorization and refused are three answers', async () => {
    draw('/clusters/shop/events?tab=acls', kafkaNoAclAnswers('demo', true));
    await drawn('[data-empty="no-rule"]');
    expect(document.querySelector('[data-supers]')).not.toBeNull();
    cleanup();
    draw('/clusters/shop/events?tab=acls', kafkaNoAclAnswers('demo', false));
    await drawn('[data-empty="no-authorization"]');
    expect(document.querySelector('[data-supers]')).toBeNull();
    cleanup();
    draw('/clusters/shop/events?tab=acls', kafkaAclsRefusedAnswers('demo', (status, body) => json(body, status)));
    await drawn('[data-code="acls_forbidden"]');
    expect(document.querySelector('[data-state="refused"]')).not.toBeNull();
    expect(document.querySelector('[data-empty]')).toBeNull();
  });

  it('of a principal with many are drawn in part, the rest when asked', async () => {
    const many = kafkaAnswers('demo')[acls] as Rules;
    const p = { name: 'User:many', rules: Array.from({ length: 120 }, (_, i) => ({ resource: 'topic', name: `t${String(i)}`, pattern: 'literal', host: '*', operations: ['Read'], allow: true, declared: false })) };
    draw('/clusters/shop/events?tab=acls', { ...kafkaAnswers('demo'), [acls]: { ...many, principals: [p], total: 120 } });
    await drawn('[data-rule]');
    expect(all('[data-rule]')).toHaveLength(50);
    expect(document.querySelector('[data-more]')?.textContent).toBe('70 more');
    fireEvent.click(document.querySelector('[data-more]') as Element);
    await waitFor(() => expect(all('[data-rule]')).toHaveLength(120));
  });
});

describe('the bytes of a message', () => {
  const b64 = (...bytes: number[]) => btoa(String.fromCharCode(...bytes));

  it.each([
    ['json', btoa('{"n":12345678901234567890}'), 'json', '{\n  "n": 12345678901234567890\n}', false],
    ['auto', btoa('plain'), 'text', 'plain', false],
    ['auto', b64(0, 255), 'hex', '00 ff', false],
    ['text', b64(0, 255), 'hex', '00 ff', true],
    ['json', btoa('plain'), 'text', 'plain', true],
    ['integer', b64(255, 255, 255, 254), 'integer', '-2', false],
    ['integer', b64(1, 2, 3), 'hex', '01 02 03', true],
    ['base64', b64(1, 2, 3), 'base64', 'AQID', false],
    ['hex', btoa('a'), 'hex', '61', false],
  ] as const)('as %s: %s is drawn as %s', (format, value, as, text, fallback) => {
    expect(readAs(value, format, atob(value).length)).toEqual({ as, text, fallback });
  });

  it.each([
    ['{"a":{},"b":[],"c":[{"d":"[ "},1]}', '{\n  "a": {},\n  "b": [],\n  "c": [\n    {\n      "d": "[ "\n    },\n    1\n  ]\n}'],
    ['[ ]', '[]'],
  ])('lay out %s', (json, text) => {
    expect(readAs(btoa(json), 'json', json.length).text).toBe(text);
  });

  it('that nest thousands of times are drawn as they are, at once', () => {
    const deep = '['.repeat(16_000) + ']'.repeat(16_000);
    const from = performance.now();
    expect(readAs(btoa(deep), 'json', deep.length)).toEqual({ as: 'json', text: deep, fallback: false });
    expect(performance.now() - from).toBeLessThan(1000);
  });

  it('cut in the middle of a letter are still text, and never an integer', () => {
    expect(readAs(b64(0x61, 0xc3), 'auto', 40)).toEqual({ as: 'text', text: 'a', fallback: false });
    expect(readAs(b64(0, 0, 0, 1), 'integer', 40).as).toBe('hex');
  });
});
