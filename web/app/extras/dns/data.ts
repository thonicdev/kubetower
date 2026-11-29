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

/** Reads still in flight or just settled, so that the Pods list's two columns,
 *  asked together, read once. Kept {@link SHARED_MS} after they settle. */
const shared = new Map<string, { asked: Promise<Stats>; settled?: number }>();

/** How long a settled read still answers a caller that asks in the same moment. */
export const SHARED_MS = 2_000;

/** `getStats`, shared between the callers that ask within the same moment. No
 *  signal: one caller leaving does not cancel the others' read. */
export function sharedStats(cluster: string, span: Span): Promise<Stats> {
  const key = `${cluster}\u0000${span}`;
  const found = shared.get(key);
  if (found !== undefined && (found.settled === undefined || Date.now() - found.settled < SHARED_MS)) return found.asked;
  const one: { asked: Promise<Stats>; settled?: number } = { asked: getStats(cluster, span) };
  shared.set(key, one);
  const settle = () => {
    one.settled = Date.now();
  };
  one.asked.then(settle, () => {
    if (shared.get(key) === one) shared.delete(key);
  });
  return one.asked;
}

/** Forgets every shared read: for tests. */
export function resetSharedStats(): void {
  shared.clear();
}
