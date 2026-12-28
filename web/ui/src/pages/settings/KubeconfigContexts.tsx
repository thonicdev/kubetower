import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Fragment, useRef, useState, type ReactNode } from 'react';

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
import { DetailTip } from '../../components/DetailTip';
import { Pill } from '../../components/Pill';
import { btnSecondary } from '../../components/buttons';
import { FilterBox } from '../../components/FilterBox';
import { useMoreBelow } from '../../components/useMoreBelow';
import { bodyCell, headCell, HEAD_ROW, ROW, TABLE } from '../../components/tableLook';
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
      <ContextList items={result.items} byName={byName} />
    </section>
  );
}

/** Past this many entries the list has a search field above it. */
export const SEARCH_FROM = 6;

/** Whether `context` matches `needle`: its name, its cluster or its file, case ignored. */
export function matches(context: KubeconfigContext, needle: string): boolean {
  const n = needle.trim().toLowerCase();
  if (n === '') return true;
  return [context.name, context.cluster, context.file].some((v) => v !== undefined && v.toLowerCase().includes(n));
}

/**
 * The table, about five rows tall: it scrolls inside its frame under a header
 * that stays, with a fade at the foot while rows remain below.
 */
function ContextList({ items, byName }: { items: readonly KubeconfigContext[]; byName: Map<string, Cluster> }): ReactNode {
  const [needle, setNeedle] = useState('');
  const box = useRef<HTMLDivElement>(null);
  const more = useMoreBelow(() => box.current);
  const searchable = items.length >= SEARCH_FROM;
  const shown = searchable ? items.filter((c) => matches(c, needle)) : items;
  return (
    <>
      <div className="flex min-w-0 items-center justify-between gap-2">
        <h2 className="text-base font-medium">Kubeconfig</h2>
        {searchable ? (
          <FilterBox name="kubeconfig" value={needle} onChange={setNeedle} label="Filter contexts" placeholder="Filter" title="Context, cluster or file" />
        ) : null}
      </div>
      <div className="relative mt-2 min-w-0">
        <div ref={box} data-kubeconfig-list="" className="table-scroll max-h-60 min-w-0 overflow-auto">
          <table className={`${TABLE} w-full`} aria-label="Kubeconfig contexts">
            <thead className="sticky top-0 z-10 bg-panel">
              <tr className={HEAD_ROW}>
                <th scope="col" className={headCell()}>Context</th>
                <th scope="col" className={`${headCell()} hidden sm:table-cell`}>File</th>
                <th scope="col" className={`${headCell()} hidden sm:table-cell`}>Cluster</th>
                <th scope="col" className={`${headCell()} hidden sm:table-cell`}>Server</th>
                <th scope="col" className={headCell()}>State</th>
                <th scope="col" className={headCell()}>
                  <span className="sr-only">Rail</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {shown.map((context) => (
                <Row
                  key={`${context.file}\u0000${context.name}\u0000${context.unreadable === true ? 'x' : ''}`}
                  context={context}
                  cluster={context.shadowed === true ? undefined : byName.get(context.name)}
                />
              ))}
            </tbody>
          </table>
          {shown.length === 0 ? (
            <p data-kubeconfig-none="" className="px-3 py-2 text-muted">
              No context matches.
            </p>
          ) : null}
        </div>
        <span
          aria-hidden="true"
          data-kubeconfig-more={more ? '' : undefined}
          className={`pointer-events-none absolute inset-x-0 bottom-0 h-10 bg-linear-to-t from-panel to-transparent transition-opacity ${more ? 'opacity-100' : 'opacity-0'}`}
        />
      </div>
    </>
  );
}

/** A context name that may wrap after its hyphens, never inside a word. */
function breakable(name: string): ReactNode {
  return name.split(/(?<=-)/).map((part, i) => (
    <Fragment key={i}>
      {i > 0 ? <wbr /> : null}
      {part}
    </Fragment>
  ));
}

function fileName(path: string): string {
  const at = Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\'));
  return at < 0 ? path : path.slice(at + 1);
}

