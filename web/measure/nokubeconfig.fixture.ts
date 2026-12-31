import type { Answer } from './answer';
import { DESKTOP_ONE_ANSWERS } from './overview.fixture';
import { monitoringAnswers } from './metricsource.fixture';

/**
 * A desktop console with no cluster to show, one case per reason. The path is
 * made up and long, as a home directory on a company's machine can be.
 */
const FILE = '/Users/alexandra.konstantinopoulos/Library/Kubernetes/configurations/production-and-staging.yaml';

const EMPTY = { state: 'empty', items: [] };

const CASES = {
  none: { state: 'empty', items: [], reason: { code: 'no_kubeconfig', message: 'There is no kubeconfig.', detail: '/home/user/.kube/config' } },
  'none-long': { state: 'empty', items: [], reason: { code: 'no_kubeconfig', message: 'There is no kubeconfig.', detail: `/home/user/.kube/config\n${FILE}` } },
  unreadable: { state: 'unreadable', reason: { code: 'undecodable', message: 'The kubeconfig could not be read.', detail: '/home/user/.kube/config: line 12: did not find expected key' } },
  empty: { state: 'empty', items: [], reason: { code: 'empty_scope', message: 'The kubeconfig has no context.', detail: '/home/user/.kube/config' } },
} satisfies Record<string, Answer<'/api/clusters'>>;

export const NO_KUBECONFIG_SCENES = Object.fromEntries(
  Object.entries(CASES).flatMap(([which, clusters]) => {
    const answers = {
      ...DESKTOP_ONE_ANSWERS,
      '/api/settings': monitoringAnswers('prometheus')['/api/settings'],
      '/api/health': { state: 'ok', data: { checks: [], sso: { measured: true, sessions: [] } } },
      '/api/clusters': clusters,
      '/api/kubeconfig/contexts': which === 'unreadable' ? { state: 'ok', items: [{ name: '', file: '/home/user/.kube/config', unreadable: true }] } : EMPTY,
    };
    return [
      [`no-kubeconfig-${which}`, { at: '/', answers }],
      [`no-kubeconfig-${which}-settings`, { at: '/settings/clusters', answers }],
    ];
  }),
);
