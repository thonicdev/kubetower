import type { ExtensionInfo } from '../ui/src/api';

/** The Settings > Extra tab's listing, as the console answers it for one
 *  cluster: every extra the build carries, labels as the Go side spells them. */
const row = (
  key: string,
  label: string,
  summary: string,
  enabled: boolean,
  settings: ExtensionInfo['settings'] = [],
  over: Partial<ExtensionInfo> = {},
): ExtensionInfo => ({
  key,
  label,
  summary,
  enabled,
  pinned: false,
  writable: true,
  settings,
  ...over,
});

/** A line of text, kept on the picked cluster. */
const text = (key: string, label: string, placeholder: string): ExtensionInfo['settings'][number] => ({
  key,
  label,
  value: false,
  default: false,
  kind: 'text',
  perCluster: true,
  placeholder,
});

/** Deliberately out of order: the tab sorts by label itself. */
export const SETTINGS_EXTRA_ITEMS: readonly ExtensionInfo[] = [
  row('argocd', 'Delivery Center', 'Argo CD applications and their drift', true, [
    { key: 'list-column', label: 'Show the Argo CD column in the lists', value: false, default: false, kind: 'bool', perCluster: false },
    {
      key: 'tool', label: 'Tool', kind: 'choice', perCluster: true, value: false, default: false, placeholder: 'Auto-detect', text: 'auto',
      options: [
        { value: 'auto', label: 'Auto-detect' },
        { value: 'argocd', label: 'Argo CD' },
        { value: 'flux', label: 'Flux' },
        { value: 'both', label: 'Both' },
      ],
    },
    { ...text('argocd-url', 'Argo CD URL', 'https://argocd.example.com'), text: 'https://argocd.example.com' },
    text('flux-url', 'Flux (Weave GitOps) URL', 'https://gitops.example.com'),
  ]),
  row('kubecron', 'KubeCron', 'Whether each CronJob runs when it should', true, [
    text('collector', 'Collector', 'found by itself'),
    text('token-secret', 'Token Secret', 'kubecron-api'),
  ]),
  row('kubeadjust', 'KubeAdjust', 'Whether requests and limits fit what pods use', false),
  row('redis', 'Redis viewer', 'Redis and Valkey Services, read only', false),
  row('runtime', 'Runtime Inspector', 'Heap, threads and GC of Java pods', false),
  row('netinspect', 'Network Inspector', 'What NetworkPolicies allow', false),
  row('pending', 'Pod Debugging', 'Why a pod waits', true),
  row('cnpg', 'Postgres (CNPG)', 'CloudNativePG clusters', false),
  row('certmanager', 'Cert Manager', 'Certificates and their expiry', true, [], {
    unavailable: { code: 'not_served', reason: 'certificates.cert-manager.io is not served on this cluster.' },
  }),
  row('security', 'Security Center', 'Vulnerabilities from trivy-operator', false),
  row('events', 'Event Intelligence', 'What changed before it broke', true, [], {
    pinned: true, writable: false, locked: 'pinned', reason: 'Set by the deployment (KT_EXTRAS).',
  }),
  row('kafka', 'Kafka Explorer', 'Topics, groups and their lag', true),
  row('dns', 'DNS', 'What CoreDNS answers', true),
  row('storage', 'Storage Inspector', 'Volumes and what they hold', true),
];

/** Delivery Center's column for the Pods list of `pods.fixture.ts`: each pod
 *  answered by the object at the top of its chain that an Application lists. */
export const ARGOCD_POD_CELLS = {
  'payments/ledger-api-7d9f8b6c4-x2k9p': {
    text: '↑ Deployment · Synced', tone: 'ok', hint: 'Deployment payments/ledger-api · Application argocd/payments',
    href: '/c/prod-eu-west/deployments/payments/ledger-api?tab=x.argocd.sync',
  },
  'payments/ledger-api-7d9f8b6c4-qw4tz': {
    text: '↑ Deployment · Synced', tone: 'ok', hint: 'Deployment payments/ledger-api · Application argocd/payments',
    href: '/c/prod-eu-west/deployments/payments/ledger-api?tab=x.argocd.sync',
  },
  'argocd/argocd-application-controller-0': {
    text: '↑ StatefulSet · Synced', tone: 'ok', hint: 'StatefulSet argocd/argocd-application-controller · Application argocd/argocd',
    href: '/c/prod-eu-west/statefulsets/argocd/argocd-application-controller?tab=x.argocd.sync',
  },
  'shop-prod/storefront-web-6f8d7c9b5-lm2xr': {
    text: '↑ Deployment · OutOfSync', tone: 'warn', hint: 'Deployment shop-prod/storefront-web · Application argocd/shop',
    href: '/c/prod-eu-west/deployments/shop-prod/storefront-web?tab=x.argocd.sync',
  },
};
