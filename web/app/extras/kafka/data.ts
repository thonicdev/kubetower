import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query';
import { ApiError, EnvelopeError, NotJsonError, request } from '@kubetower/ui';

/**
 * What the routes of `extras/kafka` answer, and what the pages make of it.
 * Every shape here is the Go side's (`model.go`, `overview.go`, `brokers.go`,
 * `topic.go`, `messages.go`, `groups.go`, `acls.go`); a field renamed there is renamed here. A `null` is what a
 * broker did not say: drawn as a dash, never as zero.
 */

export const KEY = 'kafka';

/** Where the pages live, relative to `/c/:cluster`. */
export const PAGE_PATH = `x/${KEY}`;

export type Health = 'ready' | 'notReady' | 'paused' | 'unknown';

export interface Listener {
  name: string;
  port: number;
  type: string;
  tls: boolean;
  auth?: string;
  /** Why no credentials are sent to it. */
  refused?: 'unencrypted' | 'unverified' | 'unsupported' | 'reserved';
}

export interface Pool {
  name: string;
  roles: string[];
  replicas: number;
}

export interface Summary {
  namespace: string;
  name: string;
  health: Health;
  reason?: string;
  warnings: string[];
  version?: string;
  listeners: Listener[];
  pools: Pool[];
  brokers: number | null;
  controllers: number | null;
  /** The lists above that hold only their first entries. */
  cut?: string[];
}

/** A secondary read: read, not served here, refused, or failed. */
export interface Source {
  state: 'read' | 'absent' | 'refused' | 'failed';
  note?: string;
  complete: boolean;
}

export interface Overview {
  complete: boolean;
  note?: string;
  clusters: Summary[];
  pools: Source;
}

export interface Node {
  name: string;
  id: number;
  pool: string;
  broker: boolean;
  controller: boolean;
  ready: boolean;
  node?: string;
}

export interface Detail {
  cluster: Summary;
  nodes: Node[];
  nodeRead: Source;
  pools: Source;
  /** The listener the brokers are asked through without a user; null for none. */
  listener: Listener | null;
  /** The KafkaUsers that fit a listener, readable or not. */
  users: User[];
  userRead: Source;
}

export interface User {
  name: string;
  auth?: string;
  ready: boolean;
  listener?: string;
}

/** Who the brokers are asked as: the KafkaUser picked, nobody where a listener
 *  asks for none, or the only one there is. Null while one must be picked. The
 *  whole choice is made here. */
export function askedAs(d: Pick<Detail, 'listener' | 'users' | 'userRead'>, picked: string): string | null {
  if (picked !== '' || d.listener !== null) return picked;
  const only = d.users[0];
  return only !== undefined && d.users.length === 1 && d.userRead.state === 'read' && d.userRead.complete ? only.name : null;
}

export interface Via {
  listener: string;
  tls: boolean;
  verified: boolean;
  /** The KafkaUser it was read as. */
  user?: string;
}

export interface Unread {
  code: string;
  message: string;
  detail?: string;
}

export interface Broker {
  id: number;
  pod?: string;
  rack?: string;
  ready: boolean;
  registered: boolean;
  leaders: number;
  replicas: number;
  disk: { used: number; total: number | null; usable: number | null } | null;
  unread?: Unread;
}

export interface Topic {
  name: string;
  internal: boolean;
  /** The brokers did not describe it: nothing below is known. */
  unread?: Unread;
  partitions: number;
  replicas: number;
  under: number;
  offline: number;
  bytes: number | null;
  disk: number | null;
  declared?: { name: string; ready: boolean };
}

export interface State {
  via: Via;
  clusterId?: string;
  controller: number | null;
  brokers: Broker[];
  /** The node pools declare more brokers than these. */
  brokersCut?: boolean;
  topics: Topic[];
  /** Every topic, where `topics` can be fewer. Those `unread` may be under-replicated or offline too. */
  totals: { unread: number; topics: number; internal: number; under: number; offline: number };
  /** Whether an ACL may keep some topics from who asked. */
  hidden: boolean;
  declared: Source;
}

export interface Partition {
  id: number;
  leader: number | null;
  replicas: number[];
  inSync: number[];
  begin: number | null;
  end: number | null;
  bytes: number | null;
}

