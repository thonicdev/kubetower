import { queryOptions } from '@tanstack/react-query';
import { ApiError, EnvelopeError, NotJsonError, request } from '@kubetower/ui';

/** What `extras/dns` answers at `/x/{cluster}/dns/stats`, typed as `dns.go` writes it. A null is a figure the window did not hold. */

export const KEY = 'dns';

export const SPANS = ['15m', '1h', '6h'] as const;
export type Span = (typeof SPANS)[number];
export const DEFAULT_SPAN: Span = '1h';

export type State = 'read' | 'no-prometheus' | 'unreadable' | 'empty';

export interface Figures {
  qps: number;
  nxdomain: number | null;
  servfail: number | null;
  p50: number | null;
  p99: number | null;
  cacheHit: number | null;
}

export interface Pod {
  pod: string;
  node?: string;
  figures: Figures | null;
}

export interface Upstream {
  to: string;
  qps: number;
  errQps: number;
  p99: number | null;
  healthFailPs: number;
  answers: boolean;
  /** The zones the Corefile forwards to it, when it was read. */
  zones?: string[];
}

/** One zone CoreDNS serves; `servfail` is a share of its answers. */
export interface Zone {
  zone: string;
  qps: number;
  servfail: number | null;
  p99: number | null;
}

export type Points = [number, number][];

export interface Series {
  step: number;
  qps: Points;
  byRcode: Record<string, Points>;
  p50: Points;
  p99: Points;
  cacheHit: Points;
}

export interface Stats {
  state: State;
  detail?: string;
  span: string;
  namespace?: string;
  version?: string;
  partial?: string;
  readAt?: string;
  now?: Figures;
  series?: Series;
  pods: Pod[];
  upstreams: Upstream[];
  /** The busiest zones, at most 50, busiest first; `zonesLeftOut` counts the others. */
  zones?: Zone[];
  zonesLeftOut?: number;
  /** Why the zones could not be read, whenever their query failed, whatever else did. */
  zonesFailed?: string;
}

/** Seconds between two reads of an open page: the span's step, never under 15 s. */
export const POLL_MS: Record<Span, number> = { '15m': 15_000, '1h': 30_000, '6h': 120_000 };

interface Problem {
  message?: string;
  detail?: string;
}

function said(error: unknown): unknown {
  if (error instanceof NotJsonError && error.status === 404) return new ApiError(404, error.excerpt ?? 'DNS is not turned on for this cluster.');
  if (!(error instanceof ApiError) || error instanceof NotJsonError || error instanceof EnvelopeError) return error;
  const problem = error.body as Problem | undefined;
  if (typeof problem?.message !== 'string' || problem.message === '') return error;
  return new ApiError(error.status, problem.message, error.body);
}

/** A read the cluster refused for the person, as against one that failed. */
export function isRefused(error: unknown): boolean {
  if (!(error instanceof ApiError) || error.status !== 403) return false;
  return (error.body as { code?: unknown } | undefined)?.code === 'list_forbidden';
}

export async function getStats(cluster: string, span: Span, signal?: AbortSignal): Promise<Stats> {
  const path = `/x/${encodeURIComponent(cluster)}/${KEY}/stats?${new URLSearchParams({ span }).toString()}`;
  let body: Stats;
  try {
    body = await request<Stats>(path, signal === undefined ? {} : { signal });
  } catch (error) {
    throw said(error);
  }
  if (typeof body.state !== 'string' || !Array.isArray(body.pods) || !Array.isArray(body.upstreams)) {
    throw new EnvelopeError('DNS answered without its state and its pods', body);
  }
  return body;
}

/**
 * One read per cluster and span. Asked again only while the page is on screen:
 * the interval stops in a hidden window and with the view that closes.
 */
export function statsQuery(cluster: string, span: Span) {
  return queryOptions({
    queryKey: [KEY, 'stats', cluster, span] as const,
    queryFn: ({ signal }) => getStats(cluster, span, signal),
    staleTime: POLL_MS[span] / 2,
    refetchInterval: POLL_MS[span],
    refetchIntervalInBackground: false,
  });
}

/** Reads still in flight, so that the Pods list's two columns, asked together,
 *  read once. Dropped as they settle. The columns' `cells` get no query client,
 *  so this cannot be the page's `statsQuery`; the server's cache stays shared. */
const shared = new Map<string, Promise<Stats>>();

/** `getStats`, shared between the callers that ask while it is in flight. No
 *  signal: one caller leaving does not cancel the others' read. */
export function sharedStats(cluster: string, span: Span): Promise<Stats> {
  const key = `${cluster}\u0000${span}`;
  const found = shared.get(key);
  if (found !== undefined) return found;
  const asked = getStats(cluster, span);
  shared.set(key, asked);
  const drop = () => shared.delete(key);
  asked.then(drop, drop);
  return asked;
}

/** How many reads are in flight: for tests. */
export function sharedInFlight(): number {
  return shared.size;
}
