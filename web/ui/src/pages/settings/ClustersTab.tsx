import { useMutation, useQueryClient, type UseQueryResult } from '@tanstack/react-query';
import { Fragment, useState, type ReactNode } from 'react';

import {
  queryKeys,
  setClusterConnection,
  setRailHide,
  setRailReveal,
  useCapabilities,
  useClusters,
  useKubeconfigContexts,
  type Cluster,
  type KubeconfigContext,
  type ListResult,
} from '../../api';
import { DetailTip } from '../../components/DetailTip';
import { FilterBox } from '../../components/FilterBox';
import { Icon } from '../../components/Icon';
import { Pill } from '../../components/Pill';
import { TryAgain } from '../../components/TryAgain';
import { bodyCell, headCell, HEAD_ROW, PAD, ROW, TABLE } from '../../components/tableLook';
import { useMedia } from '../../components/useWindowFacts';
import { announce } from '../../shell/announce';
import { clusterBadgeClass, isDisconnected, stateSentence, stateWord } from '../../shell/clusterState';
import { WhyLines, whyNone } from '../../clusters/NoClusters';
import { ClusterWindow } from './ClusterWindow';
import { useMetricsSource, type MetricsSource } from './data';
import { ExtraSwitch } from './extraParts';
import { TilePress } from './ExtraTile';
import { SourceBadge } from './MetricsSource';
import { CARD } from './SettingLine';

/** Past this many entries the list has a search field above it. */
export const SEARCH_FROM = 6;

/** Below this width the entries are rows of a list: the table's columns do not
 *  fit beside the rail without cutting a server's address. */
const NARROW = '(max-width: 1023.98px)';

/** A file name up to this long stays whole on its line; a longer one wraps. */
const FILE_WHOLE = 24;

/** One line of the list: a context of the kubeconfig joined on its name to the
 *  cluster the console built from it, or a cluster where there is no
 *  kubeconfig. */
interface Entry {
  readonly key: string;
  readonly name: string;
  readonly context?: KubeconfigContext | undefined;
  readonly cluster?: Cluster | undefined;
}

/**
 * Settings › Clusters: every context of every kubeconfig, the entry in force
 * first, with its cluster's state, what answers for its metrics, and whether it
 * is on the rail.
 *
 * **The switch is the console's, never the file's.** Off takes the cluster off
 * the rail and disconnects it, so it is no longer asked; on puts it back and
 * connects it. Nothing here writes a kubeconfig.
 *
 * Where the console reads no kubeconfig - in a cluster, shared - the list is
 * the console's clusters, with no switch.
 *
 * What is open or refused is held here and not in a row: turned from a table to
 * a list, as when a tablet is, the rows are drawn anew.
 */
