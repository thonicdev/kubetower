import type { ExtensionAbout } from '@kubetower/ui';

import screenshot from './assets/preview.png';
import activity from './assets/activity.png';
import column from './assets/column.png';

/**
 * What Settings → Extra says about Event Intelligence before it is turned on.
 * The permissions follow the Go half's reads (`extras/events`: `read.go`,
 * `changes.go`): keep the two in step when a read is added.
 */
export const about: ExtensionAbout = {
  keywords: ['Timeline', 'Causes', 'Changes'],
  description:
    'Makes Kubernetes Events readable. Repeats are counted once per object ("BackOff × 214"), grouped by cause across objects, and set on a timeline ' +
    'under what changed just before: a rollout of a Deployment, StatefulSet or DaemonSet with its revision, a ConfigMap edit, ' +
    'an edit of an HPA, a PDB, a NetworkPolicy, an Ingress or a Service that concerns the workload, scaling, a new or failing node. Tiles count warnings, ' +
    'crash loops, OOM kills and scheduling failures and filter the list; the window is 15 minutes, 1 hour or 3 hours. ' +
    'On the timeline each workload is a row, darker where its Events are dense, nodes that join together are one marker, ' +
    'the changes Warnings came after lead the page, and Normal Events wait behind a toggle. ' +
    'On a Pod or a workload, its Activity tab draws the same timeline and causes narrowed to it, in place of the plain list of events. ' +
    'The Pods and workload lists can show an Events column: the Warnings of the last hour on each row and what it owns, the latest change on hover. ' +
    'It shows what came after a change, never what it caused. It reads only: nothing is changed in the cluster.',
  reads: [
    'Events, deduplicated per object and grouped per cause',
    'ReplicaSets and their revisions, for rollouts and rollbacks',
    'ControllerRevisions, for the rollouts and rollbacks of StatefulSets and DaemonSets',
    'Pods, for crash loops, OOM kills and which workload and node an Event belongs to',
    'ConfigMaps: only when each was last edited and by whom, never its data',
    'Nodes: when each appeared and when one stopped being ready',
    'HorizontalPodAutoscalers, PodDisruptionBudgets, NetworkPolicies, Ingresses and Services: only when each was last edited, by whom, and the workloads it targets or selects',
  ],
  permissions: [
    'list events',
    'list replicasets (apps)',
    'list controllerrevisions (apps) (without it, no StatefulSet or DaemonSet rollout on the timeline)',
    'list pods',
    'list configmaps (without it, no ConfigMap edit on the timeline)',
    'list nodes (without it, no node on the timeline)',
    'list horizontalpodautoscalers (autoscaling) (without it, no HPA edit on the timeline)',
    'list poddisruptionbudgets (policy) (without it, no PDB edit on the timeline)',
    'list networkpolicies (networking.k8s.io) (without it, no NetworkPolicy edit on the timeline)',
    'list ingresses (networking.k8s.io) (without it, no Ingress edit on the timeline)',
    'list services (without it, no Service edit on the timeline, and an Ingress edit cannot name its workloads)',
  ],
  requires: [],
  // Drawn by `pnpm shots:extras` from the measure harness's fake data.
  screenshot,
  gallery: [
    { src: activity, caption: 'The Activity tab of a Pod, Deployment, StatefulSet, DaemonSet, ReplicaSet or Job: the timeline and the causes, narrowed to the object and its pods' },
    { src: column, caption: 'The Events column on the Pods list: Warnings of the last hour, the latest change on hover' },
  ],
};
