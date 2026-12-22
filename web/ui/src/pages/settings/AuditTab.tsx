import { useState, type ReactNode } from 'react';

import { DetailTip } from '../../components/DetailTip';
import { Icon } from '../../components/Icon';
import { Pill } from '../../components/Pill';
import { bodyCell, headCell, HEAD_ROW, ROW, TABLE } from '../../components/tableLook';
import { focusRing } from '../../focus';
import { useAuditTrail, type AuditAct } from './data';

/**
 * Settings › Audit: the acts the console's audit records tell of, newest
 * first, filtered by where they came from (the console's pages or
 * `kubetower mcp`), by person, by tool and by cluster.
 *
 * Five answers, each drawn its own way, so an empty trail never reads as one
 * that could not be read: the acts; none recorded (muted); the audit file
 * unreadable (the bad tone, the reason on a press); and the server profile, whose
 * records leave on standard output and are not read back here. Beside the
 * first three, the log of `kubetower mcp` broken: a bad badge that says what
 * broke it on a press, over whatever the file answered.
 */
export function AuditTab(): ReactNode {
  const trail = useAuditTrail();
  if (trail.isPending) {
    return (
      <p role="status" className="text-sm text-muted">
        Reading the audit records…
      </p>
    );
  }
  const broken = trail.isError ? undefined : trail.data.mcpBroken;
  if (trail.isError || trail.data.state === 'unreadable') {
    const why = trail.isError
      ? trail.error instanceof Error
        ? trail.error.message
        : undefined
      : trail.data.reason;
    const line = (
      <>
        <Icon name="warning" />
        The audit records could not be read
      </>
    );
    return (
      <section data-audit="unreadable" role="alert" className="flex flex-wrap items-center gap-2 rounded-lg border border-bad/40 bg-panel p-3 text-sm">
        {broken === undefined ? null : <BrokenBadge reason={broken} />}
        <p className="flex items-center gap-2 text-bad">{why === undefined || why === '' ? line : <DetailTip text={why}>{line}</DetailTip>}</p>
      </section>
    );
  }
  if (trail.data.state === 'stdout') {
    return (
      <section data-audit="stdout" className="rounded-lg border border-line bg-panel p-3 text-sm">
        <p
          className="flex items-center gap-2 text-muted"
          title="Each replica writes its records to its own standard output, one JSON line each: kubectl logs"
        >
          <Icon name="logs" />
          Records go to standard output
        </p>
      </section>
    );
  }
  if (trail.data.acts.length === 0) {
    return (
      <section
        data-audit="empty"
        className={`flex flex-wrap items-center gap-2 rounded-lg border bg-panel p-3 text-sm ${broken === undefined ? 'border-line' : 'border-bad/40'}`}
      >
        {broken === undefined ? null : <BrokenBadge reason={broken} />}
        <p className="flex items-center gap-2 text-muted">
          <Icon name="shield" />
          No act recorded
        </p>
      </section>
    );
  }
  return <AuditList acts={trail.data.acts} truncated={trail.data.truncated} broken={broken} />;
}

/** The log of `kubetower mcp` broken: every read it makes is refused until the
 *  console restarts. What broke it is the badge's detail. */
function BrokenBadge({ reason }: { reason: string }): ReactNode {
  return (
    <span data-audit-broken="" role="alert">
      <DetailTip text={[reason, 'Every read of kubetower mcp is refused until KubeTower restarts'].filter((line) => line !== '').join('\n')}>
        <Pill tone="bad">
          <span className="flex items-center gap-1">
            <Icon name="warning" />
            MCP audit broken · reads refused
          </span>
        </Pill>
      </DetailTip>
    </span>
  );
}

/** What the list is narrowed to. An empty string is "any". */
export interface AuditFilter {
  source: '' | 'console' | 'mcp';
  who: string;
  tool: string;
  cluster: string;
}

export const ANY: AuditFilter = { source: '', who: '', tool: '', cluster: '' };

