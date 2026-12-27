// Settings › Extra › Custom and a custom extra's page (#496), over a stateful
// shim of `/api/extras/custom*`: a proposal reviewed and installed, drawn,
// turned off, removed. Every name is made up.

import type { components } from '../ui/src/api/schema';

type CustomExtra = components['schemas']['CustomExtra'];
type CustomView = components['schemas']['CustomView'];

const SUM_A = '3f9a6c1e2b7d40a58e91c2f4b6d8e0a1c3e5f7092b4d6f8a0c2e4f6a8b0d2e4f';
const SUM_B = 'a17c4e9b02d65f3814e7a9c0b2d4f6e8a0c2e4f6a8b0d2e4f6a8c0e2a4c6e8f0';

const LATENCY: CustomExtra = {
  id: 'api-latency',
  name: 'API latency',
  version: '1.2.0',
  origin: 'file',
  sha256: SUM_A,
  state: 'active',
  installedAt: '2026-12-10T09:12:00Z',
  manifest: {
    queries: [
      {
        id: 'p99',
        query: 'histogram_quantile(0.99, sum by (le, service) (rate(http_request_duration_seconds_bucket[5m])))',
        range: '6h',
        step: '5m',
      },
    ],
    kinds: [],
    views: [{ id: 'p99', title: 'p99 by service', widget: 'timeseries', source: 'p99' }],
  },
};

const PRESSURE: CustomExtra = {
  id: 'node-pressure',
  name: 'Node pressure',
  version: '0.1.0',
  origin: 'claude',
  sha256: SUM_B,
  state: 'review',
  proposedAt: '2026-12-14T08:40:00Z',
  manifest: {
    queries: [
      { id: 'cpu', query: 'sum by (node) (rate(node_cpu_seconds_total{mode!="idle"}[5m]))', range: '3h', step: '1m' },
      { id: 'mem', query: 'sum(node_memory_MemTotal_bytes - node_memory_MemAvailable_bytes) / sum(node_memory_MemTotal_bytes)' },
      { id: 'load', query: 'node_load5' },
    ],
    kinds: [{ id: 'nodes', version: 'v1', resource: 'nodes' }],
    views: [
      { id: 'cpu', title: 'CPU by node', widget: 'timeseries', source: 'cpu' },
      { id: 'mem', title: 'Memory used', widget: 'value', source: 'mem' },
      { id: 'load', title: 'Load (5m)', widget: 'table', source: 'load' },
      { id: 'nodes', title: 'Nodes', widget: 'objects', source: 'nodes', columns: ['.metadata.labels.kubernetes\\.io/arch'] },
    ],
  },
};

const SUM_C = '5be08d7f1a2c3e4d5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6';
const SUM_D = '0d1e2f3a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f6';

/** API latency 1.3.0 over the installed 1.2.0: one query and one view more,
 *  a table whose query answers a single series with no label, and the p99
 *  view renamed. */
const LATENCY_UPDATE: CustomExtra = {
  ...LATENCY,
  version: '1.3.0',
  origin: 'claude',
  sha256: SUM_C,
  state: 'review',
  proposedAt: '2026-12-14T10:05:00Z',
  updates: '1.2.0',
  diff: {
    addedQueries: [{ id: 'errors', query: 'sum(rate(http_requests_total{code=~"5.."}[5m]))' }],
    removedQueries: [],
    addedKinds: [],
    removedKinds: [],
  },
  manifest: {
    queries: [...(LATENCY.manifest?.queries ?? []), { id: 'errors', query: 'sum(rate(http_requests_total{code=~"5.."}[5m]))' }],
    kinds: [],
    views: [
      { id: 'p99', title: 'p99 latency by service', widget: 'timeseries', source: 'p99' },
      { id: 'errors', title: '5xx per second', widget: 'table', source: 'errors' },
    ],
  },
};

/** DNS errors, installed but its file changed on disk (no manifest is sent),
 *  and a 0.2.0 over it: every query and every view counts as added. */
