import type { Broker, Config, Detail, Group, GroupDetail, GroupPartition, Groups, Member, Message, Messages, Overview, Partition, Principal, Rule, Rules, State, Summary, Topic, TopicDetail, User } from '../app/extras/kafka/data';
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
  users: [],
  userRead: read,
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
  hidden: false,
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
    message(2, 225_396, 14_000, null, 'the September batch was taken up again'),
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

const group = (id: string, topics: string[], members: number, lag: number | null, over: Partial<Group> = {}): Group => ({
  id,
  broker: 1,
  state: members === 0 ? 'Empty' : 'Stable',
  protocol: 'classic',
  members,
  topics,
  topicCount: topics.length,
  unseen: [],
  lag,
  unknown: 0,
  ...over,
});

const GROUPS: Groups = {
  via: STATE.via,
  groups: [
    group('billing-service', ['invoice.created', 'order.confirmed'], 3, 18_442, { protocol: 'consumer', unknown: 2 }),
    group('mail-sender', ['invoice.created'], 2, 0),
    group('nightly-export', ['invoice.created', 'payment.authorized', 'stock.level'], 0, 1_204_310),
    group('search-indexer', ['search.index-requests'], 4, 312, { state: 'PreparingRebalance' }),
    group('stock-projection', ['stock.level'], 1, null, { unknown: 12 }),
  ],
  total: 5,
  past: 0,
  share: 0,
  complete: true,
  hidden: false,
  offline: 0,
  unplaced: false,
  unread: {},
};

/** Kafka Streams' own kind: what it committed is read, and not who is in it. */
const STREAMS: Group = { id: 'price-totals', broker: 0, protocol: 'streams', members: 0, membersUnread: true, topics: ['order.confirmed'], topicCount: 1, unseen: [], lag: 2_310, unknown: 0 };

const MEMBERS: Member[] = [0, 1, 2].map((i) => ({ id: `billing-${String(i)}-5f0c9a7e-41d2-4b8f-9c55-0a6be1d7f3${String(i)}4`, client: `billing-${String(i)}`, host: `10.0.${String(i)}.17`, partitions: 8 }));

const LAGS: GroupPartition[] = ['invoice.created', 'order.confirmed'].flatMap((name, t) =>
  Array.from({ length: 12 }, (_, partition): GroupPartition => {
    const end = 223_500 + partition * 948 + t * 51_000;
    const behind = t === 0 ? [1204, 0, 87, 9310, 0, 12, 0, 6620, 0, 41, 0, 3][partition] ?? 0 : partition === 5 ? 1165 : 0;
    const never = t === 1 && partition > 9;
    return {
      topic: name,
      partition,
      committed: never ? null : end - behind,
      end,
      lag: never ? null : behind,
      ...(MEMBERS[partition % 3] === undefined ? {} : { member: MEMBERS[partition % 3]?.id ?? '' }),
    };
  }),
);

const GROUP: GroupDetail = {
  via: STATE.via,
  group: group('billing-service', ['invoice.created', 'order.confirmed'], 3, 18_442, { protocol: 'consumer', unknown: 2 }),
  members: MEMBERS,
  partitions: LAGS,
  partitionCount: LAGS.length,
  unread: {},
};

const rule = (resource: string, name: string, operations: string[], over: Partial<Rule> = {}): Rule => ({ resource, name, pattern: 'literal', host: '*', operations, allow: true, declared: true, ...over });

const ACLS: Rules = {
  via: STATE.via,
  configured: true,
  authorization: 'simple',
  superUsers: ['User:CN=platform-admin', 'User:CN=mirror-maker'],
  principals: [
    {
      name: 'User:CN=billing-service',
      user: 'billing-service',
      rules: [
        rule('group', 'billing-service', ['Read']),
        rule('topic', 'invoice.', ['Create', 'Describe', 'Write'], { pattern: 'prefix' }),
        rule('topic', 'order.confirmed', ['Describe', 'Read']),
        rule('transactionalId', 'billing-', ['Describe', 'Write'], { pattern: 'prefix' }),
      ],
    },
    {
      name: 'User:CN=nightly-export',
      user: 'nightly-export',
      rules: [
        rule('group', 'nightly-export', ['Read']),
        rule('topic', 'payment.authorized', ['All'], { allow: false }),
        rule('topic', '*', ['Describe', 'DescribeConfigs', 'Read']),
      ],
    },
    { name: 'User:CN=platform-admin', super: true, user: 'platform-admin', rules: [rule('cluster', 'kafka-cluster', ['Alter', 'AlterConfigs', 'Describe', 'DescribeConfigs'])] },
    { name: 'User:old-importer', rules: [rule('topic', 'stock.level', ['Write'], { declared: false, host: '10.0.3.41' })] },
  ],
  total: 18,
  past: 0,
  users: { state: 'read', complete: true },
};