export function ClustersTab(): ReactNode {
  const capabilities = useCapabilities();
  const mode = capabilities.data?.mode;
  const files = mode !== undefined && mode !== 'shared';
  const contexts = useKubeconfigContexts(files);
  const clusters = useClusters();
  const [needle, setNeedle] = useState('');
  const narrow = useMedia(NARROW);
  const [opened, setOpened] = useState<string | undefined>(undefined);
  const railOf = useRail();

  // Read again after a failure, the failure stays on screen.
  if (capabilities.isPending || (clusters.isPending && clusters.errorUpdateCount === 0) || (files && contexts.isPending)) return null;
  const listed = clusters.data?.state === 'ok' ? clusters.data.items : [];
  const byName = new Map(listed.map((one) => [one.name, one]));
  // What was read stays when it cannot be read again: the failure is said over it.
  const read = files && contexts.data?.state === 'ok' ? contexts.data.items : undefined;
  const failed = files && (contexts.isError || (read === undefined && contexts.data?.state !== 'empty'));
  const entries: readonly Entry[] =
    read?.map((context) => ({
      key: `${context.file}\u0000${context.name}\u0000${context.unreadable === true ? 'x' : ''}`,
      name: context.name,
      context,
      cluster: context.shadowed === true || context.unreadable === true ? undefined : byName.get(context.name),
    })) ?? listed.map((cluster) => ({ key: cluster.name, name: cluster.name, cluster }));
  // A list that could not be read is not an empty one.
  const none = whyNone(clusters.data, mode);
  const unlisted = clusters.data?.state !== 'ok' && clusters.data?.state !== 'empty' && none === undefined;
  const inWindow = entries.find((one) => one.key === opened);
  const row = (entry: Entry): RowProps => ({
    entry,
    switched: read !== undefined,
    rail: railOf(entry.cluster),
    open: () => {
      setOpened(entry.key);
    },
  });
  const label = read === undefined ? 'Clusters' : 'Kubeconfig contexts';
  const searchable = entries.length >= SEARCH_FROM;
  const shown = searchable ? entries.filter((one) => matches(one, needle)) : entries;

  return (
    <section data-kubeconfig={failed ? 'failed' : read === undefined ? 'none' : 'ok'} className={`${CARD} text-sm`}>
      <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-1 pb-1">
        <h2 className="text-base font-medium">{files ? 'Kubeconfig' : 'Clusters'}</h2>
        {searchable ? (
          // The whole line on a phone.
          <FilterBox
            name="kubeconfig"
            value={needle}
            onChange={setNeedle}
            label={read === undefined ? 'Filter clusters' : 'Filter contexts'}
            placeholder="Filter"
            title={read === undefined ? 'Cluster' : 'Context, cluster or file'}
            fill
            className="sm:w-64 pointer-coarse:my-1.5"
          />
        ) : null}
      </div>
      {failed ? (
        <Unread what="contexts" query={contexts} />
      ) : null}
      {unlisted ? (
        <Unread what="clusters" query={clusters} />
      ) : null}
      {narrow ? (
        <ul aria-label={label}>
          {shown.map((entry) => (
            <Line key={entry.key} {...row(entry)} />
          ))}
        </ul>
      ) : (
        <table className={`${TABLE} w-full`} aria-label={label}>
          <thead>
            <tr className={HEAD_ROW}>
              {(read === undefined ? ['Cluster', 'State', 'Metrics', 'Source'] : ['Context', 'State', 'Metrics', 'File', 'Server']).map((head) => (
                <th key={head} scope="col" className={headCell()}>
                  {head}
                </th>
              ))}
              {read === undefined ? null : (
                <th scope="col" className={`${headCell()} text-right`}>
                  In the rail
                </th>
              )}
            </tr>
          </thead>
          <tbody>
            {shown.map((entry) => (
              <Row key={entry.key} {...row(entry)} />
            ))}
          </tbody>
        </table>
      )}
      {shown.length === 0 && !(unlisted && entries.length === 0) ? (
        <div data-kubeconfig-none="" className="px-2 py-2 text-muted">
          {needle.trim() !== '' ? (
            read === undefined ? 'No cluster matches.' : 'No context matches.'
          ) : files && none !== undefined ? (
            <WhyLines why={none} />
          ) : (
            'No cluster'
          )}
        </div>
      ) : null}
      {inWindow === undefined ? null : (
        <ClusterWindow
          key={inWindow.key}
          name={inWindow.name}
          file={inWindow.context?.file}
          server={inWindow.context?.server}
          asked={asks(inWindow.cluster)}
          onClose={() => {
            setOpened(undefined);
          }}
        />
      )}
    </section>
  );
}

/** A list that could not be read: said, the reason a tap away, and read again
 *  on a press. */
function Unread<T>({ what, query }: { what: 'contexts' | 'clusters'; query: UseQueryResult<ListResult<T>> }): ReactNode {
  const why = (query.error ?? query.failureReason)?.message ?? query.data?.reason?.message ?? '';
  const line = (
    <>
      <Icon name="warning" />
      The {what} could not be read
    </>
  );
  return (
    <div role="alert" data-unread={what} className="flex flex-wrap items-center gap-x-3 gap-y-1 pb-1.5 pointer-coarse:gap-y-2 pointer-coarse:py-2">
      <p className="flex items-center gap-2 text-bad">{why === '' ? line : <DetailTip text={why}>{line}</DetailTip>}</p>
      <TryAgain disabled={query.isFetching} onClick={() => void query.refetch()} />
    </div>
  );
}

