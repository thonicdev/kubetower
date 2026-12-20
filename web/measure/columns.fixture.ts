import type { Cell, Column } from '../ui/src/api';
import type { components } from '../ui/src/api/schema';

type ColumnField = components['schemas']['ColumnField'];
import { OVERVIEW_ANSWERS, OVERVIEW_CLUSTER } from './overview.fixture';
import { listsAnswers } from './pods.fixture';

/**
 * Custom columns (#232). Fictional Deployments and cert-manager Certificates,
 * and **a stand-in for the server**: the field tree
 * (`GET /api/c/{cluster}/fields?kind=`), the projection of `?field=` into cells
 * and the columns `?field=` and `?extra=` add to the page are computed here
 * from whole objects, in the shapes `internal/fieldpath` and
 * `internal/web/addedcolumns.go` answer with. The console keeps no preferences
 * here (`preferences: false`), so the arrangement is the browser's.
 */

const CLUSTER = OVERVIEW_CLUSTER;
type Json = null | boolean | number | string | Json[] | { [key: string]: Json };
type Obj = { [key: string]: Json };

function container(name: string, image: string, pull: string, env: number, probe: boolean): Obj {
  return {
    name,
    image,
    imagePullPolicy: pull,
    ...(env === 0 ? {} : { env: Array.from({ length: env }, (_, at) => ({ name: `VAR_${String(at)}`, value: 'x' })) }),
    ports: [{ containerPort: 8080, protocol: 'TCP' }],
    resources: { requests: { cpu: '100m', memory: '128Mi' }, limits: { memory: '256Mi' } },
    ...(probe ? { readinessProbe: { httpGet: { path: '/ready', port: 8080 }, periodSeconds: 10 } } : {}),
    terminationMessagePolicy: 'File',
  };
}

function deployment(name: string, namespace: string, containers: Obj[], ready: string, age: string): Obj {
  return {
    apiVersion: 'apps/v1',
    kind: 'Deployment',
    metadata: { name, namespace, labels: { app: name, team: namespace }, annotations: { 'deployment.kubernetes.io/revision': '4' }, _age: age, _ready: ready },
    spec: {
      replicas: 2,
      selector: { matchLabels: { app: name } },
      strategy: { type: 'RollingUpdate' },
      template: {
        metadata: { labels: { app: name } },
        spec: { serviceAccountName: name, containers, ...(namespace === 'payments' ? { nodeSelector: { pool: 'secure' } } : {}) },
      },
    },
    status: { replicas: 2, readyReplicas: 2, updatedReplicas: 2, availableReplicas: 2 },
  };
}

const DEPLOYMENTS: Obj[] = [
  deployment('ledger-api', 'payments', [container('api', 'ghcr.io/example/ledger-api:1.14.2', 'IfNotPresent', 7, true)], '2/2', '3d'),
  deployment('ledger-worker', 'payments', [container('worker', 'ghcr.io/example/ledger-worker:1.14.2', 'IfNotPresent', 4, false)], '1/1', '3d'),
  deployment(
    'storefront-web',
    'shop-prod',
    [container('web', 'ghcr.io/example/storefront:4.2.0', 'Always', 12, true), container('envoy', 'envoyproxy/envoy:v1.31', 'IfNotPresent', 0, true)],
    '3/3',
    '6h',
  ),
  deployment('cart', 'shop-prod', [container('cart', 'ghcr.io/example/cart:2.0.1', 'IfNotPresent', 0, false)], '2/2', '12d'),
  deployment('grafana', 'observability', [container('grafana', 'grafana/grafana:11.3.0', 'IfNotPresent', 3, true)], '1/1', '40d'),
  deployment('argocd-server', 'argocd', [container('server', 'quay.io/argoproj/argocd:v3.1.0', 'Always', 9, true)], '1/1', '61d'),
];

function column(label: string, order: number, extra: Partial<Column> = {}): Column {
  return {
    key: `${label.toLowerCase().replace(/ /g, '-')}-${String(order)}`,
    label,
    visible: true,
    order,
    sortable: true,
    secondary: false,
    gauged: false,
    copyable: false,
    prose: false,
    filterable: false,
    role: order === 0 ? 'name' : order === 1 ? 'namespace' : label === 'Age' ? 'age' : 'other',
    ...extra,
  };
}
const END: Partial<Column> = { align: 'end' };

const DEPLOYMENT_COLUMNS = [
  column('Name', 0),
  column('Namespace', 1),
  column('Ready', 2, END),
  column('Up-to-date', 3, END),
  column('Available', 4, END),
  column('Image', 5),
  column('Age', 6, END),
];

// ---- JSONPath, the subset the picker writes, plus the `[?(@.type=="X")]` filter of printer columns

