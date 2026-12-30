import type { Answer } from './answer';
import { ExtraProblem } from './extras.fixture';
import { OVERVIEW_ANSWERS, OVERVIEW_CLUSTER as CLUSTER } from './overview.fixture';
import { PODS_PATH, podsAnswers } from './pods.fixture';
import { onTheFirstBar } from './site.fixture';

/**
 * What a page says in a line of its own, outside the two shared error frames:
 * an empty list, the access to ask for, a port, a cluster that is down, a Helm
 * release. `console-said-<where>` says it in ordinary words, and
 * `console-said-<where>-long` with a word of 100 letters. All invented.
 */
export const LONG_WORD = 'averylongwordwithnoplacetobreak'.repeat(4).slice(0, 100);

const PODS = `/api/c/${CLUSTER}/r/pods`;
const POD = 'prometheus-0';
/** A list's answers, the clusters on the rail. */
const LISTS = { ...podsAnswers(false), ...onTheFirstBar(OVERVIEW_ANSWERS) };
const list = LISTS[PODS] as { data: object };
const detail = LISTS[`${PODS}/observability/${POD}`] as { data: object };

/** The console with this cluster in another state. */
function clusterIs(state: 'unreachable', code: string, message: string): Readonly<Record<string, unknown>> {
  const clusters = OVERVIEW_ANSWERS['/api/clusters'] as { items: readonly { name: string }[] };
  return {
    ...OVERVIEW_ANSWERS,
    '/api/clusters': { ...clusters, items: clusters.items.map((one) => (one.name === CLUSTER ? { ...one, state, reason: { code, message } } : one)) },
  };
}

function scenes(word: string, resource: string): Readonly<Record<string, { at: string; answers: Readonly<Record<string, unknown>> }>> {
  const pods = `/c/${CLUSTER}/pods`;
  const down = clusterIs('unreachable', 'cluster_unreachable', 'The cluster did not answer.');
  return {
    empty: {
      at: pods,
      answers: { ...LISTS, [PODS]: { state: 'ok', data: { ...list.data, rows: [] }, reason: { code: 'empty_scope', message: `The namespace ${word} does not exist.` } } },
    },
    filtered: {
      at: `${PODS_PATH}&q=${word}`,
      answers: { ...LISTS, [PODS]: { state: 'ok', data: { ...list.data, rows: [] } } },
    },
    remedy: {
      at: pods,
      answers: {
        ...LISTS,
        [PODS]: { state: 'forbidden', reason: { code: 'read_denied', message: 'This identity may not list them.', scope: { cluster: CLUSTER, resource, verb: 'list' }, retryable: true } },
      },
    },
    ports: {
      at: `${pods}/observability/${POD}`,
      answers: {
        ...LISTS,
        '/api/capabilities': { ...(OVERVIEW_ANSWERS['/api/capabilities'] as object), portForward: true },
        [`${PODS}/observability/${POD}`]: {
          ...detail,
          data: {
            ...detail.data,
            ports: [
              { port: 8080, protocol: 'TCP', name: 'http', forwardable: true },
              { port: 5353, protocol: 'UDP', name: 'dns', forwardable: false, reason: { code: 'not_supported_here', message: `Only TCP is forwarded, not ${word}.` } },
            ],
          },
        },
        '/api/forwards': [],
        'POST /api/forwards': new ExtraProblem(502, { code: 'forward_failed', message: `Nothing listens on ${word}.` }),
      },
    },
    check: {
      at: `/c/${CLUSTER}`,
      answers: { ...down, [`/api/c/${CLUSTER}/probe`]: new ExtraProblem(502, { code: 'unclassified', message: `no answer from ${word}` }) },
    },
    connect: {
      at: `/c/${CLUSTER}`,
      answers: {
        ...clusterIs('unreachable', 'cluster_disconnected', 'disconnected from the rail'),
        [`/api/c/${CLUSTER}/connect`]: new ExtraProblem(502, { code: 'unclassified', message: `no answer from ${word}` }),
      },
    },
    helm: {
      at: `/c/${CLUSTER}/helm`,
      answers: {
        ...LISTS,
        [`/api/c/${CLUSTER}/helm`]: {
          state: 'ok',
          items: [
            { name: 'storefront', namespace: 'shop', revision: 41, deployedRevision: 40, status: 'failed', state: 'ok', chart: 'storefront', chartVersion: '1.4.2', appVersion: '4.2.0', age: '4m', note: `Revision 40 is the deployed one, not ${word}.` },
            { name: 'ledger', namespace: 'payments', state: 'unreadable', reason: { code: 'undecodable', message: `The stored payload of ${word} could not be read.` } },
          ],
        } satisfies Answer<'/api/c/{cluster}/helm'>,
      },
    },
  };
}

export const SAID_SCENES = Object.fromEntries([
  ...Object.entries(scenes('orders', 'pods')).map(([where, scene]) => [`console-said-${where}`, scene] as const),
  ...Object.entries(scenes(LONG_WORD, LONG_WORD)).map(([where, scene]) => [`console-said-${where}-long`, scene] as const),
]);