export interface Config {
  name: string;
  value: string | null;
  own: boolean;
  source: string;
  sensitive: boolean;
  cut?: boolean;
}

export interface TopicDetail {
  via: Via;
  name: string;
  internal: boolean;
  partitions: Partition[];
  partitionCount: number;
  config: Config[];
  configCount: number;
  configUnread?: Unread;
  unread: Record<string, Unread>;
}

export interface Header {
  key: string | null;
  keySize: number;
  value: string | null;
  size: number;
}

/** One message, its bytes as base64. A `null` value is a deletion. */
export interface Message {
  partition: number;
  offset: number;
  timestamp: number;
  key: string | null;
  keySize: number;
  value: string | null;
  valueSize: number;
  headers: Header[];
  moreHeaders: number;
}

/** Where to go on in one partition; -1 is one that was not reached. */
export interface Place {
  partition: number;
  at: number;
}

/** A batch too large to open: its first and last offsets. */
export interface Skipped {
  partition: number;
  first: number;
  last: number;
}

export interface Messages {
  via: Via;
  topic: string;
  messages: Message[];
  looked: number;
  stopped: string;
  /** Where to go on, sent back as it is; empty at the end. */
  next: Place[];
  skipped: Skipped[];
  unread: Record<string, Unread>;
  partitions: Record<string, Unread>;
}

export interface Ask {
  topic: string;
  from: 'newest' | 'offset' | 'time';
  partition?: number;
  offset?: number;
  time?: number;
  search?: string;
}

/** One consumer group. `lag` is the sum of what is known, `unknown` counts the
 *  partitions whose lag is not. */
export interface Group {
  id: string;
  broker: number;
  /** Nothing below is known. */
  unread?: Unread;
  state?: string;
  protocol?: 'classic' | 'consumer' | 'streams';
  members: number;
  /** A `streams` group: its state and members are not read, `members` is no count. */
  membersUnread?: boolean;
  topics: string[];
  topicCount: number;
  /** Those of its topics the brokers do not name: deleted, or hidden by an ACL. */
  unseen: string[];
  lag: number | null;
  unknown: number;
}

export interface Groups {
  via: Via;
  groups: Group[];
  total: number;
  /** Those of them past what the console looks at. */
  past: number;
  /** The share groups, which are not listed. */
  share: number;
  /** These are all the groups there are: only then does none mean none. */
  complete: boolean;
  hidden: boolean;
  offline: number;
  /** The brokers did not say where groups are kept: `offline` is no count. */
  unplaced: boolean;
  unread: Record<string, Unread>;
}

export interface Member {
  id: string;
  instance?: string;
  client: string;
  host: string;
  partitions: number | null;
}

export interface GroupPartition {
  topic: string;
  partition: number;
  committed: number | null;
  end: number | null;
  lag: number | null;
  member?: string;
}

export interface GroupDetail {
  via: Via;
  group: Group;
  members: Member[];
  partitions: GroupPartition[];
  partitionCount: number;
  unread: Record<string, Unread>;
}

/** What one principal may or may not do on one resource, from one host. */
export interface Rule {
  resource: string;
  name: string;
  pattern: string;
  host: string;
  operations: string[];
  allow: boolean;
  /** A KafkaUser declares it; false says so only where `users` was all read. */
  declared: boolean;
}

export interface Principal {
  name: string;
  user?: string;
  super?: boolean;
  rules: Rule[];
}

export interface Rules {
  via: Via;
  /** The brokers check something: false is no authorization at all, not no rule. */
  configured: boolean;
  authorization?: string;
  superUsers: string[];
  supersCut?: boolean;
  principals: Principal[];
  /** The brokers' rules, one an operation, and those of them left out. */
  total: number;
  past: number;
  users: Source;
}

/** How a problem is drawn: it is not there, the person may not read it, or
 *  the read failed. */
export type ProblemKind = 'absent' | 'refusal' | 'failure';

