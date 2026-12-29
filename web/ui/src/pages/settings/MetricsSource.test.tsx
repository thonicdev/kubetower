import { fireEvent, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { resetKeyboardStack } from '../../keyboard/stack';
import { mountApp } from '../../testing/harness';

/**
 * The metrics source of one cluster of Settings › Clusters: a badge for what
 * answers with the discovery's line in its tooltip, and a window that sets it.
 * Under the server profile, the deployment's source, read only.
 */

afterEach(() => {
  vi.unstubAllGlobals();
  resetKeyboardStack();
});

const SESSION = { identity: 'alice', idleExpiresAt: '2999-01-01T00:00:00Z', absoluteExpiresAt: '2999-01-01T00:00:00Z' };
const SETTINGS = {
  general: {},
  archive: { state: 'absent', reason: { code: 'not_installed', message: 'no archive' } },
  nodeShell: { enabled: false, available: false },
  info: { statePath: '/state', statePersistent: true, kubeconfigFiles: [], listenAddress: '127.0.0.1:5823', withoutPassword: true, version: 'kubetower test', development: false },
};

type Source = Record<string, unknown>;

const VM: Source = {
  source: 'vm/vmselect-main:8481/select/0/prometheus',
  editable: true,
  kind: 'prometheus',
  engine: 'victoriametrics',
  address: 'vm/vmselect-main:8481/select/0/prometheus',
  transport: 'proxy',
  detail: 'service vm/vmselect-main:8481/select/0/prometheus found via the source set in Settings, reached by proxy, answered by VictoriaMetrics',
};
const NONE: Source = {
  source: '',
  editable: true,
  kind: 'none',
  detail: 'the cluster answered: no Prometheus service matched, and metrics.k8s.io is not registered',
};

interface Sent {
  path: string;
  body: unknown;
}

/** Answers the page's reads, and a PUT with `onPut`. */
function serve(sources: Record<string, Source>, onPut?: (cluster: string, body: { source: string }) => { status: number; body: unknown }): Sent[] {
  const sent: Sent[] = [];
  vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
    const raw = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
    const path = decodeURIComponent(raw.split('?')[0] ?? raw);
    const json = (status: number, body: unknown) =>
      Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' } }));
    const match = /^\/api\/c\/([^/]+)\/metrics\/source$/.exec(path);
    if (match !== null && init?.method === 'PUT') {
      const body = JSON.parse(String(init.body)) as { source: string };
      sent.push({ path, body });
      const reply = onPut?.(match[1] ?? '', body) ?? { status: 500, body: {} };
      return json(reply.status, reply.body);
    }
    if (match !== null) {
      const found = sources[match[1] ?? ''];
      return found === undefined ? json(404, { status: 404, title: 'Not Found', detail: 'unknown cluster' }) : json(200, found);
    }
    const reads: Record<string, unknown> = {
      '/api/session': SESSION,
      '/api/settings': SETTINGS,
      '/api/clusters': {
        state: 'ok',
        items: Object.keys(sources).map((name) => ({ name, label: name, state: 'ok' })),
      },
    };
    const read = reads[path];
    return read === undefined ? json(404, { status: 404, title: 'Not Found', detail: `no stub for ${path}` }) : json(200, read);
  });
  return sent;
}

/** The row of a cluster. */
function tile(name = 'lab'): HTMLElement {
  const found = document.querySelector<HTMLElement>(`[data-context="${name}"]`);
  if (found === null) throw new Error(`no row for ${name}`);
  return found;
}

/** Its window, opened from its row. */
function openWindow(name = 'lab'): HTMLElement {
  fireEvent.click(tile(name).querySelector('[data-cluster-edit]') as HTMLElement);
  return drawn();
}

function drawn(): HTMLElement {
  const found = document.querySelector<HTMLElement>('[role="dialog"]');
  if (found === null) throw new Error('no window is open');
  return found;
}

function badge(name?: string): HTMLElement {
  const found = tile(name).querySelector<HTMLElement>('[data-source-state]');
  if (found === null) throw new Error('no badge');
  return found;
}

/** The badge's own words, without the detail a press shows. */
function pill(name?: string): string | undefined {
  return badge(name).querySelector('[data-pill]')?.textContent;
}

async function settled(state: string, name?: string): Promise<void> {
  await waitFor(() => {
    expect(badge(name).getAttribute('data-source-state')).toBe(state);
  });
}

const PROMETHEUS: Source = {
  source: '',
  editable: true,
  kind: 'prometheus',
  engine: 'prometheus',
  address: 'monitoring/kps-prometheus:9090',
  transport: 'proxy',
  detail: 'service monitoring/kps-prometheus:9090 found via app=kube-prometheus-stack-prometheus, reached by proxy',
};

