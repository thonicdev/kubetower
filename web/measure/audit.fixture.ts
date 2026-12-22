/**
 * Settings › Audit's answers (#448): a desktop's trail, the console's own acts
 * and the calls of `kubetower mcp` mixed, newest first; then an empty trail,
 * an unreadable log and the server profile's records on standard output.
 */

import type { components } from '../ui/src/api/schema';

/** One act as the contract answers it, so a fixture cannot drift from it. */
type Act = components['schemas']['AuditAct'];

let n = 0;
function id(): string {
  n += 1;
  return n.toString(16).padStart(32, '0');
}

const ME = 'thomas';
const DAY = '2026-12-09';

function mcp(at: string, tool: string, cluster: string, verb: string, resource: string, namespace: string, name: string, extra: Partial<Act> = {}): Act {
  return { id: id(), time: `${DAY}T${at}Z`, recorded: 'once', source: 'mcp', act: 'mcp', who: ME, via: 'launch', tool, cluster, verb, resource, namespace, name, decision: 'allowed', ...extra };
}

function console_(at: string, act: string, cluster: string, verb: string, resource: string, namespace: string, name: string, extra: Partial<Act> = {}): Act {
  return {
    id: id(),
    time: `${DAY}T${at}Z`,
    ended: `${DAY}T${at.replace(/\.\d+$/, '')}.4Z`,
    recorded: 'both',
    source: 'console',
    act,
    who: ME,
    via: 'launch',
    cluster,
    verb,
    resource,
    namespace,
    name,
    decision: 'allowed',
    outcome: 'applied',
    ...extra,
  };
}

/** An act whose attempt is recorded and whose outcome never was: no end, no
 *  outcome. */
function attempt(act: Act): Act {
  const out: Act = { ...act, recorded: 'attempt' };
  delete out.ended;
  delete out.outcome;
  return out;
}

const ACTS: Act[] = [
  mcp('16:42:18.2', 'get_logs', 'prod-eu-west', 'get', 'pods', 'payments', 'api-7c9f6b-x2kqp', { subresource: 'log' }),
  mcp('16:42:11.9', 'get_resource', 'prod-eu-west', 'get', 'pods', 'payments', 'api-7c9f6b-x2kqp'),
  mcp('16:41:57.0', 'list_resources', 'prod-eu-west', 'list', 'pods', 'payments', ''),
  mcp('16:41:40.3', 'list_events', 'staging', 'list', 'events', 'web', ''),
  mcp('16:41:31.5', 'run_sql', 'prod-eu-west', 'create', 'clusters', 'db', 'orders-pg', { group: 'postgresql.cnpg.io', target: 'orders' }),
  mcp('16:41:29.0', 'run_sql', 'prod-eu-west', 'create', 'clusters', 'db', 'orders-pg', {
    group: 'postgresql.cnpg.io',
    target: "none named: the cluster's own, its bootstrap database, else its Secret's dbname, else app",
  }),
  mcp('16:41:22.8', 'cnpg_tables', 'prod-eu-west', 'get', 'clusters', 'db', 'orders-pg', { group: 'postgresql.cnpg.io' }),
  {
    ...console_('16:41:22.9', 'reveal', 'prod-eu-west', 'get', 'secrets', 'db', 'orders-pg-app', { key: 'password', extension: 'cnpg' }),
    source: 'mcp',
  },
  console_('16:38:05.1', 'write', 'prod-eu-west', 'patch', 'deployments', 'payments', 'api', { group: 'apps' }),
  console_('16:37:49.6', 'write', 'prod-eu-west', 'delete', 'pods', 'payments', 'api-7c9f6b-8mfzt'),
  console_('16:36:21.8', 'exec', 'prod-eu-west', 'create', 'pods', 'payments', 'api-7c9f6b-x2kqp', { subresource: 'exec', target: 'app' }),
  // Short enough for a phone's line to hold its cluster and its pod whole.
  console_('16:36:02.6', 'exec', 'kind', 'create', 'pods', 'p', 'a', { subresource: 'exec', target: 'istio-proxy' }),
  attempt(console_('16:35:12.0', 'exec', 'staging', 'create', 'pods', 'web', 'front-5d8b9-qq2lt', { subresource: 'exec' })),
  console_('16:30:44.7', 'write', 'staging', 'delete', 'pods', 'web', 'front-5d8b9-abc12', { force: true }),
  console_('16:28:02.3', 'reveal', 'staging', 'get', 'configmaps', 'web', 'front-env', { key: 'API_URL' }),
  console_('16:20:31.5', 'write', 'prod-eu-west', 'patch', 'deployments', 'payments', 'worker', { group: 'apps', dryRun: true }),
  console_('16:18:10.0', 'write', 'kind-dev', 'apply', 'configmaps', 'default', 'settings', { outcome: 'failed', reason: 'Conflict' }),
  mcp('16:15:03.4', 'list_resources', 'kind-dev', 'list', 'deployments', 'default', '', { group: 'apps', decision: 'mcp_off', outcome: 'refused', reason: 'mcp_off' }),
  console_('16:10:59.2', 'portforward', 'prod-eu-west', 'create', 'pods', 'payments', 'api-7c9f6b-x2kqp', { subresource: 'portforward' }),
  console_('16:02:16.8', 'write', 'prod-eu-west', 'delete', 'namespaces', '', 'sandbox-old', { decision: 'read_only', outcome: 'refused' }),
].map((act) => Object.fromEntries(Object.entries(act).filter(([, v]) => v !== undefined)) as unknown as Act);

export const AUDIT_KEPT = { state: 'kept', acts: ACTS, truncated: false };
export const AUDIT_EMPTY = { state: 'kept', acts: [], truncated: false };
export const AUDIT_UNREADABLE = { state: 'unreadable', reason: 'audit.log could not be read: input/output error', acts: [], truncated: false };
export const AUDIT_STDOUT = { state: 'stdout', acts: [], truncated: false };
/** The acts the file holds, with the log of `kubetower mcp` broken by a record it could not write. */
export const AUDIT_BROKEN = {
  state: 'kept',
  mcpBroken: 'audit.log did not take the record: it could not be set aside at its cap: rename audit.log audit.log.1: permission denied',
  acts: ACTS,
  truncated: false,
};
/** The log of `kubetower mcp` broken, and the file it wrote to unreadable now. */
export const AUDIT_BROKEN_UNREADABLE = {
  state: 'unreadable',
  reason: 'audit.log could not be read: is a directory',
  mcpBroken: 'audit.log did not take the record: open audit.log: is a directory',
  acts: [],
  truncated: false,
};