/** The acts `filter` keeps, in their order. */
export function filterActs(acts: readonly AuditAct[], filter: AuditFilter): AuditAct[] {
  return acts.filter(
    (act) =>
      (filter.source === '' || act.source === filter.source) &&
      (filter.who === '' || person(act) === filter.who) &&
      (filter.tool === '' || act.tool === filter.tool) &&
      (filter.cluster === '' || act.cluster === filter.cluster),
  );
}

/** How many acts a source button would show: the other filters held, the
 *  source set to `source`. */
export function sourceCount(acts: readonly AuditAct[], filter: AuditFilter, source: AuditFilter['source']): number {
  return filterActs(acts, { ...filter, source }).length;
}

/** The person an act is filed under: who asked, or for an act the console
 *  made for itself, the person whose request caused it. */
export function person(act: AuditAct): string {
  return act.who !== '' ? act.who : (act.onBehalfOf ?? '');
}

/** The distinct values of one field, sorted, empty ones left out. */
export function choices(acts: readonly AuditAct[], of: (act: AuditAct) => string | undefined): string[] {
  const seen = new Set<string>();
  for (const act of acts) {
    const value = of(act);
    if (value !== undefined && value !== '') seen.add(value);
  }
  return [...seen].sort((a, b) => a.localeCompare(b));
}

const SOURCES = [
  { key: '', label: 'All' },
  { key: 'console', label: 'Console' },
  { key: 'mcp', label: 'MCP' },
] as const;

function AuditList({ acts, truncated, broken }: { acts: readonly AuditAct[]; truncated: boolean; broken: string | undefined }): ReactNode {
  const [filter, setFilter] = useState<AuditFilter>(ANY);
  const shown = filterActs(acts, filter);
  const set = (part: Partial<AuditFilter>): void => {
    setFilter((was) => ({ ...was, ...part }));
  };
  const count = (key: AuditFilter['source']): number => sourceCount(acts, filter, key);
  return (
    <section
      data-audit="kept"
      className={`flex min-w-0 flex-col gap-2 rounded-lg border bg-panel p-3 text-sm ${broken === undefined ? 'border-line' : 'border-bad/40'}`}
    >
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        {broken === undefined ? null : <BrokenBadge reason={broken} />}
        <div role="group" aria-label="Source" className="flex overflow-hidden rounded-md border border-line">
          {SOURCES.map((one) => {
            const on = filter.source === one.key;
            return (
              <button
                key={one.key}
                type="button"
                aria-pressed={on}
                data-audit-source={one.key === '' ? 'all' : one.key}
                onClick={() => {
                  set({ source: one.key });
                }}
                className={`flex items-center gap-1.5 px-2.5 py-1 text-xs ${focusRing} ${
                  on ? 'bg-panel-2 text-fg' : 'text-muted hover:text-fg'
                }`}
              >
                {one.label}
                <span data-audit-source-count="" className="tabular-nums text-muted">
                  {count(one.key)}
                </span>
              </button>
            );
          })}
        </div>
        <Choice name="who" label="Person" any="All people" value={filter.who} options={choices(acts, person)} onChange={(who) => set({ who })} />
        <Choice name="tool" label="Tool" any="All tools" value={filter.tool} options={choices(acts, (act) => act.tool)} onChange={(tool) => set({ tool })} />
        <Choice
          name="cluster"
          label="Cluster"
          any="All clusters"
          value={filter.cluster}
          options={choices(acts, (act) => act.cluster)}
          onChange={(cluster) => set({ cluster })}
        />
        <span
          data-audit-count=""
          className="ml-auto text-xs tabular-nums text-muted"
          title={truncated ? `The newest ${String(acts.length)} acts` : undefined}
        >
          {shown.length === acts.length ? acts.length : `${String(shown.length)} / ${String(acts.length)}`}
          {truncated ? '+' : ''}
        </span>
      </div>
      <div className="min-w-0 overflow-x-auto">
        <table className={`${TABLE} w-full`} aria-label="Audit records">
          <thead>
            <tr className={HEAD_ROW}>
              <th scope="col" className={headCell()}>Time</th>
              <th scope="col" className={`${headCell()} hidden sm:table-cell`}>Person</th>
              <th scope="col" className={headCell()}>Act</th>
              <th scope="col" className={`${headCell()} hidden md:table-cell`}>Cluster</th>
              <th scope="col" className={`${headCell()} hidden md:table-cell`}>Object</th>
              <th scope="col" className={`${headCell()} hidden sm:table-cell`}>Decision</th>
              <th scope="col" className={headCell()}>
                <span className="sr-only sm:not-sr-only">Outcome</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {shown.map((act) => (
              <Row key={act.id} act={act} />
            ))}
          </tbody>
        </table>
        {shown.length === 0 ? (
          <p data-audit-none="" className="px-2 py-2 text-muted">
            No act matches
          </p>
        ) : null}
      </div>
    </section>
  );
}