const ABSENT = new Set(['kind_unknown', 'kind_not_served', 'unknown_cluster', 'not_found', 'no_such_topic', 'no_such_group', 'no_such_user', 'messages_off', 'gate']);
const REFUSED = new Set(['list_forbidden', 'list_unreviewed', 'tunnel_forbidden', 'read_only', 'no_open_listener', 'no_broker', 'no_tunnel', 'internal_topic', 'user_needed', 'users_forbidden', 'user_refused', 'secret_denied', 'secret_unreviewed', 'acls_forbidden']);

export class KafkaProblem extends Error {
  readonly status: number;
  readonly code: string;
  readonly kind: ProblemKind;
  readonly detail: string | undefined;

  constructor(status: number, code: string, message: string, detail?: string) {
    super(message);
    this.name = 'KafkaProblem';
    this.status = status;
    this.code = code;
    this.kind = ABSENT.has(code) ? 'absent' : REFUSED.has(code) ? 'refusal' : 'failure';
    this.detail = detail;
  }
}

const GATE_REFUSED = 'Kafka Explorer is not enabled for this cluster. Turn it on in Settings > Extra.';

/** An error as the pages draw it: the route's problem when there is one. */
export function said(error: unknown): unknown {
  // A plain-text 404 here is the console's gate: every answer of the routes is JSON.
  if (error instanceof NotJsonError && error.status === 404) return new KafkaProblem(404, 'gate', error.excerpt ?? GATE_REFUSED);
  if (!(error instanceof ApiError) || error instanceof NotJsonError || error instanceof EnvelopeError) return error;
  const body = error.body as { code?: unknown; message?: unknown; detail?: unknown } | undefined;
  if (typeof body?.code !== 'string' || typeof body.message !== 'string') return error;
  return new KafkaProblem(error.status, body.code, body.message, typeof body.detail === 'string' && body.detail !== '' ? body.detail : undefined);
}

const base = (cluster: string) => `/x/${encodeURIComponent(cluster)}/${KEY}/`;
const at = (cluster: string, namespace: string, name: string) => `${base(cluster)}clusters/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`;

/** An address that keeps the KafkaUser the brokers are asked as. */
export const as = (href: string, user: string) => (user === '' ? href : `${href}${href.includes('?') ? '&' : '?'}user=${encodeURIComponent(user)}`);
const body = (user: string, ask: object = {}) => (user === '' ? ask : { ...ask, user });

/** The console's address of a cluster's page, and of one of its topics. */
export const listHref = (cluster: string) => `/c/${encodeURIComponent(cluster)}/${PAGE_PATH}`;
export const clusterHref = (cluster: string, namespace: string, name: string) =>
  `${listHref(cluster)}/clusters/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`;
export const topicHref = (cluster: string, namespace: string, name: string, topic: string, user = '') =>
  as(`${clusterHref(cluster, namespace, name)}/topics/${encodeURIComponent(topic)}`, user);

/** In the query: a group's name may be anything, a dot or a slash included. */
export const groupHref = (cluster: string, namespace: string, name: string, group: string, user = '') =>
  as(`${clusterHref(cluster, namespace, name)}/group?id=${encodeURIComponent(group)}`, user);

async function read<T>(path: string, signal: AbortSignal | undefined, check: (body: T) => boolean, what: string, post?: unknown): Promise<T> {
  let body: T;
  try {
    body = await request<T>(path, { ...(signal === undefined ? {} : { signal }), ...(post === undefined ? {} : { method: 'POST', body: post }) });
  } catch (error) {
    throw said(error);
  }
  if (!check(body)) throw new EnvelopeError(`Kafka Explorer answered ${what} in a shape this page does not know`, body);
  return body;
}

/** The operator's resources are read again while a page is open. */
const REFRESH = { refetchInterval: 30_000, refetchIntervalInBackground: false } as const;
/** What opens tunnels is read once, and again when asked. */
const ONCE = { staleTime: Infinity, refetchOnWindowFocus: false, refetchOnReconnect: false, retry: false } as const;

/** The extras' home's figures: how many clusters are in each state, from one request. */
export interface Home {
  notReady: number;
  unknown: number;
  paused: number;
  ready: number;
  warned: number;
  /** False where clusters were left out: the figures are the least there is. */
  complete: boolean;
  /** No figure here says anything: the person may list in some namespaces only, and the read was cut short. */
  uncounted?: boolean;
  /** The only namespace counted, where the person may list no other. */
  namespace?: string;
}