const DNS_QUERIES = [
  { id: 'servfail', query: 'sum(rate(coredns_dns_responses_total{rcode="SERVFAIL"}[5m]))' },
  { id: 'nxdomain', query: 'sum by (zone) (rate(coredns_dns_responses_total{rcode="NXDOMAIN"}[5m]))' },
];
const DNS_ON: CustomExtra = {
  id: 'dns-errors',
  name: 'DNS errors',
  version: '0.1.0',
  origin: 'file',
  sha256: '9c8b7a6f5e4d3c2b1a09f8e7d6c5b4a3928170f6e5d4c3b2a1908f7e6d5c4b3a',
  state: 'modified',
  reasons: ['manifest.json: sha256 is not the one pinned'],
  installedAt: '2026-12-11T15:00:00Z',
};
const DNS_UPDATE: CustomExtra = {
  id: 'dns-errors',
  name: 'DNS errors',
  version: '0.2.0',
  origin: 'claude',
  sha256: 'e1d2c3b4a5968778695a4b3c2d1e0f9e8d7c6b5a49382716f5e4d3c2b1a0f9e8',
  state: 'review',
  proposedAt: '2026-12-14T10:40:00Z',
  updates: '0.1.0',
  diff: { addedQueries: DNS_QUERIES, removedQueries: [], addedKinds: [], removedKinds: [] },
  manifest: {
    queries: DNS_QUERIES,
    kinds: [],
    views: [
      { id: 'servfail', title: 'SERVFAIL per second', widget: 'value', source: 'servfail' },
      { id: 'nxdomain', title: 'NXDOMAIN by zone', widget: 'table', source: 'nxdomain' },
    ],
  },
};

/** Node pressure, installed, and its 0.2.0 that drops the load table and its
 *  query. */
const PRESSURE_ON: CustomExtra = { ...PRESSURE, state: 'active', installedAt: '2026-12-14T09:00:00Z' };
delete PRESSURE_ON.proposedAt;
const PRESSURE_UPDATE: CustomExtra = {
  ...PRESSURE,
  version: '0.2.0',
  sha256: SUM_D,
  proposedAt: '2026-12-14T10:20:00Z',
  updates: '0.1.0',
  diff: {
    addedQueries: [],
    removedQueries: [{ id: 'load', query: 'node_load5' }],
    addedKinds: [],
    removedKinds: [],
  },
  manifest: {
    queries: (PRESSURE.manifest?.queries ?? []).filter((query) => query.id !== 'load'),
    kinds: PRESSURE.manifest?.kinds ?? [],
    views: (PRESSURE.manifest?.views ?? []).filter((view) => view.id !== 'load'),
  },
};

/** Installed, with an update held for its new query. */
const HELD: CustomExtra = {
  ...PRESSURE_ON,
  update: { version: '0.2.0', sha256: SUM_D, state: 'held', diff: { addedQueries: [{ id: 'psi', query: 'node_pressure_cpu_waiting_seconds_total' }], removedQueries: [], addedKinds: [], removedKinds: [] } },
};
const OFF: CustomExtra = { ...LATENCY, id: 'checkout-queue-depth', name: 'Checkout queue depth by region', version: '2.10.0', state: 'disabled' };

/** A series of `n` points along a wave, placed from 0 to 1 as the server does. */
function wave(labels: Record<string, string>, phase: number, n = 36): components['schemas']['CustomSeries'] {
  const values = Array.from({ length: n }, (_, i) => 0.4 + 0.25 * Math.sin(i / 5 + phase) + 0.05 * phase);
  return {
    labels,
    points: values.map((v, i) => ({ t: 1765700000 + i * 300, v, x: i / (n - 1), y: v })),
  };
}

