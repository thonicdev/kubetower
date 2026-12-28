import { clusterSegment } from '../ui/src/clusters/clusterPath';
import { OVERVIEW_CLUSTER as CLUSTER } from './overview.fixture';

/* The menu with every heading the server can send, and favorites of both sorts:
   what a heading that opens a page is judged against. */

const kindOf = (cluster: string) => (text: string, slug: string, namespaced = true) => ({ text, href: `/c/${clusterSegment(cluster)}/${slug}`, namespaced });
const kind = kindOf(CLUSTER);
const heading = (label: string, items: readonly unknown[]) => ({
  key: label.toLowerCase().replaceAll(' ', '-'),
  label,
  deferred: false,
  items,
});

export function menuOf(cluster: string) {
  const kind = kindOf(cluster);
  return [
    heading('Cluster', [kind('Nodes', 'nodes', false), kind('Namespaces', 'namespaces', false), kind('Events', 'events')]),
    heading('Workloads', [
      kind('Pods', 'pods'),
      kind('Deployments', 'deployments'),
      kind('StatefulSets', 'statefulsets'),
      kind('DaemonSets', 'daemonsets'),
      kind('ReplicaSets', 'replicasets'),
      kind('Jobs', 'jobs'),
      kind('CronJobs', 'cronjobs'),
    ]),
    heading('Network', [
      kind('Services', 'services'),
      kind('Ingresses', 'ingresses'),
      kind('EndpointSlices', 'endpointslices'),
      kind('IngressClasses', 'ingressclasses', false),
      kind('NetworkPolicies', 'networkpolicies'),
      kind('Gateways', 'gateways.gateway.networking.k8s.io'),
      kind('HTTPRoutes', 'httproutes.gateway.networking.k8s.io'),
    ]),
    heading('Configuration', [
      kind('ConfigMaps', 'configmaps'),
      kind('Secrets', 'secrets'),
      kind('ResourceQuotas', 'resourcequotas'),
      kind('LimitRanges', 'limitranges'),
      kind('HorizontalPodAutoscalers', 'horizontalpodautoscalers'),
      kind('PodDisruptionBudgets', 'poddisruptionbudgets'),
      kind('PriorityClasses', 'priorityclasses', false),
      kind('Leases', 'leases'),
    ]),
    heading('Access Control', [
      kind('ServiceAccounts', 'serviceaccounts'),
      kind('ClusterRoles', 'clusterroles', false),
      kind('ClusterRoleBindings', 'clusterrolebindings', false),
      kind('Roles', 'roles'),
      kind('RoleBindings', 'rolebindings'),
    ]),
    heading('Storage', [
      kind('PersistentVolumeClaims', 'persistentvolumeclaims'),
      kind('PersistentVolumes', 'persistentvolumes', false),
      kind('StorageClasses', 'storageclasses', false),
    ]),
    { ...heading('Custom Resources', []), deferred: true },
    heading('Extra', [
      { text: 'Kafka Explorer', href: `/c/${clusterSegment(cluster)}/x/kafka` },
      { text: 'Delivery Center', href: `/c/${clusterSegment(cluster)}/x/argocd` },
    ]),
  ];
}
/** What the menu fetches apart, when Custom Resources is opened: how many kinds
 *  each API group holds, and the kinds of one written out. */
const api = (group: string, kinds: readonly string[]) => ({
  key: group,
  label: group,
  deferred: false,
  items: kinds.map((one) => kind(one, `${one.toLowerCase()}.${group}`)),
});
const some = (count: number) => Array.from({ length: count }, (_, i) => `Kind${String(i + 1)}s`);
export const API_GROUPS = [
  api('acme.cert-manager.io', ['Challenges', 'Orders']),
  api('aquasecurity.github.io', some(11)),
  api('argoproj.io', ['Applications', 'ApplicationSets', 'AppProjects']),
  api('cert-manager.io', ['Certificates', 'CertificateRequests', 'ClusterIssuers', 'Issuers']),
  api('example.com', some(3)),
  api('kafka.strimzi.io', some(10)),
  api('keda.sh', some(4)),
  api('monitoring.coreos.com', some(10)),
  api('networking.istio.io', some(9)),
  api('notification.toolkit.fluxcd.io', some(3)),
  api('postgresql.cnpg.io', some(8)),
  api('velero.io', some(12)),
];
const FAVOURITES = ['pods', 'deployments', 'ingresses', 'secrets', 'extra:kafka', 'extra:argocd'];

/** A scene's answers, with that menu around it. */
export function underTheWholeMenu(answers: Readonly<Record<string, unknown>>): Readonly<Record<string, unknown>> {
  return {
    ...answers,
    '/api/capabilities': { ...(answers['/api/capabilities'] as object), kindPreferences: true },
    '/api/me/kinds': { showUnused: true, favourites: { [CLUSTER]: FAVOURITES } },
    [`/api/c/${CLUSTER}/nav`]: { state: 'ok', data: { groups: menuOf(CLUSTER) } },
    [`/api/c/${CLUSTER}/nav/custom-resources`]: { state: 'ok', data: { ...heading('Custom Resources', []), groups: API_GROUPS } },
  };
}
