import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import { Link } from 'react-router';
import { btnToggle, focusRing, objectPath } from '@kubetower/ui';

import { WINDOWS, ago, sinceFirstSeen, type Answer, type Cause, type Section, type Window } from './data';

export type { Focus } from './model';
import {
  causeKey,
  causeLit,
  changeLabel,
  changeOf,
  figure,
  groupNodes,
  nodeGroupLabel,
  objectsWord,
  options,
  pluralOf,
  type Filters,
  type Focus,
  type NodeGroup,
} from './model';

/** How many causes the list draws before "more", and how many objects one cause unfolds to. */
export const PAGE_CAUSES = 100;
export const PAGE_OBJECTS = 50;

/** The window's words, as the other extras spell a period. */
const WINDOW_WORD: Readonly<Record<Window, string>> = { '15m': '15 min', '1h': '1 h', '3h': '3 h' };

const select = `rounded-md border border-line bg-panel px-2 py-1 text-xs ${focusRing}`;

/**
 * The end of a name that tells it from its siblings: a pod's ReplicaSet and pod
 * hashes (`-7f9c6d8b5-x2k9q`), else its last ten characters. None for a name
 * short enough to need no cut in the middle, nor for a dotted name whose first
 * DNS labels are kept instead (`headOf`).
 */
export function tailOf(name: string): string {
  if (name.length <= 24 || headOf(name) !== '') return '';
  const parts = name.split('-');
  if (parts.length >= 3) {
    const hashes = `-${parts.slice(-2).join('-')}`;
    if (hashes.length <= 17) return hashes;
  }
  return name.slice(-10);
}

/** The longest start kept whole: an EKS node's `ip-` and four three-digit parts, and some room. */
const HEAD_MAX = 20;

/**
 * The start of a dotted name that tells it from its siblings: its first DNS
 * labels, as many whole as HEAD_MAX holds, as the Overview keeps a node's
 * (`ip-10-0-12-34` of `ip-10-0-12-34.eu-west-1.compute.internal`), the domain
 * after it being what the nodes of one cluster share. A short first label
 * takes the next with it, so API services of one version stay apart
 * (`v1beta1.custom` and `v1beta1.external`, #210). None for a name short
 * enough to need no cut, for a name with no dot, or for a first label longer
 * than HEAD_MAX, which would hold its row open: that one keeps its end
 * (`tailOf`).
 */
export function headOf(name: string): string {
  if (name.length <= 24) return '';
  let dot = name.indexOf('.');
  if (dot <= 0 || dot > HEAD_MAX) return '';
  for (let next = name.indexOf('.', dot + 1); next > dot + 1 && next <= HEAD_MAX; next = name.indexOf('.', next + 1)) dot = next;
  return name.slice(0, dot);
}

/**
 * A name cut where it says least: a pod's in the middle, its start giving way
 * with an ellipsis and its end staying; a dotted name's at its end, its first
 * DNS label staying. The whole name is its tooltip, and its text.
 *
 * A dotted name whose start (`headOf`) holds more labels than the first keeps
 * only the first whole: the labels after it give way second, after the rest
 * of the name and before it, so the row is never held open past its first
 * label and two API services of one version still differ (#210).
 *
 * **The part kept is never cut.** The box is a grid of a `minmax(0,1fr)` part
 * that gives way and an `auto` part kept: at its smallest (a parent's
 * min-content) the first track is zero and only the kept part counts, and at
 * its widest the whole name fits. With no `min-w-0` on the box, a flex or grid
 * parent cannot make it narrower than what it keeps; what sits beside it
 * yields instead.
 */