/** Broker 2 silent, and the console's rights unknown: the list is not all. */
export const kafkaGroupsUnreadAnswers = (cluster: string): Readonly<Record<string, unknown>> => {
  const why = { code: 'unreachable', message: 'events-main-2 did not answer in time.' };
  return {
    ...kafkaAnswers(cluster),
    [`/x/${cluster}/kafka/clusters/shop/events/groups`]: {
      ...GROUPS,
      complete: false,
      hidden: true,
      unread: { 2: why },
      total: 1_207,
      past: 207,
      share: 2,
      groups: [STREAMS, ...GROUPS.groups].map((g): Group => (g.id === 'mail-sender' ? { id: g.id, broker: 1, unread: why, members: 0, topics: [], topicCount: 0, unseen: [], lag: null, unknown: 0 } : g.id === 'nightly-export' ? { ...g, unseen: ['payment.authorized'], unknown: 24 } : g)),
    } satisfies Groups,
    [`/x/${cluster}/kafka/clusters/shop/events/group`]: {
      ...GROUP,
      group: { ...GROUP.group, unseen: ['order.confirmed'], unknown: 12 },
      partitions: LAGS.map((p) => (p.topic === 'order.confirmed' ? { ...p, committed: null, end: null, lag: null } : p)),
    } satisfies GroupDetail,
  };
};

/** Those that read one topic, their lag on it alone. */
export const kafkaTopicGroupsAnswers = (cluster: string): Readonly<Record<string, unknown>> => ({
  ...kafkaAnswers(cluster),
  [`/x/${cluster}/kafka/clusters/shop/events/groups`]: {
    ...GROUPS,
    groups: GROUPS.groups
      .filter((g) => g.topics.includes('invoice.created'))
      .map((g): Group => (g.id === 'billing-service' ? { ...g, lag: 17_277, unknown: 0 } : g.id === 'nightly-export' ? { ...g, lag: 402_118 } : g)),
  } satisfies Groups,
});

export const kafkaNoGroupAnswers = (cluster: string, complete: boolean): Readonly<Record<string, unknown>> => ({
  ...kafkaAnswers(cluster),
  [`/x/${cluster}/kafka/clusters/shop/events/groups`]: { ...GROUPS, groups: [], total: 0, complete, hidden: !complete } satisfies Groups,
});

export const kafkaAnswers = (cluster: string): Readonly<Record<string, unknown>> => {
  const base = `/x/${cluster}/kafka/`;
  return {
    [base]: OVERVIEW,
    [`${base}clusters/shop/events`]: DETAIL,
    [`${base}clusters/shop/events/brokers`]: STATE,
    [`${base}clusters/shop/events/topic`]: TOPIC,
    [`${base}clusters/shop/events/messages`]: MESSAGES,
    [`${base}clusters/shop/events/groups`]: GROUPS,
    [`${base}clusters/shop/events/group`]: GROUP,
    [`${base}clusters/shop/events/acls`]: ACLS,
  };
};

const LOCKED: Summary = { ...EVENTS, listeners: EVENTS.listeners.slice(1) };
const USERS: User[] = [
  { name: 'billing-service', auth: 'tls', ready: true, listener: 'tls' },
  { name: 'nightly-export', auth: 'scram-sha-512', ready: true, listener: 'scram' },
  { name: 'platform-admin', auth: 'tls', ready: false, listener: 'tls' },
];

/** Every listener asks for credentials: `users` of its KafkaUsers fit one. */
export const kafkaLockedAnswers = (cluster: string, users: number): Readonly<Record<string, unknown>> => ({
  ...kafkaAnswers(cluster),
  [`/x/${cluster}/kafka/clusters/shop/events`]: { ...DETAIL, cluster: LOCKED, listener: null, users: USERS.slice(0, users) } satisfies Detail,
  [`/x/${cluster}/kafka/clusters/shop/events/brokers`]: { ...STATE, via: { listener: 'tls', tls: true, verified: true, user: 'billing-service' } } satisfies State,
});