const VIEWS: Readonly<Record<string, CustomView>> = {
  'api-latency/p99': {
    id: 'p99',
    title: 'p99 by service',
    widget: 'timeseries',
    series: [wave({ service: 'checkout' }, 0), wave({ service: 'catalog' }, 1.5), wave({ service: 'payments' }, 3)],
    min: 0,
    max: 1,
    start: 1765700000,
    end: 1765710500,
    columns: [],
    rows: [],
    cut: false,
  },
  'api-latency/errors': {
    id: 'errors',
    title: '5xx per second',
    widget: 'table',
    series: [{ labels: {}, points: [{ t: 1765710500, v: 0.42, x: 0.5, y: 0.5 }] }],
    min: 0.42,
    max: 0.42,
    start: 1765710500,
    end: 1765710500,
    columns: [],
    rows: [],
    cut: false,
  },
  'node-pressure/cpu': {
    id: 'cpu',
    title: 'CPU by node',
    widget: 'timeseries',
    series: [wave({ node: 'worker-a1' }, 0.5), wave({ node: 'worker-b2' }, 2), wave({ node: 'worker-c3' }, 4)],
    min: 0,
    max: 1,
    start: 1765700000,
    end: 1765710500,
    columns: [],
    rows: [],
    cut: false,
  },
  'node-pressure/mem': {
    id: 'mem',
    title: 'Memory used',
    widget: 'value',
    series: [{ labels: {}, points: [{ t: 1765710500, v: 0.683, x: 0.5, y: 0.5 }] }],
    min: 0.683,
    max: 0.683,
    start: 1765710500,
    end: 1765710500,
    columns: [],
    rows: [],
    cut: false,
  },
  'node-pressure/load': {
    id: 'load',
    title: 'Load (5m)',
    widget: 'table',
    series: ['worker-a1', 'worker-b2', 'worker-c3'].map((node, i) => ({
      labels: { instance: `${node}:9100`, job: 'node-exporter' },
      points: [{ t: 1765710500, v: 1.2 + i * 0.85, x: 0.5, y: i / 2 }],
    })),
    min: 1.2,
    max: 2.9,
    start: 1765710500,
    end: 1765710500,
    columns: [],
    rows: [],
    cut: false,
  },
  'node-pressure/nodes': {
    id: 'nodes',
    title: 'Nodes',
    widget: 'objects',
    series: [],
    min: 0,
    max: 0,
    start: 0,
    end: 0,
    columns: ['Name', 'Namespace', 'Arch'],
    rows: [
      ['worker-a1', '', 'amd64'],
      ['worker-b2', '', 'amd64'],
      ['worker-c3', '', 'arm64'],
    ],
    cut: false,
  },
};

/** Two of the narrowed scene's views, answered in part: one with series, one
 *  with none. */
const PARTIAL: Readonly<Record<string, Partial<CustomView>>> = {
  cpu: { warnings: ['partial response: store-2.monitoring.example:10901 did not answer within 10s', 'the answer may miss samples'] },
  load: { series: [], warnings: ['partial response: store-2.monitoring.example:10901 did not answer within 10s'] },
};

const json = (status: number, body: unknown): Promise<Response> =>
  Promise.resolve(
    new Response(status === 204 ? null : JSON.stringify(body), {
      status,
      headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' },
    }),
  );

/**
 * Answers the custom extras as the desktop console does, keeping what each
 * write changes: install takes a proposal (or a held update) by version and
 * sha256, the switch turns an installed extra on and off, a removal takes it
 * away. The cluster's menu gains an entry for each active one, as `nav()`
 * appends it. Installed after the scene's fixture, so it answers first.
 */
