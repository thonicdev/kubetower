import { useMemo, useState, type CSSProperties, type ReactNode, type RefObject } from 'react';
import { Icon, Mark, TimeBrush, RefreshButton, focusRing, pageTitle, useAsked, type IconName, type Level, type Span } from '@kubetower/ui';

import { ago, type Answer, type Cause, type Change, type ChangeKind, type Tiles as TilesData, type Window } from './data';
import {
  BINS,
  CHANGE_TONE,
  PAGE_WORKLOADS,
  TILE_HINT,
  TILE_LABEL,
  binOf,
  binSpan,
  changeLit,
  changeShort,
  changeTitle,
  correlations,
  counted,
  figure,
  groupNodes,
  heldOf,
  laneLit,
  lanesOf,
  maxOf,
  nodeGroupLabel,
  nodeTracks,
  partOf,
  timesOf,
  WHOLE,
  objectsWord,
  spot,
  TILE_KEYS,
  sourceOf,
  ticks,
  tileWord,
  workloadsOf,
  type Axis,
  type Correlation,
  type Filters,
  type Focus,
  type NodeGroup,
  type Lane,
  type Times,
  type TileKey,
  type WorkloadRow,
} from './model';
import { CutName, NormalToggle, SPREAD, WindowPicker, approx, same, type Highlight } from './parts';

/** A change's kind as a shape: seven colors alone are not seven kinds. */
const CHANGE_ICON: Readonly<Record<ChangeKind, IconName>> = {
  rollout: 'delivery',
  rollback: 'back',
  config: 'config',
  scaling: 'scale',
  'node-added': 'node',
  'node-notready': 'warning',
  edit: 'edit',
};

const KIND_WORD: Readonly<Record<ChangeKind, string>> = {
  rollout: 'rollout',
  rollback: 'rollback',
  config: 'config',
  scaling: 'scaling',
  'node-added': 'node added',
  'node-notready': 'node not ready',
  edit: 'edit',
};

/** The most plates a cell stacks, and the most changes drawn as an icon: past it they would cover each other. */
const PLATES = 8;
const ICONS = 24;

/** A change's kind, on its color. */
function KindMark({ kind, small = false }: { kind: ChangeKind; small?: boolean }): ReactNode {
  return (
    <span aria-hidden="true" className={`grid shrink-0 place-items-center rounded-full text-plate-ink-light ${small ? 'size-4 [--icon:calc(var(--spacing)*2.5)]' : 'size-6 [--icon:calc(var(--spacing)*3.5)]'} ${CHANGE_TONE[kind]}`}>
      <Icon name={CHANGE_ICON[kind]} />
    </span>
  );
}

/* -------------------------------------------------------------------------- */
/* The head                                                                   */
/* -------------------------------------------------------------------------- */

const CHIPS = [
  ['crashLoop', 'bad'],
  ['oomKilled', 'bad'],
  ['failedScheduling', 'warn'],
] as const satisfies readonly (readonly [TileKey, Level])[];

