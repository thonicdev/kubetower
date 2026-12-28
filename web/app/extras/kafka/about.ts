import type { ExtensionAbout } from '@kubetower/ui';

import screenshot from './assets/preview.png';

/**
 * What Settings → Extra says about the Kafka Explorer before it is turned on.
 * The permissions follow the Go half's reads (`extras/kafka`): keep the two in
 * step when a read is added.
 */
export const about: ExtensionAbout = {
  keywords: ['Topics', 'Lag', 'Messages'],
  description:
    'Shows the Kafka clusters the Strimzi operator runs: their brokers, topics, partitions, replicas in sync, sizes and settings, their consumer groups and how far behind they are, their ACLs, and the messages of a topic where the Messages setting is on. ' +
    'The brokers are asked through a tunnel to each of their pods, as a KafkaUser where a listener asks for credentials. It changes nothing.',
  reads: [
    "Strimzi's Kafkas, KafkaNodePools, KafkaTopics and KafkaUsers, and the pods of each Kafka cluster",
    'From the brokers: their metadata, disk use, the offsets and the settings of a topic',
    'The consumer groups: their members and the offsets they committed. None is changed',
    'The ACLs, by principal',
    'The Secret of the KafkaUser a listener with authentication is read as. Its password and its private key are sent nowhere, the brokers included',
    'The messages of a topic, on a cluster whose Messages setting is on. None is kept, and no consumer group is used',
  ],
  permissions: [
    'list kafkas, kafkanodepools, kafkatopics, kafkausers (kafka.strimzi.io)',
    'list pods',
    'list customresourcedefinitions (apiextensions.k8s.io)',
    'create pods/portforward, on the broker pods',
    'get secrets, on the Secret of that KafkaUser',
  ],
  requires: ["The Strimzi operator. Kubernetes' view role does not grant its resources: a ClusterRole must."],
  // Drawn by `pnpm shots:extras` from the measure harness's fake data.
  screenshot,
};