export function answerCustomExtras(
  cluster: string,
  how: { failList?: boolean | 'later'; narrowed?: boolean; updates?: boolean; states?: boolean } = {},
): void {
  // When the list was first read: one that fails later answers for the two
  // seconds the page takes to start, then no more.
  let listed: number | undefined;
  // Narrowed: the proposal already installed, its objects view narrowed
  // to namespaces that hold none, two others answered in part. Updates: both installed, each with a
  // proposal over it.
  let items: CustomExtra[] =
    how.narrowed === true
      ? [LATENCY, { ...PRESSURE, state: 'active' }]
      : how.states === true
        ? [LATENCY, LATENCY_UPDATE, HELD, DNS_ON, OFF]
      : how.updates === true
        ? [LATENCY, LATENCY_UPDATE, PRESSURE_ON, PRESSURE_UPDATE, DNS_ON, DNS_UPDATE]
        : [LATENCY, PRESSURE];
  const navPath = `/api/c/${cluster}/nav`;
  const views = new RegExp(`^/api/c/${cluster}/extras/custom/([^/]+)/views/([^/]+)$`);
  const real = window.fetch.bind(window);
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url, window.location.href);
    const path = decodeURIComponent(url.pathname);
    const method = init?.method ?? 'GET';
    if (path === navPath) {
      const base = (await (await real(input, init)).json()) as { state: string; data: { groups: unknown[] } };
      const links = items
        .filter((one) => one.state === 'active')
        .map((one) => ({ text: one.name, href: `/c/${cluster}/x/custom/${one.id}` }));
      return json(200, {
        ...base,
        data: {
          ...base.data,
          groups: links.length === 0 ? base.data.groups : [...base.data.groups, { key: 'extra', label: 'Extra', deferred: false, items: links }],
        },
      });
    }
    const drawn = views.exec(path);
    if (drawn !== null) {
      const active = items.some((one) => one.id === drawn[1] && one.state === 'active');
      const view = VIEWS[`${drawn[1] ?? ''}/${drawn[2] ?? ''}`];
      if (!active || view === undefined) return json(200, { state: 'absent', reason: { code: 'unclassified', message: 'no such view' } });
      if (how.narrowed === true && view.widget === 'objects') return json(200, { state: 'ok', data: { ...view, rows: [], cut: true } });
      if (how.narrowed === true && view.id in PARTIAL) return json(200, { state: 'ok', data: { ...view, ...PARTIAL[view.id] } });
      return json(200, { state: 'ok', data: view });
    }
    if (!path.startsWith('/api/extras/custom')) return real(input, init);
    const [, , , , id, what] = path.split('/');
    if (path === '/api/extras/custom' && method === 'GET') {
      if (how.failList === true || (how.failList === 'later' && listed !== undefined && Date.now() - listed > 2_000)) {
        return json(500, { status: 500, title: 'Internal Server Error', code: 'unclassified', detail: 'custom-extras.json: permission denied' });
      }
      listed ??= Date.now();
      return json(200, { items });
    }
    const at = items.findIndex((one) => one.id === id);
    const found = items[at];
    if (found === undefined) return json(404, { status: 404, title: 'Not Found', code: 'not_found', detail: `no custom extra ${id ?? ''}` });
    if (what === 'install' && method === 'POST') {
      // The version sent: a proposal over an installed version replaces it.
      const version = (JSON.parse(String(init?.body ?? '{}')) as { version?: string }).version;
      const chosen = items.find((one) => one.id === id && one.version === version) ?? found;
      const next: CustomExtra = { ...chosen, state: 'active', installedAt: '2026-12-14T09:00:00Z' };
      delete next.proposedAt;
      delete next.updates;
      delete next.diff;
      items = [...items.slice(0, at), next, ...items.slice(at).filter((one) => one.id !== id)];
      return json(200, next);
    }
    if (what === 'enabled' && method === 'PUT') {
      const enabled = (JSON.parse(String(init?.body ?? '{}')) as { enabled?: boolean }).enabled === true;
      const next: CustomExtra = { ...found, state: enabled ? 'active' : 'disabled' };
      items = items.map((one, i) => (i === at ? next : one));
      return json(200, next);
    }
    if (method === 'DELETE') {
      items = items.filter((_, i) => i !== at);
      return json(204, null);
    }
    return json(405, { status: 405, title: 'Method Not Allowed', code: 'invalid_request', detail: `${method} ${path}` });
  };
}
