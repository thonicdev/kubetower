import { OVERVIEW_CLUSTER } from './overview.fixture';

const found = (kind: string, label: string, namespace: string, name: string) => ({
  kind,
  label,
  namespace,
  ref: { text: name, href: `/c/${OVERVIEW_CLUSTER}/${kind}?namespace=${namespace}&search=${name}&open=${name}` },
});

/** `GET /api/c/{cluster}/find` for a word several kinds answer to. */
export const FIND_ANSWER = {
  state: 'ok',
  data: {
    items: [
      found('deployments', 'Deployments', 'payments', 'ledger-api'),
      found('deployments', 'Deployments', 'payments', 'ledger-reconciler-nightly'),
      found('pods', 'Pods', 'payments', 'ledger-api-7d9f8b6c4-x2k9p'),
      found('pods', 'Pods', 'payments', 'ledger-api-7d9f8b6c4-q7rtz'),
      found('services', 'Services', 'payments', 'ledger-api'),
      found('configmaps', 'Config maps', 'payments', 'ledger-api-config'),
    ],
    more: true,
    notRead: [
      { kind: 'nodes', label: 'Nodes', state: 'forbidden', reason: { code: 'verb_denied', message: 'You may not list nodes.' } },
    ],
  },
};
