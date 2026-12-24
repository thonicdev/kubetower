import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { kafkaAnswers, kafkaUnreadAnswers } from '../../../measure/kafka.fixture';
import { ClusterPage } from './ClusterPage';
import { clusterShortcut } from './extension';
import { KafkaPage } from './KafkaPage';
import { TopicPage } from './TopicPage';
import type { Detail, Overview, State } from './data';

const BASE = '/x/demo/kafka/';
const EVENTS = `${BASE}clusters/shop/events`;

interface Asked {
  method: string;
  path: string;
  body: string | undefined;
}

/** Draws the page at `path`, its routes answered from `answers`; a Response is
 *  answered as it is. */
function draw(path: string, answers: Readonly<Record<string, unknown>> = kafkaAnswers('demo')): Asked[] {
  const asked: Asked[] = [];
  vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(input instanceof Request ? input.url : String(input), 'http://kubetower.test').pathname;
    asked.push({ method: init?.method ?? 'GET', path: url, body: typeof init?.body === 'string' ? init.body : undefined });
    const answer = answers[url];
    if (answer instanceof Response) return Promise.resolve(answer.clone());
    return Promise.resolve(answer === undefined ? json({ code: 'not_found', message: 'nothing here' }, 404) : json(answer));
  });
  const router = createMemoryRouter(
    [
      { path: '/c/:cluster/x/kafka', Component: KafkaPage },
      { path: '/c/:cluster/x/kafka/clusters/:namespace/:name', Component: ClusterPage },
      { path: '/c/:cluster/x/kafka/clusters/:namespace/:name/topics/:topic', Component: TopicPage },
    ],
    { initialEntries: [`/c/demo/x/kafka${path}`] },
  );
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return asked;
}

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
const all = (selector: string) => [...document.querySelectorAll(selector)];
const drawn = (selector: string) => waitFor(() => expect(document.querySelector(selector)).not.toBeNull());
const topics = () => all('[data-topic]').map((e) => e.getAttribute('data-topic'));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('the Kafka clusters', () => {
  it('are drawn from the operator alone, and a tile filters them', async () => {
    const asked = draw('');
    await drawn('[data-kafka-card]');
    expect(all('[data-kafka-card]')).toHaveLength(4);
    expect(asked.map((a) => `${a.method} ${a.path}`)).toEqual([`GET ${BASE}`]);
    fireEvent.click(document.querySelector('[data-filter="warnings"] button') as Element);
    await waitFor(() => expect(all('[data-kafka-card]').map((e) => e.getAttribute('data-kafka-card'))).toEqual(['billing/ledger']));
  });

  it('count their brokers as unknown where the node pools were not read', async () => {
    const o = kafkaAnswers('demo')[BASE] as Overview;
    draw('', { [BASE]: { ...o, pools: { state: 'refused', note: 'You may not list them.', complete: false }, clusters: o.clusters.map((c) => ({ ...c, brokers: null, controllers: null })) } });
    await drawn('[data-kafka-card]');
    expect(document.querySelector('[data-kafka-card] dl')?.textContent).toContain('—');
    expect(document.querySelector('[data-notes]')?.textContent).toContain('You may not list them.');
  });

  it.each([
    ['kind_unknown', 404, 'absent'],
    ['list_forbidden', 403, 'refused'],
  ])('%s is drawn as %s', async (code, status, state) => {
    draw('', { [BASE]: json({ code, message: 'said by the server' }, status) });
    await drawn(`[data-state="${state}"]`);
    expect(document.querySelector('pre') !== null).toBe(code === 'list_forbidden');
  });

  it('none at all is an empty page, not a refusal', async () => {
    draw('', { [BASE]: { complete: true, clusters: [], pools: { state: 'read', complete: true } } });
    await drawn('[data-empty]');
    expect(document.querySelector('[data-state]')).toBeNull();
  });
});

