import type { Broker, Config, Detail, Overview, Partition, State, Summary, Topic, TopicDetail } from '../app/extras/kafka/data';

/** The Kafka Explorer's answers: four invented Kafka clusters, one of them read
 *  on its three brokers. */

const GIB = 1024 ** 3;
const MIB = 1024 ** 2;
const read = { state: 'read', complete: true } as const;

const summary = (namespace: string, name: string, over: Partial<Summary> = {}): Summary => ({
  namespace,
  name,
  health: 'ready',
  warnings: [],
  version: '4.4.0',
  listeners: [
    { name: 'plain', port: 9092, type: 'internal', tls: false },
    { name: 'tls', port: 9093, type: 'internal', tls: true, auth: 'tls' },
    { name: 'scram', port: 9094, type: 'internal', tls: true, auth: 'scram-sha-512' },
  ],
  pools: [{ name: 'main', roles: ['broker', 'controller'], replicas: 3, nodeIds: [0, 1, 2] }],
  brokers: 3,
  controllers: 3,
  ...over,
});

const EVENTS = summary('shop', 'events');

const OVERVIEW: Overview = {
  complete: true,
  pools: read,
  clusters: [
    summary('billing', 'ledger', { health: 'notReady', reason: 'Pod ledger-main-2 is not ready', warnings: ['Kafka 4.2.1 is no longer supported'], version: '4.2.1' }),
    summary('staging', 'sandbox', { health: 'paused', brokers: 1, controllers: 1 }),
    summary('metrics', 'telemetry', { brokers: 6 }),
    EVENTS,
  ],
};

const DETAIL: Detail = {
  cluster: EVENTS,
  nodes: [0, 1, 2].map((id) => ({ name: `events-main-${String(id)}`, id, pool: 'main', broker: true, controller: true, ready: true, node: `node-${String(id + 1)}` })),
  nodeRead: read,
  pools: read,
  listener: EVENTS.listeners[0] ?? null,
};

const topic = (name: string, partitions: number, bytes: number, over: Partial<Topic> = {}): Topic => ({
  name,
  internal: false,
  partitions,
  replicas: 3,
  under: 0,
  offline: 0,
  bytes,
  disk: bytes * 3,
  declared: { name, ready: true },
  ...over,
});

const broker = (id: number, leaders: number, used: number): Broker => ({
  id,
  pod: `events-main-${String(id)}`,
  rack: `zone-${'abc'[id] ?? 'a'}`,
  ready: true,
  registered: true,
  leaders,
  replicas: 137,
  disk: { used: used * GIB, total: 100 * GIB, usable: (100 - used) * GIB },
});

const TOPICS: Topic[] = [
  topic('__consumer_offsets', 50, 48 * MIB, { internal: true }),
  topic('cart.updated', 12, 3.4 * GIB),
  topic('customer.address-changed.v1', 6, 212 * MIB),
  topic('invoice.created', 12, 1.7 * GIB, { under: 2 }),
  topic('order.confirmed', 12, 8.9 * GIB),
  topic('order.confirmed.retry', 3, 14 * MIB),
  topic('order.confirmed.dead-letter', 1, 0),
  topic('payment.authorized', 24, 6.1 * GIB),
  topic('search.index-requests', 6, 640 * MIB),
  topic('stock.level', 12, 2.2 * GIB, { declared: { name: 'stock-level', ready: false } }),
];
// One a person made by hand, with no KafkaTopic.
const ADHOC = topic('tmp-replay-orders', 1, 96 * MIB, { replicas: 1 });
delete ADHOC.declared;
TOPICS.push(ADHOC);

const STATE: State = {
  via: { listener: 'plain', tls: false, verified: false },
  clusterId: 'q1Yk3bJ8SXa0dT5mWc2PzA',
  controller: 1,
  brokers: [broker(0, 47, 24), broker(1, 46, 23), broker(2, 44, 81)],
  topics: TOPICS,
  totals: { unread: 0, topics: TOPICS.length, internal: 1, under: 1, offline: 0 },
  declared: read,
};

const PARTITIONS: Partition[] = Array.from({ length: 12 }, (_, id) => {
  const replicas = [id % 3, (id + 1) % 3, (id + 2) % 3];
  const begin = 41_200 + id * 37;
  return {
    id,
    leader: id % 3,
    replicas,
    inSync: id === 4 || id === 7 ? replicas.slice(0, 2) : replicas,
    begin,
    end: begin + 182_300 + id * 911,
    bytes: Math.round((120 + ((id * 53) % 60)) * MIB),
  };
});

const config = (name: string, value: string | null, own = false, sensitive = false): Config => ({ name, value, own, source: own ? 'DYNAMIC_TOPIC_CONFIG' : 'DEFAULT_CONFIG', sensitive });

const TOPIC: TopicDetail = {
  via: STATE.via,
  name: 'invoice.created',
  internal: false,
  partitions: PARTITIONS,
  partitionCount: 12,
  config: [
    config('cleanup.policy', 'delete', true),
    config('min.insync.replicas', '2', true),
    config('retention.ms', '604800000', true),
    config('compression.type', 'producer'),
    config('follower.replication.throttled.replicas', ''),
    config('max.message.bytes', '1048588'),
    config('message.timestamp.type', 'CreateTime'),
    config('segment.bytes', '1073741824'),
  ],
  configCount: 8,
  unread: {},
};

export const kafkaAnswers = (cluster: string): Readonly<Record<string, unknown>> => {
  const base = `/x/${cluster}/kafka/`;
  return {
    [base]: OVERVIEW,
    [`${base}clusters/shop/events`]: DETAIL,
    [`${base}clusters/shop/events/brokers`]: STATE,
    [`${base}clusters/shop/events/topic`]: TOPIC,
  };
};

/** Broker 2 behind a refused tunnel: named, and what it holds is unknown. */
export const kafkaUnreadAnswers = (cluster: string): Readonly<Record<string, unknown>> => ({
  ...kafkaAnswers(cluster),
  [`/x/${cluster}/kafka/clusters/shop/events/brokers`]: {
    ...STATE,
    brokers: STATE.brokers.map((b) =>
      b.id === 2 ? { ...b, disk: null, unread: { code: 'tunnel_forbidden', message: 'You may not port-forward to shop/events-main-2.' } } : b,
    ),
    topics: STATE.topics.map((t) => (t.replicas === 3 ? { ...t, bytes: null, disk: null } : t)),
  } satisfies State,
});

/** Broker 1, the controller, is stopped: its pod is gone and no other leads yet. */
export const kafkaGoneAnswers = (cluster: string): Readonly<Record<string, unknown>> => ({
  ...kafkaAnswers(cluster),
  [`/x/${cluster}/kafka/clusters/shop/events/brokers`]: {
    ...STATE,
    controller: null,
    brokers: STATE.brokers.map((b) => {
      if (b.id !== 1) return b;
      const gone: Broker = { ...b, ready: false, registered: false, leaders: 0, disk: null, unread: { code: 'not_registered', message: 'Broker 1 is not registered: it is stopped, or starting.' } };
      delete gone.pod;
      delete gone.rack;
      return gone;
    }),
    totals: { ...STATE.totals, under: STATE.topics.filter((t) => t.replicas === 3).length },
    topics: STATE.topics.map((t) => (t.replicas === 3 ? { ...t, under: t.partitions, disk: null } : t)),
  } satisfies State,
});