function step(values: Json[], segment: string): Json[] {
  const filter = /^(\w+)\[\?\(@\.(\w+)=="([^"]*)"\)\]$/.exec(segment);
  const star = /^(\w+)\[\*\]$/.exec(segment);
  const out: Json[] = [];
  for (const value of values) {
    if (value === null || typeof value !== 'object' || Array.isArray(value)) continue;
    if (filter !== null) {
      const list = value[filter[1] ?? ''];
      if (Array.isArray(list)) {
        for (const item of list) {
          if (item !== null && typeof item === 'object' && !Array.isArray(item) && item[filter[2] ?? ''] === filter[3]) out.push(item);
        }
      }
    } else if (star !== null) {
      const list = value[star[1] ?? ''];
      if (Array.isArray(list)) out.push(...list);
    } else if (segment in value) {
      out.push(value[segment] as Json);
    }
  }
  return out;
}

function evaluate(object: Json, path: string): Json[] {
  return path
    .split(/\.(?![^[]*\])/)
    .filter((part) => part !== '')
    .reduce<Json[]>((values, segment) => step(values, segment), [object]);
}

/** Per container: the field's path below `containers[*]`, evaluated on each. */
function perContainer(object: Json, path: string): { name: string; values: Json[] }[] {
  const at = path.indexOf('containers[*]');
  if (at < 0) return [];
  const head = path.slice(0, at + 'containers[*]'.length);
  const tail = path.slice(at + 'containers[*]'.length);
  return evaluate(object, head).map((one) => ({
    name: typeof one === 'object' && one !== null && !Array.isArray(one) ? String(one.name ?? '?') : '?',
    values: tail === '' ? [one] : evaluate(one, tail),
  }));
}

const DASH = { text: '—' };

function scalar(value: Json): string {
  return value === null || typeof value === 'object' ? JSON.stringify(value) : String(value);
}

function cellFor(object: Json, render: string, path: string): Cell {
  if (render === 'per-container') {
    const each = perContainer(object, path);
    if (each.every((one) => one.values.length === 0)) return DASH;
    const parts = each.map((one) => `${one.name}: ${one.values.length === 0 ? '—' : one.values.map(scalar).join(', ')}`);
    return { text: parts.join(', ') };
  }
  if (render === 'present') {
    const each = perContainer(object, path);
    if (each.length > 1) {
      const set = each.filter((one) => one.values.length > 0).length;
      if (set === 0) return DASH;
      if (set === each.length) return { text: '✓', tone: 'ok' };
      return { text: `${String(set)}/${String(each.length)}`, tone: 'warn', hint: each.map((one) => `${one.name}: ${one.values.length > 0 ? '✓' : '—'}`).join('\n') };
    }
    return evaluate(object, path).length > 0 ? { text: '✓', tone: 'ok' } : DASH;
  }
  const values = evaluate(object, path);
  if (values.length === 0) return DASH;
  if (render === 'count') {
    const total = values.reduce<number>(
      (sum, value) => sum + (Array.isArray(value) ? value.length : value !== null && typeof value === 'object' ? Object.keys(value).length : 1),
      0,
    );
    return { text: String(total), sort: total };
  }
  const text = [...new Set(values.map(scalar))].join(', ');
  return { text };
}

// ---- The field tree, the union over the objects read

interface Node {
  name: string;
  path: string;
  type: string;
  seen: number;
  children?: Node[];
}

const MAPS = new Set(['labels', 'annotations', 'matchLabels', 'nodeSelector', 'requests', 'limits']);

function typeOf(name: string, value: Json): string {
  if (Array.isArray(value)) return 'array';
  if (value === null) return 'string';
  if (typeof value === 'object') return MAPS.has(name) ? 'map' : 'object';
  if (typeof value === 'number') return Number.isInteger(value) ? 'integer' : 'number';
  if (typeof value === 'boolean') return 'boolean';
  return 'string';
}

function merge(into: Map<string, Node & { kids: Map<string, unknown> }>, base: string, value: Obj, counted: Set<string>): void {
  for (const [name, child] of Object.entries(value)) {
    if (name.startsWith('_')) continue;
    const type = typeOf(name, child);
    // A list is named without `[*]`, as the server names it; its elements'
    // fields are read through it.
    const path = `${base}.${name}`;
    let node = into.get(name);
    if (node === undefined) {
      node = { name, path, type, seen: 0, kids: new Map() };
      into.set(name, node);
    }
    if (!counted.has(path)) {
      node.seen += 1;
      counted.add(path);
    }
    const kids = node.kids as Map<string, Node & { kids: Map<string, unknown> }>;
    if (type === 'array') {
      for (const item of child as Json[]) {
        if (item !== null && typeof item === 'object' && !Array.isArray(item)) merge(kids, `${path}[*]`, item, counted);
      }
    } else if (type === 'object' || type === 'map') {
      merge(kids, path, child as Obj, counted);
    }
  }
}