describe('one Kafka cluster', () => {
  it('lists its topics, the internal ones behind their tile', async () => {
    const asked = draw('/clusters/shop/events');
    await drawn('[data-topic]');
    expect(asked.map((a) => a.method)).toEqual(['GET', 'POST']);
    expect(topics()).toHaveLength(10);
    expect(topics()).not.toContain('__consumer_offsets');
    fireEvent.click(document.querySelector('[data-filter="internal"] button') as Element);
    await waitFor(() => expect(topics()).toEqual(['__consumer_offsets']));
    fireEvent.click(document.querySelector('[data-filter="under"] button') as Element);
    await waitFor(() => expect(topics()).toEqual(['invoice.created']));
  });

  it('sorts them by size', async () => {
    draw('/clusters/shop/events?sort=size');
    await drawn('[data-topic]');
    expect(topics()[0]).toBe('order.confirmed');
  });

  it('names the broker that was not read, and leaves what it holds unknown', async () => {
    draw('/clusters/shop/events', kafkaUnreadAnswers('demo'));
    await drawn('[data-topic]');
    expect(document.querySelector('[data-notes]')?.textContent).toContain('broker 2');
    expect(document.querySelector('[data-topic="order.confirmed"]')?.textContent).toContain('—');
    fireEvent.click(document.querySelector('[data-tab="brokers"]') as Element);
    await drawn('[data-broker="2"]');
    expect(document.querySelector('[data-broker="2"]')?.textContent).toContain('Not read');
    expect(document.querySelector('[data-broker="1"]')?.textContent).toContain('Controller');
  });

  it('names a controller that is a node of its own, and none it was not told of', async () => {
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    draw('/clusters/shop/events?tab=brokers', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, controller: 8 } });
    await drawn('[data-controller="8"]');
    cleanup();
    draw('/clusters/shop/events?tab=brokers', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, controller: null } });
    await drawn('[data-broker="1"]');
    expect(document.body.textContent).not.toContain('Controller');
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
    const asked = draw('/clusters/shop/events', { [EVENTS]: { ...d, listener: null } });
    await drawn('[data-state="no-listener"]');
    expect(asked).toHaveLength(1);
    expect((document.querySelector('[data-refresh]') as HTMLButtonElement).disabled).toBe(true);
  });

  it('says when TLS could not be checked, and only then', async () => {
    const s = kafkaAnswers('demo')[`${EVENTS}/brokers`] as State;
    draw('/clusters/shop/events', { ...kafkaAnswers('demo'), [`${EVENTS}/brokers`]: { ...s, via: { listener: 'tls', tls: true, verified: false } } });
    await screen.findByText('TLS unverified');
    cleanup();
    draw('/clusters/shop/events');
    await drawn('[data-topic]');
    expect(screen.queryByText('TLS unverified')).toBeNull();
  });
});

describe('one topic', () => {
  it('is named in the body, and draws each copy of each partition', async () => {
    const asked = draw('/clusters/shop/events/topics/invoice.created');
    await drawn('[data-partition]');
    expect(asked).toEqual([{ method: 'POST', path: `${EVENTS}/topic`, body: '{"topic":"invoice.created"}' }]);
    expect(all('[data-partition]')).toHaveLength(12);
    expect(all('[data-replica="leader"]')).toHaveLength(12);
    expect(all('[data-replica="out of sync"]')).toHaveLength(2);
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

  it('that does not exist is absent', async () => {
    draw('/clusters/shop/events/topics/nowhere', { [`${EVENTS}/topic`]: json({ code: 'no_such_topic', message: 'There is no topic nowhere.' }, 404) });
    await drawn('[data-state="absent"]');
  });
});

it('a Kafka resource has a tile to its page', async () => {
  expect((await clusterShortcut({ cluster: 'demo', kind: 'kafkas.kafka.strimzi.io', namespace: 'shop', name: 'events' } as never))?.to).toBe('/c/demo/x/kafka/clusters/shop/events');
});
