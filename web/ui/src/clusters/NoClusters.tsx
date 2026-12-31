import type { ReactNode } from 'react';

import type { Capabilities, Cluster, ListResult } from '../api';
import { Icon } from '../components/Icon';

/** Why the list has no cluster: its title, its tone and the files it is about. */
export interface WhyNone {
  readonly title: string;
  readonly state: 'empty' | 'unreadable';
  readonly files: readonly string[];
}

/**
 * What a list with no cluster says, or `undefined` where the list has one or
 * says something else: no kubeconfig file, a file that does not read, and a
 * file with no context are three facts, told apart by the server's code.
 * A console in the cluster reads no kubeconfig, and one whose profile is not
 * known yet is not told that it does.
 */
export function whyNone(data: ListResult<Cluster> | undefined, mode: Capabilities['mode'] | undefined): WhyNone | undefined {
  if (mode === undefined || mode === 'shared') return undefined;
  if (data === undefined || (data.state !== 'empty' && data.state !== 'unreadable')) return undefined;
  const files = (data.reason?.detail ?? '').split('\n').filter((file) => file !== '');
  if (data.state === 'unreadable') {
    return data.reason?.code === 'undecodable' ? { title: 'Kubeconfig not readable', state: 'unreadable', files } : undefined;
  }
  return { title: data.reason?.code === 'no_kubeconfig' ? 'No kubeconfig' : 'No context', state: 'empty', files };
}

/** The line and its files, in the clusters' place. */
export function NoClusters({ why }: { why: WhyNone }): ReactNode {
  return (
    <div role="status" data-state={why.state} data-no-clusters="" data-box className="rounded-lg border border-line bg-panel-2 p-3 text-sm">
      <WhyLines why={why} />
    </div>
  );
}

export function WhyLines({ why }: { why: WhyNone }): ReactNode {
  return (
    <>
      <p className={`font-medium ${why.state === 'unreadable' ? 'text-warn' : 'text-muted'}`}>{why.title}</p>
      {why.files.map((file) => (
        <p key={file} className="mt-1 font-mono text-xs wrap-anywhere text-muted">
          {file}
        </p>
      ))}
    </>
  );
}

/** The same on the rail, 56 pixels wide: a mark, its words in the tooltip. */
export function NoClustersMark({ why }: { why: WhyNone }): ReactNode {
  return (
    <span
      role="status"
      aria-label={why.title}
      data-state={why.state}
      title={[why.title, ...why.files].join('\n')}
      className={`flex h-10 w-full items-center justify-center ${why.state === 'unreadable' ? 'text-warn' : 'text-muted'}`}
    >
      <Icon name={why.state === 'unreadable' ? 'warning' : 'cluster'} />
    </span>
  );
}