describe("a cluster's metrics source", () => {
  it('is drawn for each cluster, and names what answers', async () => {
    serve({ 'prod-eu': PROMETHEUS, vm: VM, lab: NONE, small: { source: '', editable: true, kind: 'metrics-server', detail: 'no history' } });
    mountApp('/settings/clusters');

    await settled('none');
    await settled('metrics-server', 'small');
    expect(pill('prod-eu')).toBe('Prometheus');
    expect(badge('prod-eu').querySelector('[title]')?.getAttribute('title')).toContain('kube-prometheus-stack-prometheus');
    expect(pill('vm')).toBe('VictoriaMetrics');
    expect(pill('small')).toBe('metrics-server');
    expect(badge().textContent).toContain('No metrics available');
    expect(badge().querySelector('[title]')?.getAttribute('title')).toContain('metrics.k8s.io is not registered');
  });

  it('is set in a window, which closes on what the cluster answers then', async () => {
    const sent = serve({ lab: NONE }, (_cluster, body) => ({ status: 200, body: { ...VM, source: body.source, address: body.source, persisted: true } }));
    mountApp('/settings/clusters');
    await settled('none');

    const opened = openWindow();
    const input = opened.querySelector('input') as HTMLInputElement;
    const save = opened.querySelector('button[type="submit"]') as HTMLButtonElement;
    expect(input.value).toBe('');
    expect(save.disabled).toBe(true);
    fireEvent.change(input, { target: { value: ' vm/vmsingle-main:8428 ' } });
    expect(save.disabled).toBe(false);
    fireEvent.click(save);

    await waitFor(() => {
      expect(document.querySelector('[role="dialog"]')).toBeNull();
    });
    expect(pill()).toBe('VictoriaMetrics');
    expect(sent).toEqual([{ path: '/api/c/lab/metrics/source', body: { source: 'vm/vmsingle-main:8428' } }]);
  });

  it('is cleared by emptying the field', async () => {
    const sent = serve({ lab: VM }, () => ({ status: 200, body: { ...PROMETHEUS, persisted: true } }));
    mountApp('/settings/clusters');
    await settled('found');

    const opened = openWindow();
    const input = opened.querySelector('input') as HTMLInputElement;
    expect(input.value).toBe('vm/vmselect-main:8481/select/0/prometheus');
    fireEvent.change(input, { target: { value: '' } });
    fireEvent.click(opened.querySelector('button[type="submit"]') as HTMLButtonElement);
    await waitFor(() => {
      expect(pill()).toBe('Prometheus');
    });
    expect(sent).toEqual([{ path: '/api/c/lab/metrics/source', body: { source: '' } }]);
  });

  it('says why a source was refused, keeps what was typed and the badge', async () => {
    serve({ lab: NONE }, () => ({ status: 400, body: { status: 400, title: 'Bad Request', detail: '"vmsingle" is not namespace/service:port[/path]' } }));
    mountApp('/settings/clusters');
    await settled('none');

    const opened = openWindow();
    fireEvent.change(opened.querySelector('input') as HTMLInputElement, { target: { value: 'vmsingle' } });
    fireEvent.click(opened.querySelector('button[type="submit"]') as HTMLButtonElement);
    await waitFor(() => {
      expect(drawn().querySelector('[role="alert"]')?.textContent).toContain('namespace/service:port');
    });
    expect(drawn().querySelector('input')?.value).toBe('vmsingle');
    expect(badge().getAttribute('data-source-state')).toBe('none');
  });

  it('stays open to say a source is not kept after a restart', async () => {
    serve({ lab: NONE }, (_cluster, body) => ({ status: 200, body: { ...VM, source: body.source, persisted: false, note: 'in effect until a restart' } }));
    mountApp('/settings/clusters');
    await settled('none');

    const opened = openWindow();
    fireEvent.change(opened.querySelector('input') as HTMLInputElement, { target: { value: 'vm/vmsingle:8428' } });
    fireEvent.click(opened.querySelector('button[type="submit"]') as HTMLButtonElement);
    await waitFor(() => {
      expect(drawn().textContent).toContain('in effect until a restart');
    });
  });

  it("is the deployment's under the server profile: read, with nothing to press", async () => {
    serve({ 'in-cluster': { ...VM, source: 'vm/vmsingle-main:8428', address: 'vm/vmsingle-main:8428', editable: false } });
    mountApp('/settings/clusters');

    await settled('found', 'in-cluster');
    expect([...tile('in-cluster').querySelectorAll('button')].filter((each) => each.closest('[data-detail-tip]') === null)).toEqual([]);
    expect(tile('in-cluster').textContent).toContain('vm/vmsingle-main:8428');
  });
});