function freeze(nodes: Map<string, Node & { kids: Map<string, unknown> }>): Node[] {
  return [...nodes.values()].map(({ kids, ...node }) => {
    const children = freeze(kids as Map<string, Node & { kids: Map<string, unknown> }>);
    return children.length === 0 ? node : { ...node, children };
  });
}

function fieldTree(objects: readonly Obj[]): Node[] {
  const root = new Map<string, Node & { kids: Map<string, unknown> }>();
  for (const object of objects) merge(root, '', object, new Set());
  return freeze(root);
}

// ---- Certificates: a CRD with printer columns

const CERT_COLUMNS = [
  column('Name', 0),
  column('Namespace', 1),
  column('Ready', 2),
  column('Secret', 3),
  column('Age', 4, END),
];

function certificate(name: string, namespace: string, ready: 'True' | 'False', issuer: string, message: string, age: string): Obj {
  return {
    apiVersion: 'cert-manager.io/v1',
    kind: 'Certificate',
    metadata: { name, namespace, labels: { app: name }, _age: age },
    spec: {
      secretName: `${name}-tls`,
      dnsNames: [`${name}.example.com`],
      issuerRef: { name: issuer, kind: 'ClusterIssuer', group: 'cert-manager.io' },
      privateKey: { algorithm: 'ECDSA', size: 256, rotationPolicy: 'Always' },
      duration: '2160h0m0s',
      renewBefore: '360h0m0s',
    },
    status: {
      conditions: [{ type: 'Ready', status: ready, reason: ready === 'True' ? 'Ready' : 'Issuing', message, lastTransitionTime: '2026-11-20T10:00:00Z' }],
      notAfter: '2027-02-18T10:00:00Z',
      renewalTime: '2027-02-03T10:00:00Z',
      revision: 3,
    },
  };
}

const CERTIFICATES: Obj[] = [
  certificate('storefront', 'shop-prod', 'True', 'letsencrypt-prod', 'Certificate is up to date and has not expired', '42d'),
  certificate('ledger-api', 'payments', 'True', 'letsencrypt-prod', 'Certificate is up to date and has not expired', '30d'),
  certificate('grafana', 'observability', 'False', 'internal-ca', 'Issuing certificate as Secret does not exist', '2m'),
];

const CERT_PRINTERS = [
  { name: 'Ready', jsonPath: '.status.conditions[?(@.type=="Ready")].status', type: 'string', priority: 0, shown: true },
  { name: 'Secret', jsonPath: '.spec.secretName', type: 'string', priority: 0, shown: true },
  { name: 'Issuer', jsonPath: '.spec.issuerRef.name', type: 'string', priority: 1, shown: false },
  { name: 'Status', jsonPath: '.status.conditions[?(@.type=="Ready")].message', type: 'string', priority: 1, shown: false },
  { name: 'Age', jsonPath: '.metadata.creationTimestamp', type: 'date', priority: 0, shown: true },
];

export const CERTIFICATES_KIND = 'certificates.cert-manager.io';
export const CERTIFICATES_PATH = `/c/${CLUSTER}/${CERTIFICATES_KIND}`;

// ---- The answers

function rows(objects: readonly Obj[], columns: readonly Column[], texts: (object: Obj) => string[], fields: readonly string[]) {
  return objects.map((object) => {
    const meta = object.metadata as Obj;
    const name = String(meta.name);
    const namespace = String(meta.namespace);
    const cells: Record<string, Cell> = {};
    [name, namespace, ...texts(object)].forEach((text, at) => {
      cells[columns[at]?.key as string] = { text };
    });
    for (const field of fields) {
      const split = field.indexOf(':');
      cells[`f:${field}`] = cellFor(object, field.slice(0, split), field.slice(split + 1));
    }
    return { id: `${namespace}/${name}`, name, namespace, cells };
  });
}

function deploymentTexts(object: Obj): string[] {
  const meta = object.metadata as Obj;
  const ready = String(meta._ready);
  const images = evaluate(object, '.spec.template.spec.containers[*].image').map(scalar).join(', ');
  return [ready, ready.split('/')[1] ?? '', ready.split('/')[1] ?? '', images, String(meta._age)];
}

function certTexts(object: Obj): string[] {
  const meta = object.metadata as Obj;
  return [scalar(evaluate(object, CERT_PRINTERS[0]?.jsonPath ?? '')[0] ?? null), scalar(evaluate(object, '.spec.secretName')[0] ?? null), String(meta._age)];
}