/** Whether `entry` matches `needle`: its name, its cluster or its file, case ignored. */
function matches(entry: Entry, needle: string): boolean {
  const n = needle.trim().toLowerCase();
  if (n === '') return true;
  return [entry.name, entry.context?.cluster, entry.context?.file].some((v) => v !== undefined && v.toLowerCase().includes(n));
}

/**
 * Whether a cluster is asked for its metrics: on the rail and reachable, as the
 * console last knew it. One it is disconnected from, one off the rail and one
 * that does not answer are never asked from here.
 */
function asks(cluster: Cluster | undefined): boolean {
  return cluster !== undefined && cluster.state === 'ok' && cluster.hidden !== true;
}

/** What the tab hands a row or a line. */
interface RowProps {
  entry: Entry;
  /** Whether the list has the rail's switch. */
  switched: boolean;
  rail: Rail;
  /** Opens the entry's window. */
  open: () => void;
}

/** What a row and a line read alike. */
function useEntry(entry: Entry): {
  asked: boolean;
  source: MetricsSource | undefined;
  metrics: ReactNode;
} {
  const asked = asks(entry.cluster);
  const read = useMetricsSource(entry.name, asked);
  const source = asked ? read.data : undefined;
  return {
    asked,
    source,
    metrics: asked ? <SourceBadge source={source} failed={read.error} /> : null,
  };
}

const PRESS = 'pointer-coarse:size-11';

function Row({ entry, switched, rail, open }: RowProps): ReactNode {
  const { asked, source, metrics } = useEntry(entry);
  const { context, cluster } = entry;
  const file = context === undefined ? '—' : fileName(context.file);
  const failed = rail.failed !== undefined;
  const unreadable = context?.unreadable === true;
  return (
    <>
      <tr {...marks(entry)} className={`${failed || unreadable ? '' : ROW} ${cluster === undefined ? 'text-muted' : ''}`}>
        <td className={`${bodyCell()} wrap`}>
          <Name entry={entry} />
        </td>
        <td className={bodyCell()}>
          <StateOf entry={entry} />
        </td>
        <td className={bodyCell()}>
          <span className="inline-flex items-center gap-1">
            {metrics ?? '—'}
            {asked && source?.editable === true ? (
              <TilePress icon="edit" title="Metrics service" label={`Metrics service of ${entry.name}`} onClick={open} className={PRESS} data={{ 'data-cluster-edit': entry.name }} />
            ) : null}
          </span>
        </td>
        {switched ? (
          <>
            <td className={file.length <= FILE_WHOLE ? bodyCell() : `${bodyCell()} wrap`} title={context?.file}>
              {file}
            </td>
            <td className={`${bodyCell()} wrap font-mono`}>{context?.server === undefined ? '—' : <Address server={context.server} />}</td>
            <td className={`${bodyCell()} text-right`}>
              <RailSwitch entry={entry} rail={rail} />
            </td>
          </>
        ) : (
          <td className={`${bodyCell()} wrap font-mono`}>{sourceOf(source)}</td>
        )}
      </tr>
      {unreadable ? (
        <tr className={ROW}>
          <td colSpan={6} className={`${PAD} wrap pb-2`}>
            <WhyUnreadable context={context} />
          </td>
        </tr>
      ) : null}
      {failed ? (
        <tr className={ROW}>
          <td colSpan={6} className={`${PAD} wrap pb-1.5`}>
            <RailFailure of={entry.name} said={rail.failed} />
          </td>
        </tr>
      ) : null}
    </>
  );
}

