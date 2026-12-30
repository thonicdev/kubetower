import type { Answer } from './answer';
import { OVERVIEW_ANSWERS, OVERVIEW_CLUSTER as CLUSTER } from './overview.fixture';
import { podsAnswers } from './pods.fixture';
import { onTheFirstBar } from './site.fixture';

/** The Helm releases with one whose last upgrade failed, one that could not be read, and two that are well. All invented. */
export const HELM_LIST_SCENES = {
  'console-helm-list': {
    at: `/c/${CLUSTER}/helm`,
    answers: {
      ...podsAnswers(false),
      ...onTheFirstBar(OVERVIEW_ANSWERS),
      [`/api/c/${CLUSTER}/helm`]: {
        state: 'ok',
        items: [
          { name: 'catalog', namespace: 'shop', revision: 12, deployedRevision: 12, status: 'deployed', state: 'ok', chart: 'catalog', chartVersion: '2.0.1', appVersion: '7.1.0', age: '3d' },
          { name: 'ledger', namespace: 'payments', state: 'unreadable', reason: { code: 'undecodable', message: 'The stored payload of revision 7 could not be read.' } },
          { name: 'search', namespace: 'shop', revision: 3, deployedRevision: 3, status: 'deployed', state: 'ok', chart: 'search', chartVersion: '0.9.4', appVersion: '1.12.0', age: '21d' },
          { name: 'storefront', namespace: 'shop', revision: 41, deployedRevision: 40, status: 'failed', state: 'ok', chart: 'storefront', chartVersion: '1.4.2', appVersion: '4.2.0', age: '4m', note: 'Revision 40 is the deployed one' },
        ],
      } satisfies Answer<'/api/c/{cluster}/helm'>,
    },
  },
};