/** The static half: the shell, the menu, preferences kept in this browser. */
export function columnsAnswers(): Readonly<Record<string, unknown>> {
  const base = listsAnswers();
  return {
    ...base,
    '/api/capabilities': { ...(OVERVIEW_ANSWERS['/api/capabilities'] as object), preferences: false },
    // On the first hotbar, so the rail draws its tiles (the shared fixture's
    // clusters carry no bar, and the rail then says every tile is hidden).
    '/api/clusters': {
      ...(OVERVIEW_ANSWERS['/api/clusters'] as { items: object[] }),
      items: (OVERVIEW_ANSWERS['/api/clusters'] as { items: object[] }).items.map((one) => ({ ...one, bar: 1 })),
    },
  };
}

/** The field's own name, as `fieldpath.Heading` gives it. */
function heading(path: string): string {
  const last = path.split(/\.(?![^[]*\])/).pop() ?? path;
  return last.replace(/\[.*\]$/, '') || path;
}

/**
 * The page's columns with the custom ones (`f:<render>:<path>`) and the
 * extensions' (`x.<ext>.<col>`) the read asked for, drawn before Age, as
 * `internal/web/addedcolumns.go` adds them.
 */
/** A field spec's render, as the server accepts it. */
function renderOf(render: string): ColumnField['render'] {
  if (render === 'value' || render === 'count' || render === 'present' || render === 'per-container') return render;
  throw new Error(`no such render: ${render}`);
}

function withAdded(declared: readonly Column[], fields: readonly string[], extras: readonly string[]): Column[] {
  const age = declared.length - 1;
  const added: Column[] = [
    ...fields.map((spec): Column => {
      const split = spec.indexOf(':');
      const render = renderOf(spec.slice(0, split));
      const path = spec.slice(split + 1);
      return {
        ...column(heading(path), 0, render === 'count' ? END : {}),
        key: `f:${spec}`,
        sortable: false,
        role: 'other',
        field: { render, path },
      };
    }),
    ...extras.map((key): Column => ({ ...column('', 0), key, sortable: false, role: 'other' })),
  ];
  return [
    ...declared.map((one, at) => (at >= age ? { ...one, order: at + added.length } : one)),
    ...added.map((one, at) => ({ ...one, order: age + at })),
  ];
}

/** The dynamic half: the list reads with their `field` and `extra` parameters, and the field trees. */
export function columnsAnswer(url: URL): unknown {
  const path = decodeURIComponent(url.pathname);
  const fields = url.searchParams.getAll('field');
  const extras = url.searchParams.getAll('extra');
  if (path === `/api/c/${CLUSTER}/r/deployments`) {
    return {
      state: 'ok',
      data: {
        kind: 'deployments',
        label: 'Deployments',
        namespaced: true,
        refreshSeconds: 60,
        count: DEPLOYMENTS.length,
        columns: withAdded(DEPLOYMENT_COLUMNS, fields, extras),
        rows: rows(DEPLOYMENTS, DEPLOYMENT_COLUMNS, deploymentTexts, fields),
      },
    };
  }
  if (path === `/api/c/${CLUSTER}/r/${CERTIFICATES_KIND}`) {
    return {
      state: 'ok',
      data: {
        kind: CERTIFICATES_KIND,
        label: 'Certificates',
        namespaced: true,
        refreshSeconds: 60,
        count: CERTIFICATES.length,
        columns: withAdded(CERT_COLUMNS, fields, extras),
        rows: rows(CERTIFICATES, CERT_COLUMNS, certTexts, fields),
      },
    };
  }
  if (path === `/api/c/${CLUSTER}/fields`) {
    const kind = url.searchParams.get('kind');
    if (kind === 'deployments') {
      const preview = url.searchParams.get('preview');
      const split = preview?.indexOf(':') ?? -1;
      const cells =
        preview === null || split < 0
          ? undefined
          : DEPLOYMENTS.slice(0, 3).map((object) => {
              const meta = object.metadata as Obj;
              return {
                name: String(meta.name),
                namespace: String(meta.namespace),
                text: String(cellFor(object, preview.slice(0, split), preview.slice(split + 1)).text),
              };
            });
      return {
        state: 'ok',
        data: { kind, sampled: DEPLOYMENTS.length, of: DEPLOYMENTS.length, fields: fieldTree(DEPLOYMENTS), ...(cells === undefined ? {} : { preview: cells }) },
      };
    }
    if (kind === CERTIFICATES_KIND) {
      return {
        state: 'ok',
        data: { kind, sampled: CERTIFICATES.length, of: CERTIFICATES.length, fields: fieldTree(CERTIFICATES), printerColumns: CERT_PRINTERS },
      };
    }
  }
  return undefined;
}