/** The same on a narrow screen: the name, its state and its metrics under it. */
function Line({ entry, switched, rail, open }: RowProps): ReactNode {
  const { asked, source, metrics } = useEntry(entry);
  const { context, cluster } = entry;
  const details = cluster !== undefined && (switched || (asked && source?.editable === true));
  return (
    <li {...marks(entry)} className={`border-t border-line/50 py-1.5 first:border-t-0 ${cluster === undefined ? 'text-muted' : ''}`}>
      <div className="flex min-h-9 items-center gap-1">
        <div className="min-w-0 flex-1">
          <Name entry={entry} after />
          {/* A badge too long for the narrowest screen wraps, rather than run under the gear. */}
          <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-xs text-muted [&_[data-pill]]:whitespace-normal">
            <StateOf entry={entry} />
            {cluster === undefined && context !== undefined && context.name !== '' ? <span className="wrap-anywhere">{fileName(context.file)}</span> : null}
            {metrics}
          </div>
          {switched || source === undefined || source.source === '' ? null : <div className="mt-0.5 font-mono text-xs wrap-anywhere text-muted">{source.source}</div>}
        </div>
        {details ? (
          <TilePress icon="settings" title="Details" label={`Details of ${entry.name}`} onClick={open} className={PRESS} data={{ 'data-cluster-edit': entry.name }} />
        ) : null}
        {switched ? <RailSwitch entry={entry} rail={rail} /> : null}
      </div>
      {context?.unreadable === true ? <WhyUnreadable context={context} /> : null}
      <RailFailure of={entry.name} said={rail.failed} />
    </li>
  );
}

function marks({ name, context }: Entry): Readonly<Record<`data-${string}`, string>> {
  if (context?.unreadable === true) return { 'data-unreadable': context.file };
  return { 'data-context': name, ...(context?.shadowed === true ? { 'data-shadowed': '' } : {}) };
}

function sourceOf(source: MetricsSource | undefined): string {
  const address = source?.source === '' ? source.address : source?.source;
  return address === undefined || address === '' ? '—' : address;
}

/** The context's name, its cluster's name in the kubeconfig in its tooltip, and
 *  a dot on the current one: before the names in the table, where every row
 *  keeps its room, and after the name in the list. */
function Name({ entry: { name, context }, after = false }: { entry: Entry; after?: boolean }): ReactNode {
  if (context?.unreadable === true) return <span title={context.file}>{fileName(context.file)}</span>;
  const other = context?.cluster !== undefined && context.cluster !== name;
  return (
    <span className={`inline-flex items-center gap-1.5 ${after ? 'flex-row-reverse justify-end' : ''}`}>
      {after && context?.current !== true ? null : (
        <span aria-hidden="true" className={`size-1.5 shrink-0 rounded-full ${context?.current === true ? 'bg-accent' : 'bg-transparent'}`} />
      )}
      <span className="font-mono wrap-anywhere" title={other ? `Cluster ${context.cluster ?? ''}` : undefined}>
        {breakable(name)}
      </span>
      {context?.current === true ? <span className="sr-only">(current)</span> : null}
    </span>
  );
}

function StateOf({ entry: { name, context, cluster } }: { entry: Entry }): ReactNode {
  if (context?.unreadable === true) {
    return (
      <DetailTip text={`${context.file} could not be read`}>
        <Pill tone="bad">unreadable</Pill>
      </DetailTip>
    );
  }
  if (context?.shadowed === true) {
    return (
      <DetailTip text={`${name} is taken from an earlier file`}>
        <Pill neutral="muted">shadowed</Pill>
      </DetailTip>
    );
  }
  if (cluster === undefined) return '—';
  return (
    <span className="inline-flex items-center gap-1.5" title={stateSentence(cluster)}>
      <span aria-hidden="true" className={`shrink-0 ${clusterBadgeClass(cluster)}`} />
      {isDisconnected(cluster) ? 'disconnected' : stateWord(cluster.state)}
    </span>
  );
}

/** One cluster's switch: its write, and why the last one was refused. */
interface Rail {
  readonly failed?: string | undefined;
  readonly pending: boolean;
  readonly toggle: () => void;
}