function Choice({
  name,
  label,
  any,
  value,
  options,
  onChange,
}: {
  name: string;
  label: string;
  any: string;
  value: string;
  options: readonly string[];
  onChange: (value: string) => void;
}): ReactNode {
  return (
    <label className="flex min-w-0 items-center">
      <span className="sr-only">{label}</span>
      <select
        name={`audit-${name}`}
        value={value}
        disabled={options.length === 0}
        onChange={(event) => {
          onChange(event.target.value);
        }}
        className={`max-w-48 min-w-0 truncate rounded-md border border-line bg-panel-2 px-2 py-1 text-xs disabled:text-muted ${focusRing}`}
      >
        <option value="">{any}</option>
        {options.map((option) => (
          <option key={option} value={option}>
            {option}
          </option>
        ))}
      </select>
    </label>
  );
}

/** `HH:MM:SS`, and the date before it when it is not today. Local time. */
export function when(iso: string, now: Date = new Date()): { day: string; time: string } {
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return { day: '', time: iso };
  const two = (n: number): string => String(n).padStart(2, '0');
  const time = `${two(at.getHours())}:${two(at.getMinutes())}:${two(at.getSeconds())}`;
  const sameDay = at.toDateString() === now.toDateString();
  const day = sameDay ? '' : `${String(at.getFullYear())}-${two(at.getMonth() + 1)}-${two(at.getDate())}`;
  return { day, time };
}

/** The gate's mark for a statement that names no database (mcpgate.DefaultDatabase). */
export const DEFAULT_DATABASE =
  "none named: the cluster's own, its bootstrap database, else its Secret's dbname, else app";

/** The object an act was about: resource, and namespace/name where there is
 *  one. A target beside a name is one of two things: a statement's database
 *  (`run_sql`), `into`, whose default's mark reads `default`, the mark itself
 *  in `intoTitle`; or the container a debug session joins, `container`, on the
 *  records that add its own container to the pod and exec into it. */
function objectOf(act: AuditAct): { kind: string; where: string; into: string; intoTitle: string; container: string } {
  const kind = [act.group, act.resource].filter((part) => part !== undefined && part !== '').join('.');
  const sub = act.subresource !== undefined && act.subresource !== '' ? `/${act.subresource}` : '';
  const target = act.target ?? '';
  const name = act.name !== '' ? act.name : target;
  const where = [act.namespace, name].filter((part) => part !== '').join('/');
  const beside = act.tool === 'run_sql' && act.name !== '' ? target : '';
  const into = beside === DEFAULT_DATABASE ? 'default' : beside;
  const debugs = kind === 'pods' && (sub === '/ephemeralcontainers' || sub === '/exec');
  const container = debugs && act.name !== '' ? target : '';
  return { kind: `${kind}${sub}`, where, into, intoTitle: beside, container };
}

