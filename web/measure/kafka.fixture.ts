import type { Broker, Config, Detail, Message, Messages, Overview, Partition, State, Summary, Topic, TopicDetail } from '../app/extras/kafka/data';
import type { ExtensionInfo } from '../ui/src/api';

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
  pools: [{ name: 'main', roles: ['broker', 'controller'], replicas: 3 }],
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
  topic('stock.level', 12, 2.2 * GIB, { under: 2, declared: { name: 'stock-level', ready: false } }),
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
  totals: { unread: 0, topics: TOPICS.length, internal: 1, under: 2, offline: 0 },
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

const b64 = (text: string) => btoa(String.fromCharCode(...new TextEncoder().encode(text)));
const message = (partition: number, offset: number, ago: number, key: string | null, value: string | null, over: Partial<Message> = {}): Message => ({
  partition,
  offset,
  timestamp: Date.UTC(2026, 9, 12, 14, 3, 41) - ago,
  key: key === null ? null : b64(key),
  keySize: key?.length ?? 0,
  value: value === null ? null : b64(value),
  valueSize: value === null ? 0 : new TextEncoder().encode(value).length,
  headers: [],
  moreHeaders: 0,
  ...over,
});
const invoice = (n: number, total: string) =>
  `{"id":"INV-${String(n)}","sequence":9007199254740993,"total":${total},"currency":"EUR","lines":[{"sku":"LAMP-01","quantity":2},{"sku":"BULB-E27","quantity":4}],"paid":false}`;

const MESSAGES: Messages = {
  via: STATE.via,
  topic: 'invoice.created',
  messages: [
    message(4, 223_691, 0, 'INV-20418', invoice(20418, '128.40'), {
      headers: [
        { key: b64('trace-id'), keySize: 8, value: b64('7d1f4c2a9be04b3c'), size: 16 },
        { key: b64('source'), keySize: 6, value: b64('billing'), size: 7 },
      ],
    }),
    message(0, 223_500, 2_100, 'INV-20417', invoice(20417, '42.00')),
    message(9, 232_031, 2_800, 'INV-19002', null),
    message(4, 223_690, 9_400, 'INV-20416', invoice(20416, '1310.99')),
    message(2, 225_396, 14_000, null, 'reprise du lot de septembre terminée'),
    message(7, 228_213, 61_000, 'INV-20415', invoice(20415, '18.75'), { valueSize: 1_258_291 }),
    message(1, 224_448, 93_000, 'batch', null, { value: btoa('\u0000\u0001\u0002\u00ff\u0010\u0080\u0007'), valueSize: 7 }),
    message(11, 233_932, 120_500, 'INV-20414', ''),
  ],
  looked: 8,
  stopped: '',
  next: [{ partition: 4, at: 223_690 }],
  skipped: [],
  unread: {},
  partitions: {},
};

export const kafkaAnswers = (cluster: string): Readonly<Record<string, unknown>> => {
  const base = `/x/${cluster}/kafka/`;
  return {
    [base]: OVERVIEW,
    [`${base}clusters/shop/events`]: DETAIL,
    [`${base}clusters/shop/events/brokers`]: STATE,
    [`${base}clusters/shop/events/topic`]: TOPIC,
    [`${base}clusters/shop/events/messages`]: MESSAGES,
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

/** A search that stopped early, on a cluster where one broker is refused. */
export const kafkaSearchAnswers = (cluster: string): Readonly<Record<string, unknown>> => ({
  ...kafkaAnswers(cluster),
  [`/x/${cluster}/kafka/clusters/shop/events/messages`]: {
    ...MESSAGES,
    messages: MESSAGES.messages.slice(0, 2),
    looked: 50_000,
    stopped: 'messages',
    skipped: [{ partition: 7, first: 228_101, last: 228_164 }],
    unread: { 2: { code: 'tunnel_forbidden', message: 'You may not port-forward to shop/events-main-2.' } },
  } satisfies Messages,
});

/** The Messages setting is off. `refusal` makes the answer the way its reader takes one. */
/** `deployed` is a console whose deployment sets it: nobody changes it from a page. */
export const kafkaClosedAnswers = (cluster: string, refusal: (status: number, body: { code: string; message: string }) => unknown, deployed = false): Readonly<Record<string, unknown>> => ({
  ...kafkaAnswers(cluster),
  [`/api/c/${cluster}/extensions`]: {
    state: 'ok',
    items: [
      {
        key: 'kafka', label: 'Kafka Explorer', enabled: true, pinned: deployed, writable: !deployed, ...(deployed ? { locked: 'pinned' as const } : {}),
        settings: [
          {
            key: 'messages', label: 'Messages', kind: 'choice', perCluster: true, value: false, default: false, placeholder: 'off', env: 'KT_KAFKA_MESSAGES', pinned: deployed,
            options: [{ value: 'off', label: 'Off' }, { value: 'on', label: 'On' }],
          },
        ],
      },
    ],
  } satisfies { state: 'ok'; items: readonly ExtensionInfo[] },
  [`/x/${cluster}/kafka/clusters/shop/events/messages`]: refusal(403, { code: 'messages_off', message: 'Messages are off for this cluster.' }),
});
