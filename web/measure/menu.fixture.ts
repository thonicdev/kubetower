import { OVERVIEW_CLUSTER as CLUSTER } from './overview.fixture';

/* The menu with every heading the server can send, and favorites of both sorts:
   what a heading that opens a page is judged against. */

const kind = (text: string, slug: string, namespaced = true) => ({ text, href: `/c/${CLUSTER}/${slug}`, namespaced });
const heading = (label: string, items: readonly unknown[]) => ({
  key: label.toLowerCase().replaceAll(' ', '-'),
  label,
  deferred: false,
  items,
});

const HEADINGS = [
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
  heading('Custom Resources', [kind('Certificates', 'certificates.cert-manager.io')]),
  heading('Extra', [
    { text: 'Kafka Explorer', href: `/c/${CLUSTER}/x/kafka` },
    { text: 'Delivery Center', href: `/c/${CLUSTER}/x/delivery` },
  ]),
];
const FAVOURITES = ['pods', 'deployments', 'ingresses', 'secrets', 'extra:kafka', 'extra:delivery'];

/** A scene's answers, with that menu around it. */
export function underTheWholeMenu(answers: Readonly<Record<string, unknown>>): Readonly<Record<string, unknown>> {
  return {
    ...answers,
    '/api/capabilities': { ...(answers['/api/capabilities'] as object), kindPreferences: true },
    '/api/me/kinds': { showUnused: true, favourites: { [CLUSTER]: FAVOURITES } },
    [`/api/c/${CLUSTER}/nav`]: { state: 'ok', data: { groups: HEADINGS } },
  };
}