function Row({ act }: { act: AuditAct }): ReactNode {
  const at = when(act.time);
  const object = objectOf(act);
  const who = person(act);
  return (
    <tr data-audit-act={act.id} data-source={act.source} className={ROW}>
      <td className={`${bodyCell()} tabular-nums`} title={act.ended === undefined ? act.time : `${act.time} → ${act.ended}`}>
        {at.day === '' ? null : <span className="mr-1.5 text-muted">{at.day}</span>}
        {at.time}
        <span className="block sm:hidden">
          <How act={act} />
        </span>
      </td>
      <td className={`${bodyCell()} hidden sm:table-cell`}>
        <span className="inline-flex min-w-0 items-center gap-1.5">
          <span className="truncate" title={act.who === '' && who !== '' ? `The console, for ${who}` : who}>
            {who === '' ? '—' : who}
          </span>
          <How act={act} />
        </span>
      </td>
      <td className={bodyCell()}>
        <span className="flex max-w-36 items-center gap-1.5 truncate sm:max-w-none">
          <ActName act={act} />
        </span>
        <span
          className="flex max-w-36 font-mono text-xs text-muted sm:max-w-64 md:hidden"
          title={[who, act.cluster, object.kind, object.where, object.intoTitle, object.container === '' ? '' : `[${object.container}]`].filter((part) => part !== '').join(' ')}
        >
          <span className="min-w-0 truncate">
            <span className="font-sans sm:hidden">{who === '' ? '' : `${who} · `}</span>
            {act.cluster}
            {object.where === '' ? '' : ` · ${object.where}`}
            {object.into === '' ? '' : ` · ${object.into}`}
          </span>
          {/* The name gives way first; a container's own name only past most of the line. */}
          {object.container === '' ? null : (
            <span data-audit-container-short="" className="ml-1.5 max-w-[calc(100%-var(--spacing)*8)] shrink-0 truncate">
              [{object.container}]
            </span>
          )}
        </span>
      </td>
      <td className={`${bodyCell()} hidden font-mono md:table-cell`}>{act.cluster === '' ? '—' : act.cluster}</td>
      <td className={`${bodyCell()} hidden md:table-cell`}>
        {object.kind === '' && object.where === '' ? (
          '—'
        ) : (
          <span className="font-mono">
            <span className="text-muted">{object.kind}</span>
            {object.where === '' ? null : <span className="ml-1.5">{object.where}</span>}
            {object.into === '' ? null : (
              <span data-audit-database className="ml-1.5 text-muted" title={object.intoTitle}>
                → {object.into}
              </span>
            )}
            {object.container === '' ? null : (
              <span data-audit-container="" className="ml-1.5 text-muted" title={object.container}>
                [{object.container}]
              </span>
            )}
            {act.key === undefined || act.key === '' ? null : <span className="ml-1.5 text-muted">[{act.key}]</span>}
          </span>
        )}
      </td>
      <td className={`${bodyCell()} hidden sm:table-cell`}>
        <Decision decision={act.decision} />
      </td>
      <td className={bodyCell()}>
        <span className="hidden sm:inline">
          <Outcome act={act} />
        </span>
        <Dot act={act} />
      </td>
    </tr>
  );
}

/** How the person came: `kubetower mcp`, or the sign-in method. */
function How({ act }: { act: AuditAct }): ReactNode {
  if (act.source === 'mcp') {
    return (
      <span data-audit-how="mcp">
        <Pill tone="info" title={`kubetower mcp, via ${act.via}`}>
          MCP
        </Pill>
      </span>
    );
  }
  return (
    <span data-audit-how={act.via}>
      <Pill neutral="muted" title={act.via === 'console' ? 'The console, on its own rights' : `Signed in via ${act.via}`}>
        {act.via}
      </Pill>
    </span>
  );
}