/** The page's five figures, the Warnings as its headline; pressing one filters the page, pressing it again does not. */
export function EventsHead({
  tiles,
  sources,
  filters,
  onTile,
  window,
  onWindow,
  reading,
  onRead,
}: {
  /** The figures for the chosen namespace; undefined while they are being read. */
  tiles: TilesData | undefined;
  /** What those figures were read from. */
  sources: Pick<Answer['sources'], 'events' | 'pods'>;
  filters: Filters;
  onTile: (key: TileKey | '') => void;
  window: Window;
  onWindow: (w: Window) => void;
  reading: boolean;
  onRead: () => void;
}): ReactNode {
  const ask = useAsked<TileKey | ''>(filters.tile);
  const waiting = tiles === undefined;
  const of = (key: TileKey) => tiles?.[key] ?? { count: 0, state: 'failed' as const };
  const read = (key: TileKey) => !waiting && of(key).state === 'read';
  const part = (key: TileKey) => read(key) && !sourceOf(key, sources).complete;
  const word = (key: TileKey) => (waiting ? '…' : `${part(key) ? '≥ ' : ''}${read(key) ? figure(of(key).count) : tileWord(of(key))}`);
  // None counted is calm, and only over a whole read: it is never the proof that all is well.
  const levelOf = (key: TileKey, above: Level): Level => (!read(key) ? 'unknown' : of(key).count > 0 ? above : part(key) ? 'unknown' : 'off');
  const toggle = (key: TileKey): void => onTile(ask((was) => (was === key ? '' : key)));
  const press = (key: TileKey) => {
    const tile = of(key);
    return {
      type: 'button' as const,
      'data-tile': key,
      'data-state': waiting ? 'pending' : tile.state,
      'data-count': read(key) ? tile.count : undefined,
      'data-level': key === 'objectsTouched' ? undefined : levelOf(key, key === 'crashLoop' || key === 'oomKilled' ? 'bad' : 'warn'),
      'aria-pressed': filters.tile === key,
      title: waiting ? TILE_LABEL[key] : read(key) ? TILE_HINT[key] : `${TILE_LABEL[key]}: ${tileWord(tile)}`,
    };
  };
  const on = (key: TileKey) => (filters.tile === key ? 'border-accent bg-panel-2' : 'border-transparent hover:bg-panel-2');
  const touched = of('objectsTouched');
  // Where nothing was read, the title says it once. A pressed one stays, to be released.
  const none = !waiting && !TILE_KEYS.some(read);
  const shown = (key: TileKey) => !none || filters.tile === key;
  const chips = CHIPS.filter(([key]) => shown(key));
  return (
    <header className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className={pageTitle}>Event Intelligence</h1>
        {/* On two lines the areas where a finger presses the choice and the button stay apart. */}
        <div className="ml-auto flex flex-wrap items-center gap-2 pointer-coarse:gap-y-3.5">
          <WindowPicker window={window} onWindow={onWindow} />
          <RefreshButton reading={reading} onRefresh={onRead} />
        </div>
      </div>
      <div aria-label="Tiles" role="group" aria-busy={waiting} className="flex flex-col gap-3">
        <div className="-ml-2 flex flex-wrap items-baseline gap-x-1 gap-y-1">
          <button {...press('warnings')} onClick={() => toggle('warnings')} className={`flex flex-wrap items-baseline gap-x-3 rounded-lg border px-2 text-left ${on('warnings')} ${focusRing}`}>
            <span className="flex items-center gap-3 text-4xl font-semibold tabular-nums">
              {levelOf('warnings', 'warn') === 'off' ? null : <Mark level={levelOf('warnings', 'warn')} size={30} />}
              {waiting || read('warnings') ? word('warnings') : 'Warnings'}
            </span>
            <span className="text-2xl font-medium">{!waiting && !read('warnings') ? word('warnings') : of('warnings').count === 1 && !part('warnings') ? 'warning' : 'warnings'}</span>
          </button>
          {shown('objectsTouched') ? (
            <button {...press('objectsTouched')} onClick={() => toggle('objectsTouched')} className={`rounded-lg border px-2 py-1 text-base text-muted tabular-nums ${on('objectsTouched')} ${focusRing}`}>
              / {waiting || read('objectsTouched') ? `${word('objectsTouched')} ${touched.count === 1 && !part('objectsTouched') ? 'object' : 'objects'}` : `objects ${word('objectsTouched')}`}
            </button>
          ) : null}
        </div>
        {chips.length === 0 ? null : (
          <ul className="flex flex-wrap gap-2">
            {chips.map(([key, above]) => (
              <li key={key}>
                <button {...press(key)} onClick={() => toggle(key)} className={`flex items-center gap-2 rounded-full border px-3 py-1 text-sm pointer-coarse:min-h-11 ${filters.tile === key ? 'border-accent bg-panel-2' : 'border-line bg-panel hover:bg-panel-2'} ${focusRing}`}>
                  {levelOf(key, above) === 'off' ? null : <Mark level={levelOf(key, above)} />}
                  <span className="font-semibold tabular-nums">{word(key)}</span>
                  <span className="text-muted">{TILE_LABEL[key]}</span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>
    </header>
  );
}

/* -------------------------------------------------------------------------- */
/* What changed, then what broke                                              */
/* -------------------------------------------------------------------------- */

/** When the Warnings that came after a correlation's changes began and ended. */
function afterwards(c: Correlation, causes: readonly Cause[], changes: readonly Change[], axis: Axis): { at: number; from: number; to: number } {
  const ids = new Set(c.changes);
  const times = changes.filter((x) => ids.has(x.id)).map((x) => Date.parse(x.time));
  const at = times.length === 0 ? axis.start : Math.min(...times);
  let from = Infinity;
  let to = -Infinity;
  for (const cause of causes) {
    if (cause.type !== 'Warning') continue;
    for (const g of cause.groups) {
      if (g.since === undefined || !ids.has(g.since)) continue;
      from = Math.min(from, Date.parse(g.firstSeen));
      to = Math.max(to, Date.parse(g.lastSeen));
    }
  }
  return { at, from: from === Infinity ? at : from, to: to === -Infinity ? at : to };
}

/**
 * The changes Warnings came after, a line each on the timeline's clock, most
 * Events first: the change as a mark, the wait as dashes, the Warnings as a
 * bar as thick as they are many. A line lights its rows and its markers, as a
 * change's marker does. Over a part of the time the changes with Warnings in
 * it come first, the others say none, and the panel is never lower than over
 * the whole. It grows where a line needs more room, once the finger is up
 * (`panel`): the chart under it stays where it is pressed.
 */
export function Correlations({ answer, causes, seen = causes, axis, highlight, panel, compact = false }: { answer: Answer; causes: readonly Cause[]; /** Those causes over the part of time looked at. */ seen?: readonly Cause[]; axis: Axis; highlight: Highlight; panel?: RefObject<HTMLElement | null>; compact?: boolean }): ReactNode {
  const [more, setMore] = useState(false);
  const whole = useMemo(() => correlations(causes, answer.changes, groupNodes(answer.changes).groups), [causes, answer.changes]);
  const list = useMemo(() => {
    if (seen === causes) return whole;
    const part = correlations(seen, answer.changes, groupNodes(answer.changes).groups);
    const inPart = new Set(part.map((c) => c.id));
    return [...part, ...whole.filter((c) => !inPart.has(c.id)).map((c) => ({ ...c, count: 0, objects: 0, reasons: [] }))];
  }, [whole, seen, causes, answer.changes]);
  if (list.length === 0) return null;
  const first = compact ? 2 : 3;
  const shown = more ? list : list.slice(0, first);
  const top = maxOf(whole.map((c) => c.count), 1);
  const { focus } = highlight;
  const row = (c: Correlation, ghost = false): ReactNode => {
    const on = same(focus, 'correlation', c.id);
    const lit = focus !== null && c.changes.some((id) => changeLit(focus, id, causes));
    const dim = focus !== null && !lit && !on;
    const to: NonNullable<Focus> = { kind: 'correlation', id: c.id, ids: c.changes };
    const { at, from, to: last } = afterwards(c, causes, answer.changes, axis);
    const [xAt, xFrom, xTo] = [spot(at, axis), spot(from, axis), spot(last, axis)];
    return (
      <li key={c.id}>
        <button
          type="button"
          data-correlation={ghost ? undefined : c.id}
          data-lit={lit || on}
          aria-pressed={on}
          title={`${c.label} → ${c.reasons.map((r) => `${r.reason} × ${counted(r)} · ${objectsWord({ objects: r.objects, kinds: [] })}`).join('\n')}`}
          onMouseEnter={() => highlight.hover(to)}
          onMouseLeave={() => highlight.hover(null)}
          onClick={() => highlight.pin(to)}
          className={`grid w-full grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1.5 px-4 py-2.5 text-left ${on || lit ? 'bg-panel-2' : 'hover:bg-panel-2'} ${dim || c.count === 0 ? 'opacity-50' : ''} ${focusRing}`}
        >
          <span className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1">
            <span className="flex max-w-full items-center gap-2">
              <KindMark kind={c.kind} />
              <span className="min-w-0 font-semibold wrap-anywhere">{c.label}</span>
              <span className="shrink-0 text-xs text-muted tabular-nums">{ago(new Date(at).toISOString(), answer.generatedAt)}</span>
            </span>
            <span className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-0.5 text-xs">
              {c.reasons.map((r) => (
                <span key={r.reason} className="flex max-w-full items-center gap-1.5">
                  <Mark level="warn" size={12} />
                  <span className="min-w-0 truncate">{r.reason}</span>
                  <span data-reason-count="" className="shrink-0 whitespace-nowrap font-semibold tabular-nums">{counted(r)}</span>
                  <span className="shrink-0 text-muted">{objectsWord({ objects: r.objects, kinds: [] })}</span>
                </span>
              ))}
            </span>
          </span>
          <span data-correlation-count={ghost ? undefined : ''} className="self-start text-xl font-semibold tabular-nums">{counted(c)}</span>
          <span aria-hidden="true" data-after={ghost ? undefined : `${String(Math.round(xAt))}-${String(Math.round(xFrom))}-${String(Math.round(xTo))}`} className="relative col-span-2 block h-5">
            <span className="absolute inset-x-0 top-1/2 h-px bg-line" />
            {c.count === 0 ? null : <span className="absolute top-1/2 -translate-y-1/2 border-t-2 border-dashed border-muted" style={{ left: `${String(xAt)}%`, width: `${String(Math.max(0, xFrom - xAt))}%` }} />}
            {c.count === 0 ? null : <span
              className="absolute top-1/2 min-w-1.5 -translate-y-1/2 rounded-full bg-warn"
              style={{ left: `${String(Math.min(xFrom, 99.5))}%`, width: `${String(Math.max(0, xTo - xFrom))}%`, height: `${String(20 + 70 * Math.sqrt(c.count / top))}%` }}
            />}
            <span className={`absolute top-1/2 size-3.5 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-panel ${CHANGE_TONE[c.kind]}`} style={{ left: `${String(xAt)}%` }} />
          </span>
        </button>
      </li>
    );
  };
  return (
    <section ref={panel} aria-label="Correlations" data-correlations="" className="@container overflow-hidden rounded-2xl border border-line bg-panel">
      {seen === causes ? (
        <ul className="divide-y divide-line">{shown.map((c) => row(c))}</ul>
      ) : (
        <div className="grid">
          {/* The whole's lines, unseen, hold the height: only longer ones than theirs make it grow. */}
          <ul aria-hidden="true" className="invisible col-start-1 row-start-1 min-w-0 divide-y divide-line">{(more ? whole : whole.slice(0, first)).map((c) => row(c, true))}</ul>
          <ul data-part="" className="col-start-1 row-start-1 min-w-0 divide-y divide-line">{shown.map((c) => row(c))}</ul>
        </div>
      )}
      {list.length > first && !more ? (
        <button type="button" data-correlations-more="" className={`w-full border-t border-line px-4 py-2 text-left text-xs text-accent underline ${focusRing}`} onClick={() => setMore(true)}>
          +{list.length - first}
        </button>
      ) : null}
    </section>
  );
}

/* -------------------------------------------------------------------------- */
/* The timeline                                                               */
/* -------------------------------------------------------------------------- */

/** `n` plates, one on the other. */
const stackOf = (n: number, color: string): CSSProperties => ({
  height: `calc(var(--spacing) * ${String(n * 1.25 - 0.25)})`,
  background: `repeating-linear-gradient(to top, ${color} 0 var(--spacing), transparent var(--spacing) calc(var(--spacing) * 1.25))`,
});

const cellTitle = (v: number, i: number, axis: Axis): string => (v === 0 ? binSpan(i, axis) : `${approx(v)} · ${binSpan(i, axis)}\n${SPREAD}`);

/** A row's cells: plates for a workload, as high as its Events are many, and a shade for one of its reasons. */
function Strip({ bins, max, warning, axis, span, plates }: { bins: readonly number[]; max: number; warning: boolean; axis: Axis; span: Span; plates: boolean }): ReactNode {
  const high = (v: number) => (v === 0 ? 0 : Math.max(1, Math.round((v / max) * PLATES)));
  const peak = maxOf(bins.map(high), 1);
  return (
    <span data-strip="" className="relative col-span-2 row-start-2 flex min-w-0 gap-px @lg:gap-0.5" style={plates ? { height: `calc(var(--spacing) * ${String(peak * 1.25)})` } : { height: 'calc(var(--spacing) * 2)' }}>
      {bins.map((v, i) => {
        const inside = i >= span[0] && i < span[1];
        const color = !inside ? 'var(--color-line)' : warning ? 'var(--color-warn)' : 'var(--color-muted)';
        return (
          <span key={i} data-cell={i} data-count={v === 0 ? undefined : Math.round(v * 100) / 100} title={cellTitle(v, i, axis)} className="flex h-full min-w-0 flex-1 items-end">
            {v === 0 ? null : plates ? (
              <span className="w-full rounded-xs" style={stackOf(high(v), color)} />
            ) : (
              <span className="h-full w-full rounded-xs" style={{ background: color, opacity: 0.3 + 0.7 * Math.sqrt(v / max) }} />
            )}
          </span>
        );
      })}
    </span>
  );
}

/** What the page and the tab both draw of the answer: the clock, the rows, and the part of time looked at. */
export interface Clock {
  axis: Axis;
  span: Span;
  onSpan: (next: Span) => void;
  /** A press on the chart began or ended. */
  onHold?: (on: boolean, by: 'press' | 'key') => void;
}

/** The part of time looked at, forgotten once what it was taken over changes. */
export function useSpan(over: string, axis: Axis): [Span, (next: Span) => void] {
  const [held, setHeld] = useState<{ over: string; times: Times }>({ over, times: timesOf(WHOLE, axis) });
  return [held.over === over ? partOf(held.times, axis) : WHOLE, (span) => setHeld({ over, times: timesOf(span, axis) })];
}

/**
 * The timeline: how much happened over the window, with the two handles that
 * choose a part of it; what changed, each change a mark with a line down to
 * the last workload whose Warnings came after it; then one row per workload,
 * busiest first, that unfolds to its reasons. The axis starts where the
 * activity does.
 */
export function Timeline({
  answer,
  causes,
  seen = causes,
  highlight,
  clock,
  normal,
  compact = false,
  scope,
  old = false,
}: {
  answer: Answer;
  causes: readonly Cause[];
  /** Those causes over the part of time looked at. */
  seen?: readonly Cause[];
  highlight: Highlight;
  clock: Clock;
  /** A namespace the page is filtered to, its tiles, null while they are read, and what they were read from. */
  scope?: { namespace: string; tiles: TilesData | null | undefined; sources: Pick<Answer['sources'], 'events'> } | undefined;
  /** The Normal toggle, where the Type filter has not chosen. */
  normal?: { on: boolean; count: string; any: boolean; onToggle: () => void } | undefined;
  /** An object's tab: no part of time to choose. */
  compact?: boolean;
  /** Over an answer whose refresh failed. */
  old?: boolean;
}): ReactNode {
  const { axis, span, onSpan, onHold } = clock;
  const changes = useMemo(() => shownChanges(answer), [answer]);
  const nodes = useMemo(() => groupNodes(changes), [changes]);
  const lanes = useMemo(() => lanesOf(causes, axis), [causes, axis]);
  const all = useMemo(() => workloadsOf(lanes), [lanes]);
  // The rows keep their order and their cells; their counts are those of the part looked at.
  const part = useMemo(() => new Map((seen === causes ? lanes : lanesOf(seen, axis)).map((l) => [l.key, l])), [lanes, seen, causes, axis]);
  const workloads = seen === causes ? all : all.filter((w) => w.lanes.some((l) => part.has(l.key)));
  const [pages, setPages] = useState(1);
  const [unfolded, setUnfolded] = useState<ReadonlySet<string> | null>(null);
  const open = unfolded ?? new Set(all.slice(0, 1).map((w) => w.key));
  const toggle = (key: string) => {
    const next = new Set(open);
    if (next.has(key)) next.delete(key);
    else next.add(key);
    setUnfolded(next);
  };
  const totals = useMemo(() => Array.from({ length: BINS }, (_, i) => all.reduce((n, w) => n + (w.bins[i] ?? 0), 0)), [all]);
  const drawn = workloads.slice(0, pages * PAGE_WORKLOADS);
  const laneMax = useMemo(() => maxOf(lanes.flatMap((l) => l.bins), 1), [lanes]);
  const rowMax = maxOf(drawn.flatMap((w) => w.bins), 1);
  const { focus } = highlight;
  const held = scope === undefined ? heldOf(answer) : scope.tiles ? heldOf(answer, scope.namespace, scope.tiles) : undefined;
  // A line goes from a change down to the last row its Warnings are in; nodes that came together have one.
  const lines = [...nodes.others.map((c) => ({ id: c.id, kind: c.kind, at: Date.parse(c.time), ids: [c.id] })), ...nodes.groups.map((g) => ({ id: g.id, kind: g.kind, at: g.first, ids: g.changes.map((c) => c.id) }))];
  const stems = lines.flatMap(({ id, kind, at, ids }) => {
    const reach = drawn.reduce((last, w, i) => (w.lanes.some((l) => ids.some((one) => l.sinces.has(one))) ? i : last), -1);
    return reach < 0 ? [] : [{ id, kind, reach, x: spot(at, axis), lit: focus === null ? undefined : ids.some((one) => changeLit(focus, one, causes)) }];
  });
  const hoverable = (to: NonNullable<Focus>) => ({
    onMouseEnter: () => highlight.hover(to),
    onMouseLeave: () => highlight.hover(null),
    onClick: () => highlight.pin(to),
  });
  // Nothing to place on the axis - no cause drawn, no node, no change - so no
  // row and no axis: only the toggle and the figures under it, when there are any.
  const nothing = all.length === 0 && nodes.groups.length === 0 && nodes.others.length === 0;
  if (nothing && (normal === undefined || !normal.any) && held === undefined) return null;
  const kinds = [...new Set(changes.map((c) => c.kind))];
  return (
    <section aria-label="Timeline" data-timeline="" data-axis-start={axis.start} className={`@container flex flex-col overflow-hidden rounded-2xl border border-line bg-panel px-4 py-3 ${old ? 'opacity-60 grayscale' : ''}`}>
      {nothing || compact || all.length === 0 ? null : <TimeBrush bins={totals} span={span} onSpan={onSpan} onHold={onHold} say={(bin) => binSpan(Math.min(BINS - 1, bin), axis)} label="Time" ticks={[]} />}
      {nothing ? null : (
        <div data-axis="" className="relative h-5 text-2xs text-muted tabular-nums">
          {ticks(axis).map((t, i, list) => (
            <span
              key={t.at}
              data-tick=""
              // On a phone every other inner tick is left out, or their labels meet.
              className={`absolute whitespace-nowrap ${i === 0 ? '' : i === list.length - 1 ? '-translate-x-full' : '-translate-x-1/2'} ${i % 2 === 1 && i < list.length - 1 ? 'hidden @lg:inline' : ''}`}
              style={{ left: `${String(t.at)}%` }}
            >
              {t.label}
            </span>
          ))}
        </div>
      )}
      {nodes.groups.length > 0 ? <Nodes groups={nodes.groups} answer={answer} causes={causes} axis={axis} highlight={highlight} hoverable={hoverable} /> : null}
      {nodes.others.length > 0 ? (
        <div data-changes="" className="relative my-1.5 h-7">
          {nodes.others.map((c) => {
            const lit = changeLit(focus, c.id, causes);
            const hits = stems.some((s) => s.id === c.id);
            const icon = nodes.others.length <= ICONS;
            return (
              <button
                key={c.id}
                type="button"
                data-change={c.id}
                data-kind={c.kind}
                data-lit={lit}
                data-dim={focus !== null && !lit}
                aria-label={changeShort(c)}
                aria-pressed={same(focus, 'change', c.id)}
                title={changeTitle(c, ago(c.time, answer.generatedAt))}
                {...hoverable({ kind: 'change', id: c.id })}
                className={`absolute top-1/2 grid -translate-x-1/2 -translate-y-1/2 place-items-center rounded-full text-plate-ink-light ${
                  !icon ? 'size-3' : hits ? 'size-5 [--icon:calc(var(--spacing)*3)] @lg:size-7 @lg:[--icon:calc(var(--spacing)*4)]' : 'size-4 opacity-70 [--icon:calc(var(--spacing)*2.5)] @lg:size-5 @lg:[--icon:calc(var(--spacing)*3)]'
                } ${CHANGE_TONE[c.kind]} ${lit ? 'z-10 ring-2 ring-fg' : ''} ${focus !== null && !lit ? 'opacity-30' : ''} ${focusRing}`}
                style={{ left: `${String(spot(Date.parse(c.time), axis))}%` }}
              >
                {icon ? <Icon name={CHANGE_ICON[c.kind]} /> : null}
              </button>
            );
          })}
        </div>
      ) : null}
      <div data-rows="" className="flex flex-col">
        {drawn.map((w, i) => (
          <Workload
            key={w.key}
            w={w}
            open={open.has(w.key)}
            onToggle={() => toggle(w.key)}
            axis={axis}
            span={span}
            max={rowMax}
            laneMax={laneMax}
            focus={focus}
            part={part}
            stems={stems.filter((s) => s.reach >= i).map((s) => ({ ...s, last: s.reach === i }))}
          />
        ))}
      </div>
      <div className={`flex flex-wrap items-center gap-x-3 gap-y-1.5 text-2xs text-muted ${nothing ? '' : 'border-t border-line pt-2'}`}>
        {normal === undefined ? null : <NormalToggle on={normal.on} count={normal.count} any={normal.any} onToggle={normal.onToggle} />}
        {kinds.map((k) => (
          <span key={k} className="flex items-center gap-1.5">
            <KindMark kind={k} small />
            {KIND_WORD[k]}
          </span>
        ))}
        <span className="ml-auto flex items-center gap-2 tabular-nums">
          {held === undefined ? null : (
            <span data-held="" title="Warnings in the lists · Warnings counted" className="rounded bg-panel-2 px-1.5 py-0.5">
              {figure(held.held)} of {(scope?.sources ?? answer.sources).events.complete ? '' : '≥ '}{figure(held.total)}
            </span>
          )}
          {workloads.length > drawn.length ? (
            <>
              <span data-rows-shown="" title="Workloads drawn · Workloads">
                {drawn.length} of {workloads.length}
              </span>
              <button type="button" className={`text-accent underline ${focusRing}`} onClick={() => setPages((p) => p + 1)}>
                +{Math.min(PAGE_WORKLOADS, workloads.length - drawn.length)}
              </button>
            </>
          ) : null}
        </span>
      </div>
    </section>
  );
}

/** The changes the page draws: a config or an edit only where it concerns a workload. */
export const shownChanges = (answer: Pick<Answer, 'changes'>): Change[] => answer.changes.filter((c) => (c.kind !== 'config' && c.kind !== 'edit') || c.referenced);

/** The nodes that came and went: a bar from the first to the last of those that came together. */
function Nodes({ groups, answer, causes, axis, highlight, hoverable }: { groups: readonly NodeGroup[]; answer: Answer; causes: readonly Cause[]; axis: Axis; highlight: Highlight; hoverable: (to: NonNullable<Focus>) => object }): ReactNode {
  const { track, tracks } = useMemo(() => nodeTracks(groups, axis), [groups, axis]);
  const { focus } = highlight;
  const sum = (kind: NodeGroup['kind']) => groups.filter((g) => g.kind === kind).reduce((n, g) => n + g.changes.length, 0);
  const [added, notReady] = [sum('node-added'), sum('node-notready')];
  const pct = (bin: number) => `${String((bin / BINS) * 100)}%`;
  return (
    <div data-nodes-row="" className="flex flex-col gap-1 pb-1">
      <span className="flex items-center gap-1.5 text-xs">
        <span className="text-muted">Nodes</span>
        {added > 0 ? <span className="rounded bg-plate-green/25 px-1 text-2xs tabular-nums">+{added}</span> : null}
        {notReady > 0 ? <span className="rounded bg-plate-red/30 px-1 text-2xs tabular-nums">!{notReady}</span> : null}
      </span>
      <div className="relative rounded-sm bg-panel-2" style={{ height: `calc(var(--spacing) * ${String(4 * tracks)})` }}>
        {groups.map((g) => {
          const from = binOf(g.first, axis);
          const to = binOf(g.last, axis) + 1;
          const at = track.get(g.id) ?? 0;
          const lit = focus !== null && g.changes.some((c) => changeLit(focus, c.id, causes));
          const id = g.changes.length === 1 ? (g.changes[0] as Change).id : g.id;
          const target: NonNullable<Focus> = g.changes.length === 1 ? { kind: 'change', id } : { kind: 'correlation', id: g.id, ids: g.changes.map((c) => c.id) };
          return (
            <button
              key={g.id}
              type="button"
              data-node-group={g.id}
              data-nodes={g.changes.length}
              data-lit={lit}
              data-track={at}
              aria-label={nodeGroupLabel(g)}
              aria-pressed={same(focus, target.kind, target.id)}
              title={[nodeGroupLabel(g), ...g.changes.map((c) => `${c.name} · ${ago(c.time, answer.generatedAt)}`)].join('\n')}
              {...hoverable(target)}
              className={`absolute grid min-w-4 place-items-center rounded-sm text-plate-ink-light [--icon:calc(var(--spacing)*3)] ${CHANGE_TONE[g.kind]} ${lit ? 'z-10 ring-2 ring-fg' : 'hover:ring-1 hover:ring-muted'} ${focus !== null && !lit ? 'opacity-30' : ''} ${focusRing}`}
              style={{ left: pct(from), width: pct(to - from), top: `${String((at / tracks) * 100)}%`, height: `${String(100 / tracks)}%` }}
            >
              <Icon name={CHANGE_ICON[g.kind]} />
            </button>
          );
        })}
      </div>
    </div>
  );
}

interface Stem {
  id: string;
  kind: ChangeKind;
  x: number;
  lit: boolean | undefined;
  last: boolean;
}

function Workload({
  w,
  open,
  onToggle,
  axis,
  span,
  max,
  laneMax,
  focus,
  part,
  stems,
}: {
  w: WorkloadRow;
  open: boolean;
  onToggle: () => void;
  axis: Axis;
  span: Span;
  max: number;
  laneMax: number;
  focus: Focus;
  /** The lanes over the part of time looked at, by key. */
  part: ReadonlyMap<string, Lane>;
  stems: readonly Stem[];
}): ReactNode {
  const lit = focus !== null && w.lanes.some((l) => laneLit(focus, l));
  const dim = focus !== null && !lit;
  const lanes = w.lanes.flatMap((l) => {
    const now = part.get(l.key);
    return now === undefined ? [] : [{ ...l, count: now.count, estimated: now.estimated, objects: now.objects }];
  });
  return (
    <div className="relative flex flex-col gap-1.5 border-t border-line py-2">
      {stems.map((s) => (
        <span
          key={s.id}
          aria-hidden="true"
          data-stem={s.id}
          className={`pointer-events-none absolute top-0 w-0.5 -translate-x-1/2 ${s.last ? 'bottom-2' : '-bottom-px'} ${CHANGE_TONE[s.kind]} ${s.lit === undefined ? 'opacity-60' : s.lit ? '' : 'opacity-15'}`}
          style={{ left: `${String(s.x)}%` }}
        />
      ))}
      <div
        data-workload={w.key}
        data-lit={lit}
        data-dim={dim}
        title={`${w.namespace === '' ? w.name : `${w.namespace}/${w.name}`} · ${lanes.map((l) => `${l.reason} × ${counted(l)}`).join(' · ')}`}
        className={`relative grid grid-cols-[minmax(0,1fr)_auto] items-start gap-x-3 gap-y-1.5 ${dim ? 'opacity-35' : ''}`}
      >
        <button type="button" aria-expanded={open} onClick={onToggle} className={`flex min-w-0 flex-col items-start gap-x-3 gap-y-0.5 text-left text-xs @2xl:flex-row @2xl:items-center ${focusRing}`}>
          <span className="flex max-w-full items-center gap-1.5 bg-panel pr-2 @2xl:max-w-3/5">
            <span className="w-3 shrink-0 text-muted">{open ? '▾' : '▸'}</span>
            <CutName name={w.name} className="text-sm font-semibold" />
          </span>
          {/* A long name leaves the namespace its room: beside it, or on the line under it. */}
          <span className="flex max-w-full min-w-0 items-center gap-3 pl-4.5 @2xl:flex-1 @2xl:pl-0">
            {w.namespace === '' ? null : (
              <span data-workload-namespace="" title={w.namespace} className="max-w-48 shrink-0 truncate bg-panel text-muted">
                {w.namespace}
              </span>
            )}
            {open ? null : <span className="min-w-0 truncate bg-panel text-muted tabular-nums">{lanes.map((l) => `${l.reason} ${counted(l)}`).join(' · ')}</span>}
          </span>
        </button>
        <Strip bins={w.bins} max={max} warning={w.type === 'Warning'} axis={axis} span={span} plates />
        <span className="col-start-2 row-start-1 bg-panel pl-1 text-base font-semibold tabular-nums">{counted({ count: lanes.reduce((n, l) => n + l.count, 0), estimated: lanes.some((l) => l.estimated) })}</span>
      </div>
      {open
        ? lanes.map((l) => {
            const laneOn = focus !== null && laneLit(focus, l);
            return (
              <div
                key={l.key}
                data-lane={`${l.namespace}/${l.workload}/${l.reason}`}
                data-since={[...l.sinces][0]}
                data-lit={laneOn}
                data-dim={focus !== null && !laneOn}
                title={`${l.reason} × ${counted(l)} · ${objectsWord({ objects: l.objects, kinds: [] })}`}
                className={`relative grid grid-cols-[minmax(0,1fr)_auto] gap-x-3 gap-y-0.5 text-xs ${focus !== null && !laneOn ? 'opacity-35' : ''}`}
              >
                <span data-lane-name="" className="flex min-w-0 items-center gap-1.5 justify-self-start bg-panel pr-2 pl-4.5">
                  <Mark level={l.type === 'Warning' ? 'warn' : 'off'} size={10} />
                  <span className="min-w-0 truncate">{l.reason}</span>
                  <span className="shrink-0 text-muted">· {l.objects}</span>
                </span>
                <Strip bins={l.bins} max={laneMax} warning={l.type === 'Warning'} axis={axis} span={span} plates={false} />
                <span className="col-start-2 row-start-1 bg-panel pl-1 text-muted tabular-nums">{counted(l)}</span>
              </div>
            );
          })
        : null}
    </div>
  );
}