/** Read as a KafkaUser that is shown three topics, or none, and not told of the others. */
export const kafkaTopicsHiddenAnswers = (cluster: string, seen: number): Readonly<Record<string, unknown>> => {
  const answers = kafkaLockedAnswers(cluster, 1);
  const at = `/x/${cluster}/kafka/clusters/shop/events/brokers`;
  const topics = TOPICS.slice(1, 1 + seen);
  return { ...answers, [at]: { ...(answers[at] as State), topics, hidden: true, totals: { unread: 0, topics: topics.length, internal: 0, under: 0, offline: 0 } } satisfies State };
};

/** The person may not read the Secret of the one they picked. */
export const kafkaSecretRefusedAnswers = (cluster: string, refusal: (status: number, body: { code: string; message: string }) => unknown): Readonly<Record<string, unknown>> => ({
  ...kafkaLockedAnswers(cluster, 3),
  [`/x/${cluster}/kafka/clusters/shop/events/brokers`]: refusal(403, { code: 'secret_denied', message: 'You may not read the Secret shop/nightly-export of the KafkaUser nightly-export.' }),
});

/** Three answers with no rule in them, none the same as another. */
export const kafkaNoAclAnswers = (cluster: string, configured: boolean): Readonly<Record<string, unknown>> => ({
  ...kafkaAnswers(cluster),
  [`/x/${cluster}/kafka/clusters/shop/events/acls`]: {
    ...ACLS,
    configured,
    principals: [],
    total: 0,
    superUsers: configured ? ACLS.superUsers : [],
  } satisfies Rules,
});

export const kafkaAclsRefusedAnswers = (cluster: string, refusal: (status: number, body: { code: string; message: string }) => unknown): Readonly<Record<string, unknown>> => ({
  ...kafkaAnswers(cluster),
  [`/x/${cluster}/kafka/clusters/shop/events/acls`]: refusal(403, { code: 'acls_forbidden', message: 'The listener plain may not read the ACLs: Kafka asks for Describe on the cluster.' }),
});

/** Past the ceiling, and the KafkaUsers refused: what declares a rule is unknown. */
export const kafkaAclsCutAnswers = (cluster: string): Readonly<Record<string, unknown>> => ({
  ...kafkaAnswers(cluster),
  [`/x/${cluster}/kafka/clusters/shop/events/acls`]: {
    ...ACLS,
    principals: ACLS.principals.map((p): Principal => ({ name: p.name, ...(p.super === true ? { super: true } : {}), rules: p.rules.map((r) => ({ ...r, declared: false })) })),
    total: 6_320,
    past: 1_310,
    users: { state: 'refused', note: 'You may not list kafkausers.kafka.strimzi.io.', complete: false },
  } satisfies Rules,
});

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

const TEAMS = ['shop', 'payments', 'data', 'identity', 'search', 'media', 'support', 'metrics', 'staging', 'partners'];
const THINGS = ['orders', 'catalog', 'invoices', 'users', 'stock', 'reviews', 'sessions', 'tickets', 'prices', 'archive'];

/** `n` Kafka clusters: mostly calm, one failed in some hundred, one paused in sixty. */
export const kafkaManyAnswers = (cluster: string, n: number): Readonly<Record<string, unknown>> => {
  const [failed, paused, large, calm] = OVERVIEW.clusters;
  const from = (i: number) => (n > 1 && i % 97 === 5 ? failed : i % 60 === 11 ? paused : i % 5 === 1 ? large : calm) ?? EVENTS;
  const clusters = Array.from({ length: n }, (_, i): Summary => {
    const of = from(i);
    const name = `${THINGS[i % 10] ?? 'bus'}-${String(Math.floor(i / 10) + 1).padStart(2, '0')}`;
    // The operator names a pod by its own cluster's name.
    return { ...of, namespace: TEAMS[Math.floor(i / 7) % 10] ?? 'shop', name, ...(of.reason === undefined ? {} : { reason: of.reason.replace(`${of.name}-`, `${name}-`) }) };
  });
  return { ...kafkaAnswers(cluster), [`/x/${cluster}/kafka/`]: { ...OVERVIEW, clusters } };
};

/** Five of one broker, all ready, of two versions. */
export const kafkaFiveAnswers = (cluster: string): Readonly<Record<string, unknown>> => {
  const one = (namespace: string, name: string, version = '4.4.0') => summary(namespace, name, { version, brokers: 1, controllers: 1 });
  return { ...kafkaAnswers(cluster), [`/x/${cluster}/kafka/`]: { ...OVERVIEW, clusters: [one('shop', 'events', '4.3.0'), one('logs', 'intake'), one('metrics', 'telemetry'), one('delivery', 'tracking', '4.3.0'), one('search', 'indexing')] } };
};