/** The tool for a call of `kubetower mcp`; the act and its verb otherwise. */
function ActName({ act }: { act: AuditAct }): ReactNode {
  const marks = (
    <>
      {act.dryRun === true ? (
        <Pill neutral="muted" title="Sent with dryRun=All">
          dry run
        </Pill>
      ) : null}
      {act.force === true ? (
        <Pill tone="warn" title="Deleted with a grace period of zero">
          force
        </Pill>
      ) : null}
      <Operation act={act} />
    </>
  );
  if (act.act === 'mcp') {
    return (
      <>
        <span className="font-mono" title={`${act.verb} ${act.resource}`.trim()}>
          {act.tool !== undefined && act.tool !== '' ? act.tool : '—'}
        </span>
        {marks}
      </>
    );
  }
  const extra = act.extension !== undefined && act.extension !== '' ? ` (${act.extension})` : '';
  return (
    <>
      <span title={act.change !== undefined && act.change !== '' ? act.change : `${act.act}${extra}`}>
        {act.act}
        {act.verb === '' ? null : <span className="ml-1.5 text-muted">{act.verb}</span>}
      </span>
      {act.tool !== undefined && act.tool !== '' ? <span className="font-mono text-muted">{act.tool}</span> : null}
      {marks}
    </>
  );
}

/** The act a write was part of - an application's Stop or Start - and, on
 *  that act's own record, the same mark: one short id joins them. */
function Operation({ act }: { act: AuditAct }): ReactNode {
  const id = act.operation !== undefined && act.operation !== '' ? act.operation : act.act === 'app' ? act.id : '';
  if (id === '') return null;
  return (
    <span data-audit-operation={id}>
      <Pill neutral="muted" title={id}>
        {id.slice(0, 8)}
      </Pill>
    </span>
  );
}

function Decision({ decision }: { decision: string }): ReactNode {
  const tone = decision === 'allowed' ? 'ok' : decision === 'denied' ? 'bad' : 'warn';
  return (
    <span data-audit-decision={decision}>
      <Pill tone={tone}>{decision.replaceAll('_', ' ')}</Pill>
    </span>
  );
}

function Outcome({ act }: { act: AuditAct }): ReactNode {
  const reason = act.reason !== undefined && act.reason !== '' ? act.reason : undefined;
  if (act.outcome === undefined) {
    if (act.recorded === 'attempt') {
      return (
        <span data-audit-outcome="sent">
          <Pill neutral="muted" title="No outcome record: the request was sent">
            sent
          </Pill>
        </span>
      );
    }
    return (
      <span data-audit-outcome="read" className="text-muted">
        read
      </span>
    );
  }
  const tone = act.outcome === 'applied' ? 'ok' : 'bad';
  const pill = <Pill tone={tone}>{act.outcome}</Pill>;
  // Why, by tap and keyboard as well as by hover (`DetailTip`).
  return <span data-audit-outcome={act.outcome}>{reason === undefined ? pill : <DetailTip text={reason}>{pill}</DetailTip>}</span>;
}

/** What became of an act, where there is no room for a word: a dot in its
 *  tone, the decision and the outcome in its tooltip. */
function Dot({ act }: { act: AuditAct }): ReactNode {
  const outcome = act.outcome ?? (act.recorded === 'attempt' ? 'sent' : 'read');
  const tone =
    act.decision === 'denied' || act.outcome === 'failed' || act.outcome === 'refused'
      ? 'bg-bad'
      : act.decision !== 'allowed'
        ? 'bg-warn'
        : act.outcome === 'applied'
          ? 'bg-ok'
          : 'bg-muted';
  const said = `${act.decision.replaceAll('_', ' ')} · ${outcome}`;
  const reason = act.reason !== undefined && act.reason !== '' ? act.reason : undefined;
  // The decision, the outcome and why, by tap and keyboard (`DetailTip`): at
  // this width the dot is all the row draws of them.
  return (
    <span className="inline-flex items-center sm:hidden" data-audit-dot={outcome}>
      <DetailTip text={reason === undefined ? said : `${said}\n${reason}`}>
        <span aria-hidden="true" className={`m-1.5 inline-block size-2 rounded-full ${tone}`} />
        <span className="sr-only">{said}</span>
      </DetailTip>
    </span>
  );
}
