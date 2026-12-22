import { fireEvent, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { resetKeyboardStack } from '../../keyboard/stack';
import { mountApp } from '../../testing/harness';
import { ANY, choices, DEFAULT_DATABASE, filterActs, person, sourceCount, when } from './AuditTab';
import type { AuditAct } from './data';

/**
 * Settings › Audit: the acts of the console's audit records, newest first,
 * filtered by source, person, tool and cluster; and its three other answers,
 * each drawn its own way.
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

/** One act; `outcome: undefined` is an act with no outcome. */
function act(id: string, part: { [K in keyof AuditAct]?: AuditAct[K] | undefined }): AuditAct {
  const whole: Record<string, unknown> = {
    id,
    time: '2026-12-09T10:00:00Z',
    recorded: 'both',
    source: 'console',
    act: 'write',
    who: 'operator',
    via: 'launch',
    cluster: 'prod',
    verb: 'delete',
    resource: 'pods',
    namespace: 'shop',
    name: 'api-1',
    decision: 'allowed',
    outcome: 'applied',
    ...part,
  };
  for (const key of Object.keys(whole)) if (whole[key] === undefined) delete whole[key];
  return whole as unknown as AuditAct;
}

const ACTS: AuditAct[] = [
  act('m2', { source: 'mcp', act: 'mcp', recorded: 'once', tool: 'get_logs', cluster: 'staging', verb: 'get', resource: 'pods', subresource: 'log', namespace: 'web', name: 'front-1', outcome: undefined }),
  act('m1', { source: 'mcp', act: 'mcp', recorded: 'once', tool: 'list_resources', verb: 'list', name: '', outcome: undefined }),
  act('m0', { source: 'mcp', act: 'mcp', recorded: 'once', tool: 'list_resources', cluster: 'staging', verb: 'list', name: '', decision: 'mcp_off', outcome: 'refused', reason: 'mcp_off' }),
  act('c2', { verb: 'patch', resource: 'deployments', group: 'apps', name: 'api', recorded: 'attempt', outcome: undefined }),
  act('c1', { who: 'alice@example.com', via: 'sso', decision: 'denied', outcome: 'refused' }),
];

/** What a screen reader adds to `drawn` when the keyboard stops on it: the
 *  description of the button it is in, or holds. */
function causeOf(drawn: Element | null | undefined): string {
  const button = drawn?.closest('button') ?? drawn?.querySelector('button');
  if (button === null || button === undefined || button.tabIndex < 0) throw new Error('no stop for the keyboard');
  return document.getElementById(button.getAttribute('aria-describedby') ?? '')?.textContent ?? '';
}

/** Answers the page's reads; `audit` is GET /api/audit. */
function serve(audit: { status: number; body: unknown }): void {
  vi.stubGlobal('fetch', (input: RequestInfo | URL) => {
    const raw = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
    const path = decodeURIComponent(raw.split('?')[0] ?? raw);
    const json = (status: number, body: unknown) =>
      Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' } }));
    if (path === '/api/audit') return json(audit.status, audit.body);
    const reads: Record<string, unknown> = {
      '/api/session': SESSION,
      '/api/settings': SETTINGS,
      '/api/clusters': { state: 'ok', items: [{ name: 'prod', label: 'prod', state: 'ok' }] },
    };
    const read = reads[path];
    return read === undefined ? json(404, { status: 404, title: 'Not Found', detail: `no stub for ${path}` }) : json(200, read);
  });
}

function rows(): string[] {
  return [...document.querySelectorAll<HTMLElement>('[data-audit-act]')].map((row) => row.dataset['auditAct'] ?? '');
}

function sourceCounts(): string[] {
  return [...document.querySelectorAll('[data-audit-source-count]')].map((count) => count.textContent);
}

function pick(name: string, value: string): void {
  const select = document.querySelector<HTMLSelectElement>(`select[name="audit-${name}"]`);
  if (select === null) throw new Error(`no ${name} filter`);
  fireEvent.change(select, { target: { value } });
}

describe('the audit tab', () => {
  it('lists every act newest first, each under its person, tool and cluster', async () => {
    serve({ status: 200, body: { state: 'kept', acts: ACTS, truncated: false } });
    mountApp('/settings/audit');

    await waitFor(() => {
      expect(rows()).toEqual(['m2', 'm1', 'm0', 'c2', 'c1']);
    });
    const call = document.querySelector('[data-audit-act="m2"]');
    expect(call?.getAttribute('data-source')).toBe('mcp');
    expect(call?.textContent).toContain('get_logs');
    expect(call?.textContent).toContain('staging');
    expect(call?.textContent).toContain('operator');
    expect(call?.querySelector('[data-audit-how="mcp"]')).not.toBeNull();
    expect(call?.querySelector('[data-audit-outcome="read"]')).not.toBeNull();
    expect(document.querySelector('[data-audit-act="c2"] [data-audit-outcome="sent"]')).not.toBeNull();
    expect(document.querySelector('[data-audit-act="c1"] [data-audit-decision="denied"]')).not.toBeNull();
    expect(document.querySelector('[data-audit-act="c1"] [data-audit-how="sso"]')).not.toBeNull();
    // No sentence under the title: labels, values and badges only.
    expect(document.querySelector('[data-audit="kept"] > p')).toBeNull();
  });

  it("marks an application's Stop and each write it made with one short id", async () => {
    const id = '0123456789abcdef0123456789abcdef';
    const stop = [
      act('w2', { verb: 'patch', resource: 'deployments', group: 'apps', name: 'web', operation: id }),
      act('w1', { verb: 'patch', resource: 'cronjobs', group: 'batch', name: 'backup', operation: id }),
      act(id, { act: 'app', verb: 'stop', group: 'kubetower.dev', resource: 'applications', name: 'shop' }),
      act('c9', {}),
    ];
    serve({ status: 200, body: { state: 'kept', acts: stop, truncated: false } });
    mountApp('/settings/audit');
    await waitFor(() => {
      expect(rows()).toEqual(['w2', 'w1', id, 'c9']);
    });
    for (const row of ['w2', 'w1', id]) {
      const mark = document.querySelector(`[data-audit-act="${row}"] [data-audit-operation]`);
      expect(mark?.getAttribute('data-audit-operation')).toBe(id);
      expect(mark?.textContent).toBe('01234567');
    }
    expect(document.querySelector('[data-audit-act="c9"] [data-audit-operation]')).toBeNull();
  });

  it("shows a statement's database beside its object, the default's mark as default", async () => {
    const sql = { source: 'mcp', act: 'mcp', recorded: 'once', tool: 'run_sql', verb: 'create', group: 'postgresql.cnpg.io', resource: 'clusters', namespace: 'db', name: 'orders-pg', outcome: undefined } as const;
    serve({
      status: 200,
      body: {
        state: 'kept',
        acts: [act('s1', { ...sql, target: 'orders' }), act('s0', { ...sql, target: DEFAULT_DATABASE }), act('t0', { ...sql, name: '', target: 'orders-pg' })],
        truncated: false,
      },
    });
    mountApp('/settings/audit');
    await waitFor(() => {
      expect(rows()).toEqual(['s1', 's0', 't0']);
    });
    const named = document.querySelector('[data-audit-act="s1"] [data-audit-database]');
    expect(named?.textContent).toBe('→ orders');
    const fallback = document.querySelector('[data-audit-act="s0"] [data-audit-database]');
    expect(fallback?.textContent).toBe('→ default');
    expect(fallback?.getAttribute('title')).toBe(DEFAULT_DATABASE);
    // A target with no name is the object itself, never beside it.
    expect(document.querySelector('[data-audit-act="t0"] [data-audit-database]')).toBeNull();
    expect(document.querySelector('[data-audit-act="t0"]')?.textContent).toContain('db/orders-pg');
  });

  it("writes a debug session's container in brackets, on both of its records, and never as a database", async () => {
    const debug = { group: '', resource: 'pods', namespace: 'payments', name: 'api-0', target: 'app' } as const;
    serve({
      status: 200,
      body: {
        state: 'kept',
        acts: [
          act('d2', { ...debug, act: 'exec', verb: 'create', subresource: 'exec' }),
          act('d1', { ...debug, act: 'write', verb: 'patch', subresource: 'ephemeralcontainers' }),
        ],
        truncated: false,
      },
    });
    mountApp('/settings/audit');
    await waitFor(() => {
      expect(rows()).toEqual(['d2', 'd1']);
    });
    for (const id of ['d2', 'd1']) {
      const row = document.querySelector(`[data-audit-act="${id}"]`);
      const container = row?.querySelector('[data-audit-container]');
      expect(container?.textContent).toBe('[app]');
      expect(container?.getAttribute('title')).toBe('app');
      expect(container?.previousElementSibling?.textContent).toBe('payments/api-0');
      expect(row?.querySelector('[data-audit-database]')).toBeNull();
      expect(row?.textContent).not.toContain('→');
      // The one line a phone draws, and its tooltip.
      const short = row?.querySelector('[data-audit-container-short]');
      expect(short?.textContent).toBe('[app]');
      expect(short?.parentElement?.getAttribute('title')).toMatch(/payments\/api-0 \[app\]$/);
    }
  });

  it('writes no container beside a statement, a plain shell or a target that is no container', async () => {
    const pod = { act: 'exec', verb: 'create', group: '', resource: 'pods', namespace: 'payments', name: 'api-0' } as const;
    serve({
      status: 200,
      body: {
        state: 'kept',
        acts: [
          act('q1', { source: 'mcp', act: 'mcp', tool: 'run_sql', group: 'postgresql.cnpg.io', resource: 'clusters', namespace: 'db', name: 'orders-pg', target: 'orders' }),
          act('x1', { ...pod, subresource: 'exec' }),
          act('w1', { ...pod, act: 'write', verb: 'patch', target: 'elsewhere' }),
          // Refused before a pod was chosen: its Service stands for the name.
          act('p1', { ...pod, act: 'portforward', subresource: 'portforward', name: '', target: 'web' }),
        ],
        truncated: false,
      },
    });
    mountApp('/settings/audit');
    await waitFor(() => {
      expect(rows()).toEqual(['q1', 'x1', 'w1', 'p1']);
    });
    expect(document.querySelectorAll('[data-audit-container], [data-audit-container-short]')).toHaveLength(0);
    expect(document.querySelector('[data-audit-act="q1"] [data-audit-database]')?.textContent).toBe('→ orders');
    expect(document.querySelectorAll('[data-audit-database]')).toHaveLength(1);
    expect(document.querySelector('[data-audit-act="w1"]')?.textContent).not.toContain('elsewhere');
    expect(document.querySelector('[data-audit-act="p1"]')?.textContent).toContain('payments/web');
  });

  it('says why an act was refused by a press as well as a hover, on the badge and on the dot', async () => {
    serve({ status: 200, body: { state: 'kept', acts: ACTS, truncated: false } });
    mountApp('/settings/audit');
    await waitFor(() => {
      expect(rows()).toContain('m0');
    });
    const outcome = document.querySelector('[data-audit-act="m0"] [data-audit-outcome] [data-detail-tip] button');
    expect(outcome?.textContent).toBe('refused');
    expect(outcome?.getAttribute('title')).toContain('mcp');
    const dot = document.querySelector('[data-audit-act="m0"] [data-audit-dot] [data-detail-tip] button');
    expect(dot?.getAttribute('title')).toContain('refused');
    expect(dot?.getAttribute('title')).toContain('mcp');
  });

  it('keeps only the calls of kubetower mcp under the MCP filter, then narrows by tool and cluster', async () => {
    serve({ status: 200, body: { state: 'kept', acts: ACTS, truncated: false } });
    mountApp('/settings/audit');
    await waitFor(() => {
      expect(rows()).toHaveLength(5);
    });

    fireEvent.click(document.querySelector('[data-audit-source="mcp"]') as HTMLElement);
    await waitFor(() => {
      expect(rows()).toEqual(['m2', 'm1', 'm0']);
    });
    expect(document.querySelector('[data-audit-source="mcp"]')?.getAttribute('aria-pressed')).toBe('true');

    pick('tool', 'list_resources');
    await waitFor(() => {
      expect(rows()).toEqual(['m1', 'm0']);
    });
    pick('cluster', 'staging');
    await waitFor(() => {
      expect(rows()).toEqual(['m0']);
    });
    expect(document.querySelector('[data-audit-count]')?.textContent).toBe('1 / 5');

    fireEvent.click(document.querySelector('[data-audit-source="console"]') as HTMLElement);
    await waitFor(() => {
      expect(rows()).toEqual([]);
    });
    expect(document.querySelector('[data-audit-none]')).not.toBeNull();
  });

  it('narrows by person', async () => {
    serve({ status: 200, body: { state: 'kept', acts: ACTS, truncated: false } });
    mountApp('/settings/audit');
    await waitFor(() => {
      expect(rows()).toHaveLength(5);
    });
    expect(sourceCounts()).toEqual(['5', '2', '3']);
    pick('who', 'alice@example.com');
    await waitFor(() => {
      expect(rows()).toEqual(['c1']);
    });
    // Each source counts what it would show with the other filters held.
    expect(sourceCounts()).toEqual(['1', '1', '0']);
  });

  it('draws an empty trail, an unreadable one, a failed read and the server profile four ways', async () => {
    const answers: [unknown, number, string][] = [
      [{ state: 'kept', acts: [], truncated: false }, 200, 'empty'],
      [{ state: 'unreadable', reason: 'audit.log could not be read: input/output error', acts: [], truncated: false }, 200, 'unreadable'],
      [{ status: 500, title: 'Internal Server Error', detail: 'boom' }, 500, 'unreadable'],
      [{ state: 'stdout', acts: [], truncated: false }, 200, 'stdout'],
    ];
    for (const [body, status, want] of answers) {
      serve({ status, body });
      const app = mountApp('/settings/audit');
      await waitFor(() => {
        expect(document.querySelector(`[data-audit="${want}"]`)).not.toBeNull();
      });
      expect(document.querySelectorAll('[data-audit]')).toHaveLength(1);
      expect(rows()).toEqual([]);
      const lines = document.querySelectorAll('[data-audit] p');
      expect(lines).toHaveLength(1);
      if (want === 'unreadable') {
        expect(document.querySelector('[data-audit] [role="alert"], [data-audit][role="alert"]')).not.toBeNull();
        expect(lines[0]?.className).toContain('text-bad');
      } else {
        expect(lines[0]?.className).not.toContain('text-bad');
      }
      if (status === 200 && want === 'unreadable') {
        expect(causeOf(lines[0])).toContain('input/output error');
      }
      app.view.unmount();
      vi.unstubAllGlobals();
    }
  });

  it('marks a trail whose MCP log is broken with a bad badge, the reason in its description, and still lists the acts', async () => {
    const reason = 'audit.log did not take the record: permission denied';
    serve({ status: 200, body: { state: 'kept', mcpBroken: reason, acts: ACTS, truncated: false } });
    mountApp('/settings/audit');

    await waitFor(() => {
      expect(rows()).toEqual(['m2', 'm1', 'm0', 'c2', 'c1']);
    });
    const section = document.querySelector('[data-audit="kept"]');
    expect(section?.className).toContain('border-bad');
    const badge = section?.querySelector('[data-audit-broken] [data-pill]');
    expect(badge?.getAttribute('data-tone')).toBe('bad');
    expect(causeOf(badge)).toContain(reason);
    expect(section?.querySelector('[data-audit-broken]')?.getAttribute('role')).toBe('alert');
    // A badge, not a sentence.
    expect(section?.querySelector(':scope > p')).toBeNull();
  });

  it('marks an empty trail whose MCP log is broken, and still says no act is recorded', async () => {
    serve({ status: 200, body: { state: 'kept', mcpBroken: 'audit.log: the file is closed', acts: [], truncated: false } });
    mountApp('/settings/audit');

    await waitFor(() => {
      expect(document.querySelector('[data-audit="empty"] [data-audit-broken]')).not.toBeNull();
    });
    expect(causeOf(document.querySelector('[data-audit-broken] [data-pill]'))).toContain('the file is closed');
    expect(document.querySelector('[data-audit="empty"] p')?.textContent).toContain('No act recorded');
  });

  it('draws a broken log over a file that could not be read as both, never as no act', async () => {
    serve({
      status: 200,
      body: { state: 'unreadable', reason: 'audit.log could not be read: is a directory', mcpBroken: 'audit.log did not take the record', acts: [], truncated: false },
    });
    mountApp('/settings/audit');

    await waitFor(() => {
      expect(document.querySelector('[data-audit="unreadable"]')).not.toBeNull();
    });
    const section = document.querySelector('[data-audit="unreadable"]');
    expect(causeOf(section?.querySelector('[data-audit-broken] [data-pill]'))).toContain('did not take the record');
    const line = section?.querySelector('p');
    expect(line?.textContent).toContain('could not be read');
    expect(causeOf(line)).toContain('is a directory');
    expect(section?.textContent).not.toContain('No act recorded');
  });

  it('gives the broken badge one line of description when no reason came', async () => {
    serve({ status: 200, body: { state: 'kept', mcpBroken: '', acts: ACTS, truncated: false } });
    mountApp('/settings/audit');

    await waitFor(() => {
      expect(document.querySelector('[data-audit-broken] [data-pill]')).not.toBeNull();
    });
    expect(causeOf(document.querySelector('[data-audit-broken] [data-pill]'))).toBe(
      'Every read of kubetower mcp is refused until KubeTower restarts',
    );
  });

  it('draws no badge while the MCP log writes', async () => {
    serve({ status: 200, body: { state: 'kept', acts: ACTS, truncated: false } });
    mountApp('/settings/audit');

    await waitFor(() => {
      expect(rows()).toHaveLength(5);
    });
    expect(document.querySelector('[data-audit-broken]')).toBeNull();
    expect(document.querySelector('[data-audit="kept"]')?.className).not.toContain('border-bad');
  });
});

describe('the audit filters', () => {
  it('count each source with the person, tool and cluster filters held', () => {
    const filter = { ...ANY, tool: 'list_resources', source: 'console' as const };
    expect(sourceCount(ACTS, filter, '')).toBe(2);
    expect(sourceCount(ACTS, filter, 'mcp')).toBe(2);
    expect(sourceCount(ACTS, filter, 'console')).toBe(0);
    expect(sourceCount(ACTS, { ...ANY, cluster: 'staging' }, 'mcp')).toBe(2);
  });

  it('file a console act made for a person under that person', () => {
    const own = act('x', { who: '', via: 'console', onBehalfOf: 'alice@example.com' });
    expect(person(own)).toBe('alice@example.com');
    expect(filterActs([own], { ...ANY, who: 'alice@example.com' })).toHaveLength(1);
  });

  it('offer each value once, sorted, and none that is empty', () => {
    expect(choices(ACTS, (a) => a.tool)).toEqual(['get_logs', 'list_resources']);
    expect(choices(ACTS, (a) => a.cluster)).toEqual(['prod', 'staging']);
  });

  it('write the time alone today and the date before it otherwise', () => {
    const now = new Date(2026, 11, 9, 18, 0, 0);
    expect(when(new Date(2026, 11, 9, 9, 5, 7).toISOString(), now)).toEqual({ day: '', time: '09:05:07' });
    expect(when(new Date(2026, 11, 8, 23, 59, 1).toISOString(), now)).toEqual({ day: '2026-12-08', time: '23:59:01' });
  });
});