export function CutName({ name, className = '' }: { name: string; className?: string }): ReactNode {
  const head = headOf(name);
  if (head !== '') {
    const first = name.slice(0, name.indexOf('.'));
    const next = head.slice(first.length);
    return (
      <span data-cut-name="" title={name} className={`grid ${next === '' ? 'grid-cols-[auto_minmax(0,1fr)]' : 'grid-cols-[auto_minmax(0,auto)_minmax(0,1fr)]'} ${className}`}>
        <span className="whitespace-nowrap" data-cut-name-start="">
          {first}
        </span>
        {next === '' ? null : (
          <span className="min-w-0 truncate" data-cut-name-next="">
            {next}
          </span>
        )}
        <span className="min-w-0 truncate">{name.slice(head.length)}</span>
      </span>
    );
  }
  const tail = tailOf(name);
  if (tail === '') {
    return (
      <span data-cut-name="" title={name} className={`min-w-0 truncate ${className}`}>
        {name}
      </span>
    );
  }
  return (
    <span data-cut-name="" title={name} className={`grid grid-cols-[minmax(0,1fr)_auto] ${className}`}>
      <span className="min-w-0 truncate">{name.slice(0, name.length - tail.length)}</span>
      <span className="whitespace-nowrap" data-cut-name-end="">
        {tail}
      </span>
    </span>
  );
}

/**
 * A source that was not read whole, in two words: a refusal for this person,
 * a read nobody could review, a failure, or a narrowed answer. Its note is the
 * hover. A source read whole says nothing.
 */
export function SourceNote({ what, section }: { what: string; section: Section | undefined }): ReactNode {
  if (section === undefined || (section.state === 'read' && section.complete)) return null;
  const word = section.state === 'denied' ? 'refused' : section.state === 'unreviewable' ? 'not reviewed' : section.state === 'failed' ? 'not read' : 'partial';
  return (
    <span data-source={what} data-state={section.state} title={section.note ?? ''} className={`text-xs ${section.state === 'read' ? 'text-muted' : 'text-warn'}`}>
      {what}: {word}
    </span>
  );
}

export function Sources({ answer }: { answer: Answer }): ReactNode {
  const s = answer.sources;
  const notes = [
    ['Events', s.events],
    ['ReplicaSets', s.replicasets],
    ['ControllerRevisions', s.controllerrevisions],
    ['Pods', s.pods],
    ['ConfigMaps', s.configmaps],
    ['Nodes', s.nodes],
    ['HPAs', s.horizontalpodautoscalers],
    ['PDBs', s.poddisruptionbudgets],
    ['NetworkPolicies', s.networkpolicies],
    ['Ingresses', s.ingresses],
    ['Services', s.services],
  ] as const;
  const shown = notes.filter(([, sec]) => sec !== undefined && !(sec.state === 'read' && sec.complete));
  if (shown.length === 0) return null;
  return (
    <div data-sources="" className="flex flex-wrap gap-x-3 gap-y-1">
      {notes.map(([what, sec]) => (
        <SourceNote key={what} what={what} section={sec} />
      ))}
    </div>
  );
}

/** The window, 15 minutes to 3 hours, as a row of buttons. */
export function WindowPicker({ window, onWindow }: { window: Window; onWindow: (w: Window) => void }): ReactNode {
  return (
    <div role="group" aria-label="Window" className="flex overflow-hidden rounded-md border border-line">
      {WINDOWS.map((w) => (
        <button
          key={w}
          type="button"
          data-window={w}
          aria-pressed={window === w}
          onClick={() => onWindow(w)}
          className={`px-2.5 py-1 text-xs tabular-nums ${window === w ? 'bg-panel-2 text-fg' : 'bg-panel text-muted hover:bg-panel-2'} ${focusRing}`}
        >
          {WINDOW_WORD[w]}
        </button>
      ))}
    </div>
  );
}