/** Three that are not ready: a broker named, none named, and no status; and a ready one. */
export const kafkaDownAnswers = (cluster: string): Readonly<Record<string, unknown>> => {
  const clusters = [
    summary('payments', 'invoices', { health: 'notReady', reason: 'Pod invoices-main-2 is not ready' }),
    summary('shop', 'orders', { health: 'notReady', reason: 'The certificate of the listener tls could not be read' }),
    summary('data', 'intake', { health: 'unknown' }),
    EVENTS,
  ];
  return { ...kafkaAnswers(cluster), [`/x/${cluster}/kafka/`]: { ...OVERVIEW, clusters } };
};

/** The page of one that is not ready: the pod of its third broker is not. */
export const kafkaBrokerDownAnswers = (cluster: string): Readonly<Record<string, unknown>> => {
  const all = kafkaAnswers(cluster);
  const at = `/x/${cluster}/kafka/clusters/shop/events`;
  const state = all[`${at}/brokers`] as State;
  const down: Summary = { ...EVENTS, health: 'notReady', reason: 'Pod events-main-2 is not ready' };
  return {
    ...all,
    [at]: { ...DETAIL, cluster: down, nodes: DETAIL.nodes.map((n) => (n.id === 2 ? { ...n, ready: false } : n)) },
    [`${at}/brokers`]: { ...state, brokers: state.brokers.map((b) => (b.id === 2 ? { ...b, pod: 'events-main-2', ready: false } : b)) },
  };
};

/** `n` ready clusters and a paused one, each with a warning. */
export const kafkaWarnedAnswers = (cluster: string, n: number): Readonly<Record<string, unknown>> => {
  const [, paused, , calm] = OVERVIEW.clusters;
  const warnings = ['Kafka 3.7 is no longer supported.'];
  const clusters = [...Array.from({ length: n }, (_, i): Summary => ({ ...(calm ?? EVENTS), namespace: TEAMS[i % 10] ?? 'shop', name: `${THINGS[i % 10] ?? 'bus'}-${String(i + 1)}`, warnings })), { ...(paused ?? EVENTS), warnings }];
  return { ...kafkaAnswers(cluster), [`/x/${cluster}/kafka/`]: { ...OVERVIEW, clusters } };
};

/** Nine topics of some gibibytes, and two small ones: one offline, one under-replicated. */
export const kafkaSmallAnswers = (cluster: string): Readonly<Record<string, unknown>> => {
  const topics = [...Array.from({ length: 9 }, (_, i) => topic(`${THINGS[i] ?? 'bus'}.v1`, 12, (9 - i) * GIB)), topic('gone-offline', 1, 0, { offline: 1, bytes: null, disk: null }), topic('tiny-under', 3, 4096, { under: 2 })];
  return { ...kafkaAnswers(cluster), [`/x/${cluster}/kafka/clusters/shop/events/brokers`]: { ...STATE, topics, totals: { unread: 0, topics: 11, internal: 0, under: 1, offline: 1 } } };
};

/** The list cut short, and one cluster nothing was read of. */
export const kafkaPartialAnswers = (cluster: string): Readonly<Record<string, unknown>> => ({
  ...kafkaAnswers(cluster),
  [`/x/${cluster}/kafka/`]: {
    complete: false,
    note: 'Clusters were read in 3 of 5 namespaces.',
    pools: { state: 'refused', complete: false, note: 'You may not list them.' },
    clusters: OVERVIEW.clusters.map((c, i) => (i === 2 ? { ...c, health: 'unknown', brokers: null, controllers: null, cut: ['listeners'] } : c)),
  } satisfies Overview,
});

/** Forty brokers and six hundred topics. */
export const kafkaLargeAnswers = (cluster: string): Readonly<Record<string, unknown>> => {
  const brokers = Array.from({ length: 40 }, (_, i): Broker => ({ ...broker(i, 40 + (i % 9), i === 17 ? 93 : i === 4 || i === 31 ? 80 : 20 + ((i * 37) % 50)), rack: `zone-${'abc'[i % 3] ?? 'a'}` }));
  const topics = Array.from({ length: 600 }, (_, i) => topic(`${THINGS[i % 10] ?? 'bus'}.v${String(Math.floor(i / 10) + 1)}`, 12, Math.round((9 * GIB) / (1 + i * 0.6)), i === 420 ? { offline: 1 } : i % 150 === 20 ? { under: 3 } : {}));
  return { ...kafkaAnswers(cluster), [`/x/${cluster}/kafka/clusters/shop/events/brokers`]: { ...STATE, brokers, topics, totals: { unread: 0, topics: 600, internal: 0, under: 4, offline: 1 } } };
};