export const getHome = (cluster: string) => read<Home>(`${base(cluster)}home`, undefined, (b) => typeof b.ready === 'number' && typeof b.complete === 'boolean', 'its figures');

export function overviewQuery(cluster: string) {
  return queryOptions({
    queryKey: [KEY, 'overview', cluster] as const,
    queryFn: ({ signal }) => read<Overview>(base(cluster), signal, (b) => Array.isArray(b.clusters), 'its overview'),
    ...REFRESH,
  });
}

export function clusterQuery(cluster: string, namespace: string, name: string) {
  return queryOptions({
    queryKey: [KEY, 'cluster', cluster, namespace, name] as const,
    queryFn: ({ signal }) => read<Detail>(at(cluster, namespace, name), signal, (b) => Array.isArray(b.nodes) && typeof b.cluster === 'object', 'a cluster'),
    ...REFRESH,
  });
}

export function stateQuery(cluster: string, namespace: string, name: string, user = '') {
  return queryOptions({
    queryKey: [KEY, 'state', cluster, namespace, name, user] as const,
    queryFn: ({ signal }) =>
      read<State>(`${at(cluster, namespace, name)}/brokers`, signal, (b) => Array.isArray(b.brokers) && Array.isArray(b.topics), 'its brokers', body(user)),
    ...ONCE,
  });
}

export function topicQuery(cluster: string, namespace: string, name: string, topic: string, user = '') {
  return queryOptions({
    queryKey: [KEY, 'topic', cluster, namespace, name, topic, user] as const,
    queryFn: ({ signal }) =>
      read<TopicDetail>(`${at(cluster, namespace, name)}/topic`, signal, (b) => Array.isArray(b.partitions) && Array.isArray(b.config), 'a topic', body(user, { topic })),
    ...ONCE,
  });
}

/** Every group, or those that read one topic. */
export function groupsQuery(cluster: string, namespace: string, name: string, topic?: string, user = '') {
  return queryOptions({
    queryKey: [KEY, 'groups', cluster, namespace, name, topic ?? '', user] as const,
    queryFn: ({ signal }) =>
      read<Groups>(`${at(cluster, namespace, name)}/groups`, signal, (b) => Array.isArray(b.groups) && typeof b.complete === 'boolean', 'its groups', body(user, topic === undefined ? {} : { topic })),
    ...ONCE,
  });
}

export function groupQuery(cluster: string, namespace: string, name: string, group: string, user = '') {
  return queryOptions({
    queryKey: [KEY, 'group', cluster, namespace, name, group, user] as const,
    queryFn: ({ signal }) =>
      read<GroupDetail>(`${at(cluster, namespace, name)}/group`, signal, (b) => Array.isArray(b.partitions) && Array.isArray(b.members), 'a group', body(user, { group })),
    ...ONCE,
  });
}

export function aclsQuery(cluster: string, namespace: string, name: string, user = '') {
  return queryOptions({
    queryKey: [KEY, 'acls', cluster, namespace, name, user] as const,
    queryFn: ({ signal }) =>
      read<Rules>(`${at(cluster, namespace, name)}/acls`, signal, (b) => Array.isArray(b.principals) && typeof b.configured === 'boolean', 'its ACLs', body(user)),
    ...ONCE,
  });
}

/** The messages asked for, page after page; `run` counts how often they were,
 *  as asking again starts from the first page. Nothing of them is kept once the
 *  page is left. */
export function messagesQuery(cluster: string, namespace: string, name: string, ask: Ask, run: number, user = '') {
  return infiniteQueryOptions({
    queryKey: [KEY, 'messages', cluster, namespace, name, ask, run, user] as const,
    queryFn: ({ signal, pageParam }) =>
      read<Messages>(`${at(cluster, namespace, name)}/messages`, signal, (b) => Array.isArray(b.messages) && Array.isArray(b.next) && Array.isArray(b.skipped), 'its messages', body(user, { ...ask, at: pageParam })),
    initialPageParam: [] as Place[],
    getNextPageParam: (last) => (last.next.length === 0 ? undefined : last.next),
    ...ONCE,
    gcTime: 0,
  });
}
