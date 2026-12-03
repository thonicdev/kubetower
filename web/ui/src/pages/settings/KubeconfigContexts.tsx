import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useState, type ReactNode } from 'react';

import {
  queryKeys,
  setClusterConnection,
  setRailHide,
  setRailReveal,
  useClusters,
  useKubeconfigContexts,
  type Cluster,
  type KubeconfigContext,
} from '../../api';
import { Pill } from '../../components/Pill';
import { btnSecondary } from '../../components/buttons';
import { announce } from '../../shell/announce';
import { clusterBadgeClass, isDisconnected, stateSentence, stateWord } from '../../shell/clusterState';

/**
 * Settings › General's list of the kubeconfig's contexts: every context of
 * every file, the entry in force first, each joined on its name to the
 * cluster the console built from it (its state, and whether the rail shows
 * it).
 *
 * **Add and Remove are the console's, never the file's.** Remove takes the
 * cluster off the rail and disconnects it, so it is no longer asked; Add
 * puts it back and connects it. Nothing here writes a kubeconfig.
 */
export function KubeconfigContexts(): ReactNode {
  const contexts = useKubeconfigContexts(true);
  const clusters = useClusters();

  if (contexts.isPending) return null;
  const result = contexts.data;
  if (result === undefined || result.state !== 'ok' || contexts.isError) {
    if (result?.state === 'empty') return null;
    return (
      <section data-kubeconfig="failed" className="rounded-lg border border-line bg-panel p-3 text-sm xl:col-span-2">
        <h2 className="text-base font-medium">Kubeconfig</h2>
        <p className="mt-1 text-bad">The contexts could not be read.</p>
      </section>
    );
  }
  const byName = new Map<string, Cluster>();
  if (clusters.data?.state === 'ok') for (const c of clusters.data.items) byName.set(c.name, c);

  return (
    <section data-kubeconfig="ok" className="rounded-lg border border-line bg-panel p-3 text-sm xl:col-span-2">
      <h2 className="text-base font-medium">Kubeconfig</h2>
      <div className="mt-2 overflow-x-auto">
        <table className="w-full text-left">
          <thead className="text-xs uppercase text-muted">
            <tr>
              <th className="py-1 pr-3 font-normal">Context</th>
              <th className="hidden py-1 pr-3 font-normal sm:table-cell">File</th>
              <th className="hidden py-1 pr-3 font-normal sm:table-cell">Cluster</th>
              <th className="hidden py-1 pr-3 font-normal sm:table-cell">Server</th>
              <th className="py-1 pr-3 font-normal">State</th>
              <th className="py-1 font-normal">
                <span className="sr-only">Rail</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {result.items.map((context) => (
              <Row
                key={`${context.file}\u0000${context.name}`}
                context={context}
                cluster={context.shadowed === true ? undefined : byName.get(context.name)}
              />
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}

function fileName(path: string): string {
  const at = Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\'));
  return at < 0 ? path : path.slice(at + 1);
}

function Row({ context, cluster }: { context: KubeconfigContext; cluster: Cluster | undefined }): ReactNode {
  const shadowed = context.shadowed === true;
  return (
    <tr
      data-context={context.name}
      {...(shadowed ? { 'data-shadowed': '' } : {})}
      className={`border-t border-line ${shadowed ? 'text-muted' : ''}`}
    >
      <td className="py-1.5 pr-3">
        <span className="inline-flex items-center gap-1.5">
          <span
            aria-hidden="true"
            className={`size-1.5 rounded-full ${context.current === true ? 'bg-accent' : 'bg-transparent'}`}
          />
          <span className="break-all font-mono">{context.name}</span>
          {context.current === true ? <span className="sr-only">(current)</span> : null}
        </span>
      </td>
      <td className="hidden py-1.5 pr-3 sm:table-cell" title={context.file}>
        {fileName(context.file)}
      </td>
      <td className="hidden py-1.5 pr-3 font-mono sm:table-cell">{context.cluster ?? '—'}</td>
      <td className="hidden py-1.5 pr-3 font-mono sm:table-cell">{context.server ?? '—'}</td>
      <td className="py-1.5 pr-3">
        {shadowed ? (
          <Pill neutral="muted" title={`${context.name} is taken from an earlier file`}>
            shadowed
          </Pill>
        ) : cluster === undefined ? (
          '—'
        ) : (
          <State cluster={cluster} />
        )}
      </td>
      <td className="py-1.5 text-right">{cluster === undefined ? null : <Act cluster={cluster} />}</td>
    </tr>
  );
}

function State({ cluster }: { cluster: Cluster }): ReactNode {
  const word = isDisconnected(cluster) ? 'disconnected' : stateWord(cluster.state);
  return (
    <span className="inline-flex items-center gap-1.5" title={stateSentence(cluster)}>
      <span aria-hidden="true" className={`shrink-0 ${clusterBadgeClass(cluster)}`} />
      <span>{cluster.hidden === true ? `${word} · hidden` : word}</span>
    </span>
  );
}

/** Remove: off the rail, then disconnected. Add: back on the rail, then
 *  connected where it was disconnected. */
function Act({ cluster }: { cluster: Cluster }): ReactNode {
  const queryClient = useQueryClient();
  const [failed, setFailed] = useState(false);
  const hidden = cluster.hidden === true;
  const label = cluster.label ?? cluster.name;
  const act = useMutation({
    mutationFn: async () => {
      if (hidden) {
        await setRailReveal(cluster.name);
        if (isDisconnected(cluster)) await setClusterConnection(cluster.name, 'connect');
      } else {
        await setRailHide(cluster.name);
        if (!isDisconnected(cluster)) await setClusterConnection(cluster.name, 'disconnect');
      }
    },
    onMutate: () => setFailed(false),
    onSuccess: () => announce(hidden ? `${label} added to the rail.` : `${label} removed from the rail.`),
    onError: () => setFailed(true),
    onSettled: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: queryKeys.clusters }),
        queryClient.invalidateQueries({ queryKey: queryKeys.preferences }),
      ]);
    },
  });
  return (
    <span className="inline-flex items-center gap-2">
      {failed ? (
        <span role="alert" className="text-bad">
          Failed
        </span>
      ) : null}
      <button
        type="button"
        disabled={act.isPending}
        aria-label={`${hidden ? 'Add' : 'Remove'} ${cluster.name}`}
        onClick={() => act.mutate()}
        className={btnSecondary}
      >
        {hidden ? 'Add' : 'Remove'}
      </button>
    </span>
  );
}