/** Namespace, type and kind: the controls over the list. */
export function Controls({
  answer,
  filters,
  onFilters,
}: {
  answer: Answer;
  filters: Filters;
  onFilters: (next: Filters) => void;
}): ReactNode {
  const opts = useMemo(() => options(answer), [answer]);
  const set = (name: 'namespace' | 'type' | 'kind', value: string) => onFilters({ ...filters, [name]: value });
  return (
    <div className="flex flex-wrap items-center gap-2">
      <select
        aria-label="Namespace"
        title={filters.namespace === '' ? 'Namespace' : filters.namespace}
        value={filters.namespace}
        onChange={(e) => set('namespace', e.target.value)}
        className={`${select} max-w-full min-w-0 sm:max-w-72`}
      >
        <option value="">Namespace</option>
        {opts.namespaces.map((n) => (
          <option key={n} value={n}>
            {n}
          </option>
        ))}
      </select>
      <select aria-label="Type" value={filters.type} onChange={(e) => set('type', e.target.value)} className={select}>
        <option value="">Type</option>
        {opts.types.map((n) => (
          <option key={n} value={n}>
            {n}
          </option>
        ))}
      </select>
      {/* A custom resource's kind can be as long as a namespace: capped the same way. */}
      <select
        aria-label="Kind"
        title={filters.kind === '' ? 'Kind' : filters.kind}
        value={filters.kind}
        onChange={(e) => set('kind', e.target.value)}
        className={`${select} max-w-full min-w-0 sm:max-w-72`}
      >
        <option value="">Kind</option>
        {opts.kinds.map((n) => (
          <option key={n} value={n}>
            {n}
          </option>
        ))}
      </select>
    </div>
  );
}

export interface Highlight {
  focus: Focus;
  hover: (next: Focus) => void;
  pin: (next: NonNullable<Focus>) => void;
  clear: () => void;
}

