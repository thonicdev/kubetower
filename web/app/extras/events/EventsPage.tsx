import { keepPreviousData, useQuery, type UseQueryResult } from '@tanstack/react-query';
import { useMemo, useRef, useState, type ReactNode } from 'react';
import { useParams, useSearchParams } from 'react-router';
import { Failure, isRefused, OldAnswer, Pending as Waiting, pageTitle, useDeclarePageFacts } from '@kubetower/ui';

import { DEFAULT_WINDOW, WINDOWS, namespaceQuery, pageQuery, type Answer, type Tiles as TilesData, type Window } from './data';
import { TILE_KEYS, axisOf, narrow, normalCount, normalSaid, shownTypes, unreadTiles, within, type Filters, type TileKey } from './model';
import { Causes, Controls, Sources, useHighlight } from './parts';
import { Correlations, EventsHead, Timeline, shownChanges, useSpan } from './timeline';

/** The page under an answer: its figures, what broke after what changed, the timeline and the causes, under the filters given. */
function Board({
  cluster,
  query,
  answer,
  filters,
  onFilters,
  window,
  onWindow,
  tilesOf = answer.tiles,
  sources = answer.sources,
}: {
  cluster: string;
  query: UseQueryResult<Answer>;
  answer: Answer;
  filters: Filters;
  onFilters: (next: Filters) => void;
  window: Window;
  onWindow: (w: Window) => void;
  /** The figures the head shows; the answer's own when omitted, null while a namespace's are read. */
  tilesOf?: TilesData | null | undefined;
  /** What those figures were read from; the answer's own when omitted. */
  sources?: Answer['sources'] | undefined;
}): ReactNode {
  const narrowed = useMemo(() => narrow(answer, filters), [answer, filters]);
  // Normal Events wait behind a toggle, unless the Type filter chose a type.
  const [normal, setNormal] = useState(false);
  const causes = useMemo(() => shownTypes(narrowed, filters, normal), [narrowed, filters, normal]);
  const axis = useMemo(() => axisOf(causes, shownChanges(answer), answer.since, answer.generatedAt), [causes, answer]);
  const [span, onSpan] = useSpan(JSON.stringify([window, filters, normal]), axis);
  const [from, to] = span;
  const seen = useMemo(() => within(causes, axis, [from, to]), [causes, axis, from, to]);
  const normals = useMemo(() => normalSaid(within(narrowed, axis, [from, to])), [narrowed, axis, from, to]);
  const highlight = useHighlight();
  // The changes stand above the chart: while it is pressed they keep their height, or it would leave the finger.
  // From one key to the next they may only grow, which the chart scrolls past, so that none of them is cut.
  // What is under them keeps its height too: a page that got shorter would bring the chart down. And the
  // browser does not hold the page by one of the changes, which it would follow as they change places.
  // Let go, everything goes: a press takes over from a key, and ends for both.
  const panel = useRef<HTMLElement>(null);
  const under = useRef<HTMLDivElement>(null);
  const onHold = (on: boolean, by: 'press' | 'key') => {
    if (under.current !== null) under.current.style.minHeight = on ? `${String(under.current.offsetHeight)}px` : '';
    if (panel.current === null) return;
    const { offsetHeight, style } = panel.current;
    if (on) style[by === 'press' ? 'height' : 'minHeight'] = `${String(offsetHeight)}px`;
    else style.height = style.minHeight = '';
    style.setProperty('overflow-anchor', on ? 'none' : '');
  };
  return (
    <div data-events="" className="flex flex-col gap-4">
      <EventsHead tiles={tilesOf ?? undefined} sources={sources} filters={filters} onTile={(tile) => onFilters({ ...filters, tile })} window={window} onWindow={onWindow} reading={query.isFetching} onRead={() => void query.refetch()} />
      <OldAnswer query={query} />
      <Controls answer={answer} filters={filters} onFilters={onFilters} />
      <Sources answer={answer} />
      <Correlations answer={answer} causes={causes} seen={seen} axis={axis} highlight={highlight} panel={panel} />
      <div ref={under} className="flex flex-col gap-4">
        <Timeline
          answer={answer}
          causes={causes}
          seen={seen}
          highlight={highlight}
          clock={{ axis, span, onSpan, onHold }}
          old={query.isError}
          normal={filters.type === '' ? { on: normal, count: normals, any: normalCount(narrowed) > 0, onToggle: () => setNormal(!normal) } : undefined}
          scope={filters.namespace === '' ? undefined : { namespace: filters.namespace, tiles: tilesOf, sources }}
        />
        <Causes cluster={cluster} answer={answer} causes={seen} highlight={highlight} hidden={normal || filters.type !== '' ? 0 : normalCount(narrowed)} />
      </div>
    </div>
  );
}

/**
 * Event Intelligence, at `/c/:cluster/x/events`: the figures, the timeline of
 * what changed with the Events under it, and the causes. The address carries
 * `window`, `tile`, `namespace`, `type` and `kind`, so a link lands on the same view.
 * Asked again every 30 s only while the page is on screen. Nothing here
 * changes a cluster.
 */
export function EventsPage(): ReactNode {
  const { cluster = '' } = useParams<{ cluster: string }>();
  useDeclarePageFacts({ title: 'Event Intelligence' });
  const [params, setParams] = useSearchParams();
  const asked = params.get('window') ?? '';
  const window: Window = (WINDOWS as readonly string[]).includes(asked) ? (asked as Window) : DEFAULT_WINDOW;
  const tile = params.get('tile') ?? '';
  const filters: Filters = {
    tile: (TILE_KEYS as readonly string[]).includes(tile) ? (tile as TileKey) : '',
    namespace: params.get('namespace') ?? params.get('ns') ?? '',
    type: params.get('type') ?? '',
    kind: params.get('kind') ?? '',
  };
  const query = useQuery({ ...pageQuery(cluster, window), placeholderData: keepPreviousData });
  const answer = query.data;
  // The tiles follow the namespace: the route reads that namespace alone, so
  // its figures are the namespace's, where the whole answer's are the cluster's.
  const scoped = useQuery({ ...namespaceQuery(cluster, window, filters.namespace), enabled: filters.namespace !== '', placeholderData: keepPreviousData });
  const inside = filters.namespace !== '' && scoped.data?.namespace === filters.namespace ? scoped.data : undefined;
  const tilesOf = filters.namespace === '' ? undefined : (inside?.tiles ?? (scoped.isError ? unreadTiles(isRefused(scoped.error) ? 'denied' : 'failed') : null));

  const write = (next: Filters, w: Window) =>
    setParams(
      (current) => {
      const out = new URLSearchParams(current);
      const put = (name: string, value: string) => (value === '' ? out.delete(name) : out.set(name, value));
      put('window', w === DEFAULT_WINDOW ? '' : w);
      put('tile', next.tile);
      out.delete('ns');
      put('namespace', next.namespace);
      put('type', next.type);
      put('kind', next.kind);
      return out;
      },
      { replace: true },
    );

  return (
    <div id="events" className="flex flex-col gap-4 p-4" aria-busy={query.isFetching}>
      {answer === undefined ? (
        <>
          <h1 className={pageTitle}>Event Intelligence</h1>
          {query.isError ? <Failure error={query.error} onRetry={() => void query.refetch()} /> : <Waiting what="the events" />}
        </>
      ) : (
        <Board cluster={cluster} query={query} answer={answer} tilesOf={tilesOf} sources={inside?.sources} filters={filters} onFilters={(next) => write(next, window)} window={window} onWindow={(w) => write(filters, w)} />
      )}
    </div>
  );
}
