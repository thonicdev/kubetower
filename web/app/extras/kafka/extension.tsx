import { Pending, type Extension, type ExtensionShortcutTarget, type ExtensionTabProps } from '@kubetower/ui';

import { about } from './about';
import { KEY, PAGE_PATH, clusterHref } from './data';

/** The kind of Strimzi's Kafka, as the console's address spells it. */
export const CLUSTER_KIND = 'kafkas.kafka.strimzi.io';

/** A Kafka resource's tile: where its page is, with nothing read to draw it. */
export function clusterShortcut({ cluster, namespace, name }: ExtensionTabProps): Promise<ExtensionShortcutTarget | null> {
  if (namespace === undefined || namespace === '') return Promise.resolve(null);
  return Promise.resolve({ title: name, badges: ['Kafka'], to: clusterHref(cluster, namespace, name) });
}

/** The TypeScript half of the Kafka Explorer: the clusters, one cluster, one
 *  topic, one consumer group, and a tile on a Kafka resource. */
export const kafka: Extension = {
  key: KEY,
  icon: 'stream',
  emblem: 'messages',
  home: { read: async (cluster) => (await import('./home')).homeFigure(cluster) },
  about,
  nav: { label: 'Kafka Explorer', path: PAGE_PATH },
  routes: [
    {
      path: PAGE_PATH,
      lazy: async () => ({ Component: (await import('./KafkaPage')).KafkaPage }),
      hydrateFallbackElement: <Pending what="this page" />,
    },
    {
      path: `${PAGE_PATH}/clusters/:namespace/:name`,
      lazy: async () => ({ Component: (await import('./ClusterPage')).ClusterPage }),
      hydrateFallbackElement: <Pending what="this Kafka cluster" />,
    },
    {
      path: `${PAGE_PATH}/clusters/:namespace/:name/topics/:topic`,
      lazy: async () => ({ Component: (await import('./TopicPage')).TopicPage }),
      hydrateFallbackElement: <Pending what="this topic" />,
    },
    {
      path: `${PAGE_PATH}/clusters/:namespace/:name/group`,
      lazy: async () => ({ Component: (await import('./GroupPage')).GroupPage }),
      hydrateFallbackElement: <Pending what="this consumer group" />,
    },
  ],
  shortcuts: [{ key: 'cluster', kinds: [CLUSTER_KIND], resolve: clusterShortcut }],
};