/** Hover lights while the pointer is on a change; a click pins it until the next click or Escape. */
export function useHighlight(): Highlight {
  const [pinned, setPinned] = useState<Focus>(null);
  const [hovered, setHovered] = useState<Focus>(null);
  const clear = useCallback(() => {
    setPinned(null);
    setHovered(null);
  }, []);
  const pin = useCallback((next: NonNullable<Focus>) => setPinned((cur) => (cur !== null && cur.kind === next.kind && cur.id === next.id ? null : next)), []);
  useEffect(() => {
    if (pinned === null && hovered === null) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') clear();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [pinned, hovered, clear]);
  return { focus: hovered ?? pinned, hover: setHovered, pin, clear };
}

export const same = (a: Focus, kind: NonNullable<Focus>['kind'], id: string): boolean => a !== null && a.kind === kind && a.id === id;

/**
 * A cell's figure: "<1" for a sliver, "≈ 37" where the spread split an Event.
 * A share is a sum of floating-point products, so a whole count can arrive as
 * 9.999999999999998: within a millionth of a whole number it is that number.
 */
export function approx(v: number): string {
  const whole = Math.round(v);
  if (whole !== 0 && Math.abs(v - whole) < 1e-6) return figure(whole);
  if (v > 0 && v < 1) return '<1';
  return Number.isInteger(v) ? figure(v) : `≈ ${figure(v)}`;
}

/** A cause's or an object's count, `≈` where it is a share over a part of the time. */
const counted = (n: number): string => (Number.isInteger(n) ? String(n) : approx(n));

/**
 * Why a cell holds a fraction: the answer has each object's first and last
 * Event, not each Event's time. An Event dated past now (a node's clock ahead)
 * is spread up to now, so the whole count stays on the axis.
 */
export const SPREAD = 'Spread evenly from each object’s first to last Event, up to now at the latest';

/** The toggle that adds the Normal Events back, with how many there are: none in the part of time looked at is said, none at all is no toggle. */
export function NormalToggle({ on, count, any = count > 0, onToggle }: { on: boolean; count: number; any?: boolean | undefined; onToggle: () => void }): ReactNode {
  if (!any) return null;
  return (
    <button
      type="button"
      data-normal-toggle=""
      aria-pressed={on}
      onClick={onToggle}
      className={`${btnToggle(on)} gap-1.5`}
    >
      <span className={`size-2 rounded-full ${on ? 'bg-muted' : 'border border-muted'}`} />
      Normal
      <span className="tabular-nums text-muted">{approx(count)}</span>
    </button>
  );
}

function objectHref(cluster: string, kind: string, namespace: string, name: string): string | undefined {
  const plural = pluralOf(kind);
  return plural === undefined ? undefined : objectPath({ cluster, kind: plural, namespace, name });
}

/** The longest kind a phone writes on one line whatever is beside it, in characters:
 *  `StatefulSet` and `Deployment` are under it. */
const USUAL_KIND = 12;

/** An object's name in an open cause row: a line of its own on a phone. */
const NAME_LINE = 'max-sm:order-last max-sm:col-span-full';

function CauseRow({ cluster, answer, cause, highlight, nodeGroups }: { cluster: string; answer: Answer; cause: Cause; highlight: Highlight; nodeGroups: ReadonlyMap<string, NodeGroup> }): ReactNode {
  const [open, setOpen] = useState(false);
  const [pages, setPages] = useState(1);
  const since = changeOf(answer, cause.since);
  // A node of a group that came together is said as the group.
  const group = since === undefined ? undefined : nodeGroups.get(since.id);
  const sinceWord = since === undefined ? '' : group !== undefined && group.changes.length > 1 ? nodeGroupLabel(group) : changeLabel(since);
  const age = ago(since === undefined ? cause.lastSeen : since.time, answer.generatedAt);
  const shown = cause.groups.slice(0, pages * PAGE_OBJECTS);
  const key = causeKey(cause);
  const on = same(highlight.focus, 'cause', key);
  const dim = highlight.focus !== null && !on && !causeLit(highlight.focus, cause);
  return (
    <li data-cause={cause.reason} data-type={cause.type} data-active={on} className={`flex flex-col ${dim ? 'opacity-50' : ''}`}>
      <button
        type="button"
        aria-expanded={open}
        aria-pressed={on}
        title={cause.message}
        onClick={() => {
          setOpen(!open);
          highlight.pin({ kind: 'cause', id: key });
        }}
        className={`flex items-center gap-2 py-2 text-left text-sm ${on ? 'text-fg' : ''} ${focusRing}`}
      >
        <span className="w-3 shrink-0 text-xs text-muted">{open ? '▾' : '▸'}</span>
        <span className={`size-2 shrink-0 rounded-full ${cause.type === 'Warning' ? 'bg-warn' : 'bg-muted'}`} />
        {/* The summary goes to a line of its own rather than squeezing the
            reason (#584): the reason is cut only when it is wider than a line
            alone. In a summary wider than a line, `since …` gives way first,
            then the objects word. An open row cuts nothing: both run on as
            text, over as many lines as they need. */}
        <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-0.5">
          <span className={`min-w-0 font-semibold ${open ? 'wrap-anywhere' : 'flex'}`}>
            <span className={open ? '' : 'min-w-0 truncate'} title={cause.message === '' ? cause.reason : `${cause.reason}\n${cause.message}`} data-cause-reason="">
              {cause.reason}
            </span>{' '}
            <span
              className={`tabular-nums ${open ? 'whitespace-nowrap' : 'shrink-0 ps-1'}`}
              data-cause-count=""
              title={Date.parse(cause.firstSeen) < Date.parse(answer.since) ? sinceFirstSeen(cause.firstSeen, answer.generatedAt) : undefined}
            >
              × {counted(cause.count)}
            </span>
          </span>
          <span className={`min-w-0 text-xs text-muted ${open ? 'wrap-anywhere' : 'flex'}`} data-cause-summary="">
            <span className={open ? 'break-all' : 'min-w-0 truncate'} title={objectsWord(cause)} data-cause-objects="">
              {objectsWord(cause)}
            </span>
            <span className={open ? '' : 'shrink-0 whitespace-pre'}>{' · '}</span>
            {since === undefined ? (
              <span className="shrink-0">last {age}</span>
            ) : (
              <>
                <span className={open ? '' : 'min-w-16 shrink-[999] truncate'} title={`since ${sinceWord}`} data-cause-since="">
                  since {sinceWord}
                </span>
                <span className={open ? '' : 'shrink-0 whitespace-pre'}>{` · ${age}`}</span>
              </>
            )}
          </span>
        </span>
      </button>
      {/* On a phone an object takes two lines, its name on the second: on the
          name's line a kind can be left with room for one letter, and a
          namespace with none. There the kind and the namespace take what the
          count leaves; a long kind wraps, a usual one never does. */}
      {open ? (
        <ul
          data-groups=""
          className="mb-2 ml-3 grid grid-cols-[auto_minmax(0,1fr)_minmax(min-content,2fr)_auto] max-sm:grid-cols-[auto_minmax(0,auto)_1fr] divide-y divide-line rounded-md border border-line sm:ml-8"
        >
          {shown.map((g) => {
            const href = objectHref(cluster, g.kind, g.namespace, g.name);
            const where = g.namespace === '' ? g.name : `${g.namespace}/${g.name}`;
            return (
              <li
                key={`${g.kind}/${g.namespace}/${g.name}`}
                data-group={`${g.namespace}/${g.name}`}
                className="col-span-full grid grid-cols-subgrid items-center gap-x-2 max-sm:items-baseline px-2 py-1 text-xs"
                title={`${where}\n${g.message}`}
              >
                <span data-group-kind="" className={`wrap-anywhere text-2xs text-muted ${g.kind.length <= USUAL_KIND ? 'max-sm:whitespace-nowrap' : ''}`}>
                  {g.kind}
                </span>
                <span data-group-namespace="" className="min-w-0 truncate text-muted" title={g.namespace}>
                  {g.namespace}
                </span>
                {href === undefined ? (
                  <CutName name={g.name} className={NAME_LINE} />
                ) : (
                  <Link to={href} className={`flex text-accent hover:underline ${NAME_LINE} ${focusRing}`}>
                    <CutName name={g.name} />
                  </Link>
                )}
                <span
                  data-group-count=""
                  title={Date.parse(g.firstSeen) < Date.parse(answer.since) ? sinceFirstSeen(g.firstSeen, answer.generatedAt) : undefined}
                  className="whitespace-nowrap text-right tabular-nums text-muted"
                >
                  × {counted(g.count)} · {ago(g.lastSeen, answer.generatedAt)}
                </span>
              </li>
            );
          })}
          {cause.groups.length > shown.length ? (
            <li className="col-span-full px-2 py-1">
              <button type="button" className={`text-xs text-accent underline ${focusRing}`} onClick={() => setPages((p) => p + 1)}>
                +{cause.groups.length - shown.length}
              </button>
            </li>
          ) : null}
        </ul>
      ) : null}
    </li>
  );
}

/** The causes, most-warned first as the server sorts them, PAGE_CAUSES at a time. */
export function Causes({ cluster, answer, causes, highlight, hidden = 0 }: { cluster: string; answer: Answer; causes: readonly Cause[]; highlight: Highlight; /** The Normal Events behind the toggle. */ hidden?: number }): ReactNode {
  const [pages, setPages] = useState(1);
  const nodeGroups = useMemo(() => new Map(groupNodes(answer.changes).groups.flatMap((g) => g.changes.map((c) => [c.id, g] as const))), [answer.changes]);
  const shown = causes.slice(0, pages * PAGE_CAUSES);
  if (causes.length === 0) {
    // An empty answer over a source read whole is a quiet cluster; over one that was not, there is nothing to call quiet;
    // with Normal Events behind the toggle, the toggle says it.
    return answer.sources.events.state === 'read' && answer.sources.events.complete && hidden === 0 ? (
      <p data-none="" className="text-xs text-muted">
        None
      </p>
    ) : null;
  }
  return (
    <section aria-label="Causes" className="flex flex-col rounded-lg border border-line bg-panel px-3.5 py-1">
      <ul className="flex flex-col divide-y divide-line">
        {shown.map((c) => (
          <CauseRow key={causeKey(c)} cluster={cluster} answer={answer} cause={c} highlight={highlight} nodeGroups={nodeGroups} />
        ))}
      </ul>
      {causes.length > shown.length ? (
        <button type="button" className={`self-start py-2 text-xs text-accent underline ${focusRing}`} onClick={() => setPages((p) => p + 1)}>
          +{causes.length - shown.length}
        </button>
      ) : null}
    </section>
  );
}