/** Each cluster's switch, several of which may be written at once. Off: off the
 *  rail, then disconnected. On: back on the rail, then connected where it was
 *  disconnected. */
function useRail(): (cluster: Cluster | undefined) => Rail {
  const queryClient = useQueryClient();
  const [acts, setActs] = useState<Readonly<Record<string, { pending: boolean; failed?: string | undefined }>>>({});
  const act = useMutation({
    onMutate: (one: Cluster) => {
      setActs((was) => ({ ...was, [one.name]: { pending: true } }));
    },
    mutationFn: async (one: Cluster) => {
      // The rail half first: a refused hide or reveal stops here, before the
      // connection is touched. A connection answer that is not ok is a half
      // done, said as the rail says it.
      if (one.hidden === true) {
        await setRailReveal(one.name);
        if (isDisconnected(one)) {
          const answer = await setClusterConnection(one.name, 'connect');
          if (answer.state !== 'ok') throw new Error(`Added, not connected: ${answer.reason.message}`);
        }
      } else {
        await setRailHide(one.name, true);
        if (!isDisconnected(one)) {
          const answer = await setClusterConnection(one.name, 'disconnect');
          if (answer.state !== 'ok') throw new Error(`Hidden, not disconnected: ${answer.reason.message}`);
        }
      }
    },
    onSuccess: (_, one) => {
      const label = one.label ?? one.name;
      announce(one.hidden === true ? `${label} added to the rail.` : `${label} removed from the rail.`);
    },
    onSettled: async (_, error, one) => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: queryKeys.clusters }),
        queryClient.invalidateQueries({ queryKey: queryKeys.preferences }),
      ]);
      setActs((was) => ({ ...was, [one.name]: { pending: false, failed: error === null ? undefined : error.message || 'Failed' } }));
    },
  });
  return (cluster) => {
    const last = cluster === undefined ? undefined : acts[cluster.name];
    return {
      failed: last?.failed,
      pending: last?.pending === true,
      toggle: () => {
        if (cluster !== undefined && last?.pending !== true) act.mutate(cluster);
      },
    };
  };
}

function RailSwitch({ entry, rail }: { entry: Entry; rail: Rail }): ReactNode {
  if (entry.cluster === undefined) return null;
  return (
    <ExtraSwitch finger on={entry.cluster.hidden !== true} label={`${entry.name} in the rail`} disabled={false} pending={rail.pending} onToggle={rail.toggle} />
  );
}

/** Which file does not read, and the line to repair, under its row (#1094). */
function WhyUnreadable({ context: { file, reason } }: { context: KubeconfigContext }): ReactNode {
  // `w-0 min-w-full`: as RailFailure below.
  return (
    <div data-why-unreadable={file} className="w-0 min-w-full text-xs wrap-anywhere">
      <p className="font-mono text-muted">{breakable(file)}</p>
      {reason === undefined ? null : <p className="mt-0.5 text-bad">{reason.message}</p>}
    </div>
  );
}

/** Why the switch was refused, under the row and as wide as it. */
function RailFailure({ of, said }: { of: string; said: string | undefined }): ReactNode {
  if (said === undefined) return null;
  // `w-0 min-w-full`: as wide as the table, whose columns it does not widen.
  return (
    <p role="alert" data-rail-failure={of} className="w-0 min-w-full text-xs wrap-anywhere text-bad">
      {said}
    </p>
  );
}

/** A server's address, its port never cut in two. */
function Address({ server }: { server: string }): ReactNode {
  const port = /:\d+$/.exec(server)?.[0] ?? '';
  return (
    <>
      {breakable(server.slice(0, server.length - port.length))}
      {port === '' ? null : (
        <>
          <wbr />
          <span className="whitespace-nowrap">{port}</span>
        </>
      )}
    </>
  );
}

/** A name that may wrap after its hyphens and dots, before it does inside a word. */
function breakable(name: string): ReactNode {
  return name.split(/(?<=[-.])/).map((part, i) => (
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
