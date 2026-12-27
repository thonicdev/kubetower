import { useQueries, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { useEffect, useMemo, type ReactNode } from 'react';
import { Link, useParams } from 'react-router';

import { useExtensions, useNav, type ExtensionInfo, type Ref } from '../../api';
import { btnSecondary } from '../../components/buttons';
import { formatClock, formatInstant } from '../../components/instant';
import { Pill } from '../../components/Pill';
import type { Extension, ExtensionHomeFigure } from '../../extension';
import { Emblem } from '../../figures/Emblem';
import { Mark, SAID, rank, worst, type Level } from '../../figures/level';
import { focusRing } from '../../focus';
import { withoutContextual } from '../../shell/contextualExtras';
import { useDeclarePageFacts } from '../../shell/pageFacts';
import { useShell } from '../../shell/ShellContext';
import { ValueView } from '../../state/Result';
import { isRefused } from '../../state/StateNotice';
import { CLUSTER_PARAM, EXTRA_PARAM } from '../settings/data';

/** How long a figure is served before it is read again. */
export const HOME_STALE_MS = 5 * 60_000;

const EXTRA_PAGE = /\/x\/([^/?#]+)$/;

interface Shown {
  key: string;
  label: string;
  href: string;
  own: Extension | undefined;
}

/** The extras the menu lists on this cluster, custom ones included, each once. */
export function shownExtras(items: readonly Ref[], extensions: readonly Extension[]): Shown[] {
  return items.flatMap((item) => {
    if (item.href === undefined) return [];
    const match = EXTRA_PAGE.exec(item.href)?.[1];
    const key = match === undefined ? item.href : decodeURIComponent(match);
    return [{ key, label: item.text, href: item.href, own: extensions.find((one) => one.key === key) }];
  });
}

/**
 * The extras of a cluster, at `/c/:cluster/x`: those that are on, each under its
 * emblem with the one figure it has to say, the worst first; those that are off
 * below, each leading to its switch.
 *
 * **A figure is always one that was read.** An extra that offers none
 * (`Extension.home`) shows its emblem and its name, and one whose read failed
 * says so.
 *
 * **What it costs the cluster is bounded.** The reads are the extras' own first
 * read, one after the other and never together, none again before five minutes
 * unless asked, and no poll.
 */
export function ExtrasHome(): ReactNode {
  const { cluster = '' } = useParams<{ cluster: string }>();
  useDeclarePageFacts({ title: 'Extras' });
  const nav = useNav(cluster);
  return (
    <div className="flex flex-col gap-6 p-4" data-extras-home="">
      <ValueView query={nav} what="the extras">
        {(menu) => <Board key={cluster} cluster={cluster} items={menu.groups.find((group) => group.key === 'extra')?.items ?? []} />}
      </ValueView>
    </div>
  );
}

function Board({ cluster, items }: { cluster: string; items: readonly Ref[] }): ReactNode {
  const { extensions } = useShell();
  const client = useQueryClient();
  const on = useMemo(() => {
    const listed = withoutContextual([{ key: 'extra', label: 'Extra', items: [...items], deferred: false }], extensions)[0]?.items ?? [];
    return shownExtras(listed, extensions);
  }, [items, extensions]);
  const asked = useMemo(() => on.filter((one) => one.own?.home !== undefined), [on]);
  // Watched here and read below: a query left to start by itself starts with the others.
  const answers = useQueries({ queries: asked.map((one) => ({ ...figureQuery(one, cluster), enabled: false })) });
  useEffect(() => {
    let here = true;
    void readEach(client, asked, cluster, () => here);
    return () => {
      here = false;
    };
  }, [client, asked, cluster]);
  const reading = answers.some((a) => a.isFetching);
  const ready = answers.every((a) => a.data !== undefined || a.isError);
  const tiles = on.map((one) => ({ one, answer: answers[asked.indexOf(one)] }));
  const levelOf = (t: (typeof tiles)[number]): Level | undefined => (t.answer === undefined ? undefined : levelNow(t.answer));
  // The order waits for every figure, so that no tile moves under the pointer.
  const place = (t: (typeof tiles)[number]) => {
    const level = levelOf(t);
    return level === undefined ? 10 : rank(level);
  };
  const ordered = ready ? [...tiles].sort((a, b) => place(a) - place(b)) : tiles;
  // Never "fine": what offers no figure was not asked.
  const levels = tiles.flatMap((t) => levelOf(t) ?? []).filter((level) => level !== 'ok' && level !== 'off');
  return (
    <>
      <header className="flex flex-wrap items-center gap-3">
        <h1 className="flex items-center gap-3 text-3xl font-semibold">
          {ready && levels.length > 0 ? <Mark level={worst(levels)} size={22} label={SAID[worst(levels)]} /> : null}
          Extras
        </h1>
        <span className="text-sm text-muted tabular-nums">{on.length} on</span>
        {asked.length === 0 ? null : (
          <button type="button" className={`ml-auto ${btnSecondary}`} disabled={reading} onClick={() => void readEach(client, asked, cluster, () => true, true)}>
            {reading ? 'Reading…' : 'Read again'}
          </button>
        )}
      </header>
      {on.length === 0 ? null : (
        <ul aria-label="On" className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-4">
          {ordered.map((t) => (
            <li key={t.one.key} data-extra-home={t.one.key} data-level={levelOf(t)}>
              <Tile one={t.one} answer={t.answer} />
            </li>
          ))}
        </ul>
      )}
      <Off cluster={cluster} on={new Set(on.map((one) => one.key))} extensions={extensions} />
    </>
  );
}

const figureQuery = (one: Shown, cluster: string) => ({
  queryKey: ['extension-home', one.key, cluster] as const,
  queryFn: () => (one.own?.home as NonNullable<Extension['home']>).read(cluster),
  retry: false,
});

/** Reads the figures one after the other, whatever each answers. One read or
 *  refused in the last five minutes is left as it is, unless `anew`. */
async function readEach(client: QueryClient, asked: readonly Shown[], cluster: string, wanted: () => boolean, anew = false): Promise<void> {
  for (const one of asked) {
    if (!wanted()) return;
    const query = figureQuery(one, cluster);
    const state = client.getQueryState(query.queryKey);
    const last = Math.max(state?.dataUpdatedAt ?? 0, state?.errorUpdatedAt ?? 0);
    if (!anew && state?.fetchStatus !== 'fetching' && Date.now() - last < HOME_STALE_MS) continue;
    // Its tile says a failure.
    await client.fetchQuery({ ...query, staleTime: 0 }).catch(() => undefined);
  }
}

interface Answer {
  data: ExtensionHomeFigure | undefined;
  isError: boolean;
  error: unknown;
  dataUpdatedAt: number;
}

/** How bad an answer is now. One whose refresh failed no longer says that all is well. */
function levelNow({ data, isError }: Answer): Level | undefined {
  if (data === undefined) return isError ? 'unknown' : undefined;
  return isError && (data.level === 'ok' || data.level === 'off') ? 'unknown' : data.level;
}

function Tile({ one, answer }: { one: Shown; answer: Answer | undefined }): ReactNode {
  const data = answer?.data;
  const failed = answer?.isError === true;
  const level = answer === undefined ? undefined : levelNow(answer);
  const edge = data?.level === 'bad' ? 'border-bad/60' : data?.level === 'warn' ? 'border-warn/50' : 'border-line';
  const why = failed ? (answer.error instanceof Error ? answer.error.message : String(answer.error)) : undefined;
  return (
    <Link to={one.href} title={why} className={`flex h-full flex-col gap-2 rounded-2xl border bg-panel p-3 hover:bg-panel-2 sm:p-4 ${edge} ${focusRing}`}>
      <span className="flex h-24 items-center justify-center sm:h-28">
        <Emblem name={one.own?.emblem} of={one.key} width={124} />
      </span>
      {answer === undefined ? (
        <span className="text-sm font-semibold wrap-anywhere">{one.label}</span>
      ) : (
        <>
          <span className="text-sm wrap-anywhere text-muted">{one.label}</span>
          <span className="mt-auto flex flex-wrap items-baseline gap-x-2" data-figure={data === undefined ? (failed ? 'failed' : 'reading') : 'read'}>
            {data !== undefined && data.figure === undefined ? (
              <span className="flex items-center gap-2 text-sm text-muted">
                <Mark level="unknown" size={16} />
                Partly read
              </span>
            ) : data !== undefined && level !== undefined ? (
              <>
                <span className="flex items-center gap-2 text-2xl font-semibold tabular-nums">
                  {/* The mark of what is off is a pause: the label says "paused" where it is one. */}
                  {level === 'off' ? null : <Mark level={level} size={16} label={SAID[level]} />}
                  {data.figure}
                </span>
                <span className="text-sm wrap-anywhere">{data.label}</span>
              </>
            ) : failed ? (
              <span className="flex items-center gap-2 text-sm text-muted">
                <Mark level="unknown" size={16} />
                {isRefused(answer.error) ? 'Refused' : 'Not read'}
              </span>
            ) : (
              <span className="text-2xl font-semibold text-muted">…</span>
            )}
          </span>
          {data !== undefined && ((data.partial === true && data.figure !== undefined) || data.within !== undefined || failed) ? (
            <span className="flex flex-wrap gap-1">
              {data.within === undefined ? null : <Pill neutral="muted">{data.within}</Pill>}
              {data.partial === true && data.figure !== undefined ? <Pill neutral="muted">Partly read</Pill> : null}
              {failed ? <Pill tone="warn">Old: read at {when(answer.dataUpdatedAt)}</Pill> : null}
            </span>
          ) : null}
        </>
      )}
    </Link>
  );
}

function when(ms: number): string {
  const read = new Date(ms);
  return read.toDateString() === new Date().toDateString() ? formatClock(read) : formatInstant(read);
}

/** Those that are off or cannot open here, each leading to its switch in Settings. */
function Off({ cluster, on, extensions }: { cluster: string; on: ReadonlySet<string>; extensions: readonly Extension[] }): ReactNode {
  const listing = useExtensions(cluster).data;
  const items: readonly ExtensionInfo[] = listing?.state === 'ok' ? listing.items : [];
  // An extra with no entry of its own in the menu is on, and has no page to lead to.
  const off = items.filter((item) => !on.has(item.key) && (!item.enabled || item.unavailable !== undefined)).sort((a, b) => a.label.localeCompare(b.label));
  if (off.length === 0) return null;
  return (
    <ul aria-label="Off" className="flex flex-wrap gap-2">
      {off.map((item) => (
        <li key={item.key} data-extra-off={item.key}>
          <Link
            to={`/settings/extra?${new URLSearchParams({ [CLUSTER_PARAM]: cluster, [EXTRA_PARAM]: item.key }).toString()}`}
            title={item.enabled ? item.unavailable?.reason : undefined}
            className={`flex items-center gap-3 rounded-xl border border-dashed border-line py-2 pr-4 pl-3 hover:bg-panel ${focusRing}`}
          >
            <Emblem name={extensions.find((one) => one.key === item.key)?.emblem} of={item.key} state={item.enabled ? 'unusable' : 'off'} width={56} />
            <span className="text-sm">
              {item.label}
              <span className="block text-xs text-muted">{item.enabled ? 'Unavailable' : 'Off'}</span>
            </span>
          </Link>
        </li>
      ))}
    </ul>
  );
}