function Row({ context, cluster }: { context: KubeconfigContext; cluster: Cluster | undefined }): ReactNode {
  if (context.unreadable === true) {
    return (
      <tr data-unreadable={context.file} className={ROW}>
        <td className={bodyCell()} title={context.file}>
          <span className="pl-3 text-muted sm:hidden">{fileName(context.file)}</span>
          <span className="hidden pl-3 text-muted sm:inline">—</span>
        </td>
        <td className={`${bodyCell()} hidden sm:table-cell`} title={context.file}>
          {fileName(context.file)}
        </td>
        <td className={`${bodyCell()} hidden sm:table-cell`}>—</td>
        <td className={`${bodyCell()} hidden sm:table-cell`}>—</td>
        <td className={bodyCell()}>
          <DetailTip text={`${context.file} could not be read`}>
            <span className="hidden sm:inline">
              <Pill tone="bad">unreadable</Pill>
            </span>
            <span className="inline-flex items-center sm:hidden">
              <span aria-hidden="true" className="size-2 rounded-full bg-bad" />
              <span className="sr-only">unreadable</span>
            </span>
          </DetailTip>
        </td>
        <td className={bodyCell()} />
      </tr>
    );
  }
  const shadowed = context.shadowed === true;
  return (
    <tr
      data-context={context.name}
      {...(shadowed ? { 'data-shadowed': '' } : {})}
      className={`${ROW} ${shadowed ? 'text-muted' : ''}`}
    >
      <td className={bodyCell()}>
        <span className="inline-flex items-center gap-1.5">
          <span
            aria-hidden="true"
            className={`size-1.5 rounded-full ${context.current === true ? 'bg-accent' : 'bg-transparent'}`}
          />
          <span className="whitespace-normal font-mono">{breakable(context.name)}</span>
          {context.current === true ? <span className="sr-only">(current)</span> : null}
        </span>
      </td>
      <td className={`${bodyCell()} hidden sm:table-cell`} title={context.file}>
        {fileName(context.file)}
      </td>
      <td className={`${bodyCell()} hidden truncate font-mono sm:table-cell md:max-w-[min(--spacing(72),calc(18vw_-_--spacing(8.9)))]`} title={context.cluster}>
        {context.cluster ?? '—'}
      </td>
      <td className={`${bodyCell()} hidden truncate font-mono sm:table-cell md:max-w-[min(--spacing(72),calc(82vw_-_--spacing(140.1)))]`} title={context.server}>
        {context.server ?? '—'}
      </td>
      <td className={bodyCell()}>
        {shadowed ? (
          <DetailTip text={`${context.name} is taken from an earlier file`}>
            <Pill neutral="muted">shadowed</Pill>
          </DetailTip>
        ) : cluster === undefined ? (
          '—'
        ) : (
          <State cluster={cluster} />
        )}
      </td>
      <td className={`${bodyCell()} text-right`}>{cluster === undefined ? null : <Act cluster={cluster} />}</td>
    </tr>
  );
}

function State({ cluster }: { cluster: Cluster }): ReactNode {
  const word = isDisconnected(cluster) ? 'disconnected' : stateWord(cluster.state);
  return (
    <span className="inline-flex items-center gap-1.5" title={stateSentence(cluster)}>
      <span aria-hidden="true" className={`shrink-0 ${clusterBadgeClass(cluster)}`} />
      <span className="sr-only sm:not-sr-only">{cluster.hidden === true ? `${word} · hidden` : word}</span>
    </span>
  );
}

/** Remove: off the rail, then disconnected. Add: back on the rail, then
 *  connected where it was disconnected. */
function Act({ cluster }: { cluster: Cluster }): ReactNode {
  const queryClient = useQueryClient();
  const [failed, setFailed] = useState<string | undefined>(undefined);
  const hidden = cluster.hidden === true;
  const label = cluster.label ?? cluster.name;
  const act = useMutation({
    mutationFn: async () => {
      // The rail half first: a refused hide or reveal stops here, before the
      // connection is touched. A connection answer that is not ok is a half
      // done, said as the rail says it.
      if (hidden) {
        await setRailReveal(cluster.name);
        if (isDisconnected(cluster)) {
          const answer = await setClusterConnection(cluster.name, 'connect');
          if (answer.state !== 'ok') throw new Error(`Added, not connected: ${answer.reason.message}`);
        }
      } else {
        await setRailHide(cluster.name, true);
        if (!isDisconnected(cluster)) {
          const answer = await setClusterConnection(cluster.name, 'disconnect');
          if (answer.state !== 'ok') throw new Error(`Hidden, not disconnected: ${answer.reason.message}`);
        }
      }
    },
    onMutate: () => setFailed(undefined),
    onSuccess: () => announce(hidden ? `${label} added to the rail.` : `${label} removed from the rail.`),
    onError: (error) => setFailed(error instanceof Error && error.message !== '' ? error.message : 'Failed'),
    onSettled: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: queryKeys.clusters }),
        queryClient.invalidateQueries({ queryKey: queryKeys.preferences }),
      ]);
    },
  });
  return (
    <span className="inline-flex items-center gap-2">
      {failed === undefined ? null : (
        <span role="alert" title={failed} className="max-w-48 truncate text-bad">
          {failed}
        </span>
      )}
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
