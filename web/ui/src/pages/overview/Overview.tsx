import type { ReactNode } from 'react';
import { Link, useParams } from 'react-router';

import { ApiError, isFailedState, type ListResult, type Ref, type ValueResult } from '../../api';
import { ClusterName } from '../../components/ClusterName';
import { focusRingInside } from '../../focus';
import { DISCONNECTED, isDisconnected } from '../../shell/clusterState';
import { DOWN, useClusterVerdict } from '../../shell/downCluster';
import { useKindsOnPage } from '../../shell/KindsToggle';
import { useDeclarePageFacts } from '../../shell/pageFacts';
import { NoMetrics } from '../../state/NoMetrics';
import { StateNotice } from '../../state/StateNotice';
import { ValueView } from '../../state/Result';
import {
  refusedPage,
  spoilt,
  useOverview,
  type AlertEntry,
  type CapacityCell,
  type CountEntry,
  type EventEntry,
  type OverviewPage,
  type RestartEntry,
  type TopBoard,
  type TroubleEntry,
} from './data';
import { InitMark, LINE_CELL, LINE_ROW, PanelTable, PhaseBar, STACK_TIMES, ToneDot, unchartable } from './Bits';
import { ClusterDown } from './ClusterDown';
import { ReadingText } from './Reading';
import { CapacityTile, HeadState, Spark, TILE } from './Tiles';
import { Paged } from './Paged';
import { ExtraTiles } from './ExtraTiles';
import { FavouriteExtras } from './FavouriteExtras';
import { Panel, PanelList, PanelMark, PANEL_FRAME } from './Panel';
import { PanelValue } from './PanelValue';
import { RefLink } from './RefLink';
import { cleanMessage } from '../../components/FoldedMessage';
import { bodyCell } from '../../components/tableLook';
import { formatInstant } from '../../components/instant';

/**
 * The cluster dashboard, at `/c/:cluster`.
 *
 * ## The panels
 *
 * The page carries the cluster's name with its node alerts, its capacity and its
 * history, then the workloads, then what is wrong, then the events, then what
 * could not be read.
 * A dashboard of descriptions alone is a page that is never wrong and never
 * useful, so it also carries the things to act on: node alerts, workloads in
 * trouble, restarting containers, the phase breakdown and the history.
 *
 * **There is no per-node table.** A table with one row per node would repeat the
 * Nodes page, which the head's pill leads to; the node alerts in the head are
 * what keeps a sick machine impossible to miss here.
 *
 * ## One request, nine answers
 *
 * The page is a value envelope and each panel is an envelope of its own. **A
 * panel that failed is drawn, in its place, with the server's own sentence, and
 * the other eight are drawn beside it** - the property `api/openapi.yaml`
 * composed the envelope for, and the one that is lost the moment somebody
 * renders from `data.counts.items` directly. `data.ts` narrows all nine before
 * the page sees any of them.
 *
 * ## What it deliberately does not do
 *
 * **It draws no all-well badge for the cluster.** `allWell` is the server's
 * judgment over both halves of the page; a client computing it from whichever
 * panels it happened to receive would raise it on a page with two panels
 * missing. The pill in the head speaks of the workloads alone.
 *
 * **A metrics source with nothing to say draws nothing.** No Prometheus, or one
 * holding no series either history line can be charted from, is no *Over time*
 * section; an empty or absent leaderboard is no *Most used* panel. A read that
 * failed stays drawn, short: empty and failed remain different answers, and
 * different does not mean louder.
 *
 * **Its sparklines do not open.** `getMetricsPanel` requires `kind` and `name`,
 * so there is no way to re-ask for a cluster's own series at a wider window; the
 * server therefore sends `zoomable: false` and this page honors it rather than
 * offering an overlay that would open onto nothing.
 *
 * ## An unreachable cluster is one warning and a Refresh
 *
 * Where the probe's verdict on this cluster is `unreachable`
 * (`shell/downCluster.ts`), however old, the page reads nothing - no overview, no
 * menu - and is `ClusterDown`: the connection problem in the server's words and
 * a Refresh that re-probes this cluster. A verdict older than thirty seconds is
 * re-probed once on arrival, with the warning already drawn. A cluster the list
 * still calls up whose overview read is refused as `unreachable` is drawn the
 * same way, rather than as a notice, a pointer and eleven panels each repeating
 * it. Every other refusal - `forbidden` among them - draws the notice and the
 * panels, each in the refusal's own state.
 */
export function Overview(): ReactNode {
  const { cluster } = useParams<{ cluster: string }>();
  const { settled, down, fresh } = useClusterVerdict(cluster);
  const overview = useOverview(cluster, settled && down === undefined);
  const kindsOnPage = useKindsOnPage();
  // The tab title and the breadcrumb's last segment. A page that declares
  // nothing leaves the window titled "KubeTower" alone, which is a taskbar of
  // identical entries.
  //
  // **Not "Cluster" on a cluster drawn as down**: the page there is the warning
  // and nothing of the dashboard, and a tab and a breadcrumb reading Cluster
  // over it would suggest a view of a cluster that cannot be read.
  const answer = overview.data;
  const refusedDown =
    answer !== undefined && answer.state === DOWN && cluster !== undefined;
  // And "Disconnected" on one the operator disconnected: nothing was tried.
  const off = (down !== undefined && isDisconnected(down)) || (refusedDown && answer.reason?.code === DISCONNECTED);
  useDeclarePageFacts({ title: off ? 'Disconnected' : down !== undefined || refusedDown ? 'Unreachable' : 'Cluster' });

  // A context in the URL that this console does not serve.
  //
  // The API answers 404 with a problem object, and a problem object is not an
  // envelope - `ValueView` would draw it as "The request failed (404)", which
  // is true and useless. "There is no such cluster" is a different sentence
  // from "the cluster did not answer", and that difference is what this product
  // is organized around, so it is said here rather than left to the generic arm.
  if (overview.error instanceof ApiError && overview.error.status === 404) {
    return (
      <div className="p-4">
        <StateNotice
          state="absent"
          reason={{
            code: 'no_such_kind',
            message: 'This console is not configured for that context.',
            scope: cluster === undefined ? {} : { cluster },
          }}
        />
      </div>
    );
  }

  // The cluster's own refusal - the outer envelope on its failure arm, which is
  // what the server answers when the node list, the page's proof that the
  // cluster answers at all, could not be read.
  const refused =
    answer !== undefined && answer.state !== 'ok' && isFailedState(answer.state)
      ? { state: answer.state, reason: answer.reason }
      : undefined;

  if (down !== undefined) {
    // However old the verdict: an old one is checked by the probe, once, while
    // the warning is already on screen (`check`), never by a loading dashboard.
    return (
      <div className="p-4">
        <ClusterDown key={down.name} cluster={down.name} state={down.state} reason={down.reason} remedy={down.remedy} check={!fresh} />
      </div>
    );
  }
  // Only `unreachable` collapses. A `forbidden` overview is this person's
  // permissions, which a Refresh that re-probes connectivity cannot change, so
  // it keeps the permission notice below.
  if (cluster !== undefined && refused !== undefined && refused.state === DOWN) {
    return (
      <div className="p-4">
        <ClusterDown key={cluster} cluster={cluster} state={refused.state} reason={refused.reason} />
      </div>
    );
  }

  return (
    // Room under the last line for the Kinds button, which floats at the foot
    // of the window where there is no rail: scrolled to its end, the page has
    // nothing under it.
    <div className={`flex flex-col gap-4 p-4 ${kindsOnPage ? 'pb-16' : ''}`}>
      {/*
        **The refusal is the first thing on the page.** `ValueView` draws the
        notice on a failed envelope and the dashboard on an answered one, and it
        comes before everything else in both cases, so the first thing read on a
        cluster that refuses is the refusal. The heading is not lost - it is
        `ClusterHead`'s, drawn below, on the page composed from the refusal.
      */}
      <ValueView query={overview} what="the dashboard">
        {(page) => <Dashboard key={cluster} page={page} cluster={cluster} onRetry={() => void overview.refetch()} />}
      </ValueView>

      {refused === undefined ? null : (
        <>
          <RefusalNote />
          {/*
            And the panels, each in the refusal's own state, rather than a
            blank. `refusedPage` says why. No retry on them: the notice above
            already offers the one retry there is, and nine buttons that all
            re-read the same page are nine copies of one control.
          */}
          <Dashboard
            key={cluster}
            page={refusedPage(cluster ?? 'Cluster', refused.state, refused.reason)}
            onRetry={undefined}
            refusal
          />
        </>
      )}
    </div>
  );
}

/**
 * The line under the cluster's own refusal.
 *
 * What lands in the notice above is the API server's own words - `Unauthorized`,
 * `certificate signed by unknown authority`, `no such host` - and on their own
 * they leave someone who signed in successfully with nothing to do next. This
 * says whose refusal it is: the cluster's, not the console's sign-in.
 *
 * It carries no link: the sentence is complete without one.
 */
function RefusalNote(): ReactNode {
  return (
    <p className="text-xs text-muted">
      This is the cluster&apos;s own refusal and not KubeTower&apos;s front door: signing in here
      grants the console, never a cluster.
    </p>
  );
}

/** A way to re-read the page, or none: the dashboard composed from a refusal
 *  offers its one retry in the notice above it. */
type Retry = (() => void) | undefined;

/** `cluster` is set on the page the cluster answered, never on the one
 *  composed from its refusal: the extensions' tiles read the cluster too. */
/**
 * `refusal`: the page is composed from the cluster's own refusal, so a metrics
 * panel says that refusal in its notice rather than *No metrics available*,
 * which would blame the metrics backend for the cluster's answer.
 */
function Dashboard({
  page,
  cluster,
  onRetry,
  refusal = false,
}: {
  page: OverviewPage;
  cluster?: string | undefined;
  onRetry: Retry;
  refusal?: boolean;
}): ReactNode {
  return (
    <div className="@container flex flex-col gap-3 md:gap-3.5">
      <ClusterHead page={page} onRetry={onRetry} refusal={refusal} />
      {cluster === undefined ? null : <FavouriteExtras cluster={cluster} />}
      <AccessNote page={page} />
      <Workloads page={page} onRetry={onRetry} />
      {cluster === undefined ? null : <ExtraTiles cluster={cluster} />}
      <Attention page={page} onRetry={onRetry} />
      <Leaderboards page={page} onRetry={onRetry} refusal={refusal} />
      <Warnings page={page} onRetry={onRetry} />
      <NotShown page={page} />
    </div>
  );
}

/* -------------------------------------------------------------------------- */
/* 1. The cluster head: the badges, the alerts, the capacity, the charts       */
/* -------------------------------------------------------------------------- */

function ClusterHead({ page, onRetry, refusal }: { page: OverviewPage; onRetry: Retry; refusal: boolean }): ReactNode {
  // The version comes from the discovery call and the capacity from the pod
  // list: either can fail while the other answers.
  const versionFailed = spoilt(page, 'version');
  const capacityFailed = spoilt(page, 'capacity');
  const alerts = page.alerts?.state === 'ok' ? page.alerts.items : [];
  const history = page.history?.state === 'ok' ? page.history.data : undefined;
  const lines = (history?.series ?? []).filter((series) => !unchartable(series));
  const lineOf = (cell: CapacityCell) => lines.find((series) => series.key.startsWith(cell.label.toLowerCase()));
  const cells = page.capacity?.state === 'ok' ? page.capacity.items : [];
  // A line whose tile was not drawn is still an answer.
  const loose = lines.filter((series) => !cells.some((cell) => lineOf(cell) === series));

  return (
    <>
      <header className="flex flex-wrap items-center gap-x-3.5 gap-y-1.5">
        {/* One line, cut in the middle where the row has no room: an EKS ARN is
            80-odd characters. */}
        <h1 className="flex min-w-0 max-w-full text-xl font-semibold">
          <ClusterName name={page.cluster} />
        </h1>
        {page.nodesSummary === undefined ? null : (
          <HeadState tone={page.nodesTone}>
            <RefLink reference={page.nodesSummary} />
          </HeadState>
        )}
        {alerts.map((alert, index) => (
          <Alert key={`${alert.subject.text}:${String(index)}`} alert={alert} />
        ))}
        {/* About the workloads and pods alone, and only from a whole read of
            them: the nodes have their own words. */}
        {nothingInTrouble(page) ? <HeadState tone="ok">No workload in trouble</HeadState> : null}
        {/* "unknown" is not the same answer as "the call failed": the mark is the
            second. */}
        <span className="ml-auto flex items-baseline gap-2 text-xs text-muted">
          <span>{page.version === undefined ? 'Kubernetes version unknown' : `Kubernetes ${page.version}`}</span>
          <PanelMark spoilt={versionFailed} />
        </span>
      </header>
      <AlertsRefused page={page} onRetry={onRetry} />

      <section className="flex flex-col gap-3">
        <div className={capacityFailed.length === 0 ? 'sr-only' : 'flex items-baseline gap-2'}>
          <h2 className="text-sm font-semibold">Capacity</h2>
          <PanelMark spoilt={capacityFailed} />
        </div>
        <PanelList
          result={page.capacity}
          what="capacity"
          onRetry={onRetry}
          spoilt={capacityFailed.length > 0}
          empty={<StateNotice state="empty" />}
        >
          {(all) => (
            <ul className="grid gap-3 @3xl:grid-cols-3">
              {all.map((cell, index) => (
                <li key={`${cell.label}:${String(index)}`} className="min-w-0">
                  <CapacityTile cell={cell} series={lineOf(cell)} panel={history} />
                </li>
              ))}
            </ul>
          )}
        </PanelList>
        {loose.length === 0 ? null : (
          <ul className="grid gap-3 @3xl:grid-cols-3">
            {loose.map((series) => (
              <li key={series.key} className={TILE}>
                <span className="text-sm font-semibold">{series.label}</span>
                <span />
                <Spark series={series} caption={history?.caption} />
              </li>
            ))}
          </ul>
        )}
        <HistoryRefused page={page} onRetry={onRetry} refusal={refusal} />
      </section>
    </>
  );
}

/** Whether the workloads and the pods were all read and none is in trouble. A
 *  spoilt or a failed read is not that: `Trouble` draws those. Nor is a read the
 *  person's access narrowed, which answers empty and says so in `accessNote`
 *  alone. */
function nothingInTrouble(page: OverviewPage): boolean {
  return page.trouble?.state === 'empty' && spoilt(page, 'trouble').length === 0 && page.accessNote === undefined;
}

/**
 * The history's own failure, in one line under the tiles.
 *
 * The lines themselves are in the tiles. **Nothing is drawn where there is
 * nothing to chart from**: no metrics source, or one that keeps no series. A
 * failed read is not an absence, and keeps its words.
 */
function HistoryRefused({ page, onRetry, refusal }: { page: OverviewPage; onRetry: Retry; refusal: boolean }): ReactNode {
  const history = page.history;
  if (history?.state === 'ok' || refusedWithCapacity(page, history)) return null;
  if (history?.state === 'absent' && history.reason.code === 'not_installed') return null;
  return !refusal && history !== undefined && history.state !== 'pending' ? (
    <NoMetrics state={history.state} reason={history.reason} onRetry={onRetry} />
  ) : (
    <PanelValue result={history} what="the cluster's history" onRetry={onRetry}>
      {() => null}
    </PanelValue>
  );
}

/**
 * Whether a panel of the cluster head failed with the capacity's own failure.
 *
 * The capacity, the node alerts and the history are all read from the
 * machines, and a person who may not list nodes is refused all three with one
 * sentence, scoped to the node list. It is said once, on the capacity; the
 * other two draw nothing rather than repeating it. A failure of their own - a
 * different state or a different sentence - is still drawn where it happened,
 * and so is the page composed from a refusal of the whole dashboard, whose
 * failure is not the node list's.
 */
function refusedWithCapacity(
  page: OverviewPage,
  result: ListResult<unknown> | ValueResult<unknown> | undefined,
): boolean {
  const capacity = page.capacity;
  if (capacity === undefined || capacity.state === 'ok' || capacity.state === 'empty') return false;
  if (result === undefined || result.state === 'ok' || result.state === 'empty') return false;
  if (!isFailedState(capacity.state) || capacity.reason.scope?.resource !== 'nodes') return false;
  return (
    result.state === capacity.state &&
    result.reason.code === capacity.reason.code &&
    result.reason.message === capacity.reason.message
  );
}

/**
 * The node alerts that could not be read. The alerts themselves are in the
 * page's first line; a quiet cluster draws none. "We could not look at the
 * machines" and "the machines are fine" stay two different pages.
 */
function AlertsRefused({ page, onRetry }: { page: OverviewPage; onRetry: Retry }): ReactNode {
  const alerts = page.alerts;
  if (alerts === undefined || alerts.state === 'empty' || alerts.state === 'ok') return null;
  if (refusedWithCapacity(page, alerts)) return null;
  return (
    <PanelList result={alerts} what="the node alerts" onRetry={onRetry}>
      {() => null}
    </PanelList>
  );
}

/** One machine in trouble, and the way to it: its page says the rest. */
function Alert({ alert }: { alert: AlertEntry }): ReactNode {
  return (
    <HeadState tone={alert.tone}>
      <RefLink reference={alert.subject} /> <span title={alert.detail}>{alert.summary}</span>
    </HeadState>
  );
}

/* -------------------------------------------------------------------------- */
/* 2. Workloads: the phase bar and the kind tiles                              */
/* -------------------------------------------------------------------------- */

function Workloads({ page, onRetry }: { page: OverviewPage; onRetry: Retry }): ReactNode {
  // A kind whose list call failed is left out rather than counted as zero,
  // which leaves five kinds looking like the whole inventory. The mark says so.
  const failed = spoilt(page, 'counts');
  const heading = (
    <span className="flex items-baseline gap-2">
      <h2 className="text-sm font-semibold">Workloads</h2>
      {page.workloadsSummary === undefined ? null : (
        <span className="text-sm">
          <RefLink reference={page.workloadsSummary} />
        </span>
      )}
      <PanelMark spoilt={failed} />
    </span>
  );
  return (
    <section data-incomplete={failed.length > 0 ? '' : undefined} className={`${PANEL_FRAME} overflow-hidden`}>
      <div className="flex flex-col gap-2 px-3 py-2.5">
        {page.phases?.state === 'ok' ? (
          <PhaseBar phases={page.phases.items} heading={heading} />
        ) : (
          <>
            {heading}
            <PanelList result={page.phases} what="the pod phases" onRetry={onRetry} empty={<StateNotice state="empty" />}>
              {() => null}
            </PanelList>
          </>
        )}
      </div>
      {page.counts?.state === 'ok' ? (
        // Each cell draws its rule at its left and top, one pixel out of the
        // strip: whatever the number of kinds, no cell ends on a stray rule.
        <ul className="grid grid-cols-2 border-t border-line md:grid-cols-3 @3xl:grid-cols-6">
          {page.counts.items.map((kind, index) => (
            <li key={`${kind.kind}:${String(index)}`} className="-mt-px -ml-px min-w-0 border-t border-l border-line">
              <KindCell entry={kind} />
            </li>
          ))}
        </ul>
      ) : (
        <div className="border-t border-line p-3">
          <PanelList
            result={page.counts}
            what="the workload kinds"
            onRetry={onRetry}
            spoilt={failed.length > 0}
            empty={<StateNotice state="empty" />}
          >
            {() => null}
          </PanelList>
        </div>
      )}
    </section>
  );
}

/** One kind: how many there are, and what is wrong with some of them. A kind
 *  with no notion of health has its count alone. */
function KindCell({ entry }: { entry: CountEntry }): ReactNode {
  const href = entry.ref?.href;
  const label = <span className="truncate">{entry.label}</span>;
  return (
    <div data-kind={entry.kind} className="relative min-h-12 px-3 py-1.5">
      <p className="flex items-baseline justify-between gap-1.5 text-sm">
        {href === undefined || !href.startsWith('/') ? (
          label
        ) : (
          // The whole cell answers the pointer.
          <Link to={href} title={entry.ref?.hint} className={`flex min-w-0 text-accent underline-offset-2 after:absolute after:inset-0 hover:underline ${focusRingInside}`}>
            {label}
          </Link>
        )}
        <span className="font-semibold tabular-nums">{entry.count}</span>
      </p>
      {entry.note === undefined ? null : (
        <p className="flex items-center gap-1.5 text-xs">
          <ToneDot tone={entry.tone} small />
          <span className="truncate">{entry.note}</span>
        </p>
      )}
    </div>
  );
}

const TONE_TEXT: Readonly<Record<string, string>> = {
  ok: 'text-ok',
  warn: 'text-warn',
  bad: 'text-bad',
  muted: 'text-muted',
  normal: 'text-fg',
};

function toneText(tone: string | undefined): string {
  return TONE_TEXT[tone ?? 'normal'] ?? 'text-fg';
}

/* -------------------------------------------------------------------------- */
/* 3. Not in the state it should be in                                         */
/* -------------------------------------------------------------------------- */

/** What is wrong and what keeps restarting, side by side where there is room,
 *  one across the page where the other has nothing. */
function Attention({ page, onRetry }: { page: OverviewPage; onRetry: Retry }): ReactNode {
  const drawn = (['trouble', 'restarting'] as const).filter((member) => {
    const list = page[member];
    return list !== undefined && (list.state !== 'empty' || spoilt(page, member).length > 0);
  });
  if (drawn.length === 0) return null;
  return (
    <div className={`grid items-start gap-3 md:gap-3.5 ${drawn.length === 2 ? '@4xl:grid-cols-2' : ''}`}>
      <Trouble page={page} onRetry={onRetry} />
      <Restarting page={page} onRetry={onRetry} />
    </div>
  );
}

/** Rows one of the two attention lists shows at once: the worst first, and the
 *  rest a page away. */
const ATTENTION_ROWS = 10;

/**
 * How many rows an attention list holds, beside its title: `40`, or `≥ 40` where
 * a read behind it failed or the person's access narrowed it. Nothing where
 * there is no row: the panel then says what it is itself.
 */
function totalOf(page: OverviewPage, member: 'trouble' | 'restarting'): string | undefined {
  const list = page[member];
  if (list?.state !== 'ok') return undefined;
  const total = Math.max(list.items.length, (member === 'restarting' ? page.restartingTotal : undefined) ?? 0);
  const whole = spoilt(page, member).length === 0 && page.accessNote === undefined;
  return whole ? String(total) : `≥ ${String(total)}`;
}

/**
 * **The panel the dashboard exists for.**
 *
 * A dashboard reporting 430 pods and a full capacity bar while eight Deployments
 * are unavailable is a reassuring page about a broken cluster. Nothing is drawn
 * on the `empty` arm; a failure is.
 *
 * **Since** is the fifth column: *What* is a sentence about the present, and
 * nothing else on the row says how long it has been so - the first thing a reader
 * needs to tell a Deployment mid-rollout from one broken since Tuesday. The rows
 * arrive worst first and, within a tone, oldest first; the server sorts, this
 * page draws.
 */
function Trouble({ page, onRetry }: { page: OverviewPage; onRetry: Retry }): ReactNode {
  const failed = spoilt(page, 'trouble');

  // **Empty hides this panel, and a spoilt one may not be hidden.** A page with
  // nothing in trouble should not carry an empty panel saying so; a page whose
  // Deployment list failed has no idea whether anything is in trouble, and
  // removing the panel altogether states the reassuring half of that out loud.
  // Here the false reading would be the absence of a panel.
  if (page.trouble === undefined) return null;
  if (page.trouble.state === 'empty' && failed.length === 0) return null;

  return (
    <Panel title="Not in the state it should be in" note={totalOf(page, 'trouble')} spoilt={failed} flush={page.trouble.state === 'ok'}>
      <PanelList
        result={page.trouble}
        what="what is not in the state it should be in"
        onRetry={onRetry}
        spoilt={failed.length > 0}
      >
        {(all) => (
          <Paged items={all} size={ATTENTION_ROWS} what="Workloads not in the state they declare">
            {(rows) => (
          <PanelTable
            label="Workloads not in the state they declare"
            stacks
            pad={PAD}
            head={[
              { key: 'kind', text: 'Kind' },
              { key: 'namespace', text: 'Namespace', className: PHONE_ONLY },
              { key: 'name', text: 'Name' },
              { key: 'what', text: 'What' },
              { key: 'since', text: 'Since' },
            ]}
          >
            {rows.map((row, index) => (
              <TroubleRow key={`${row.object.text}:${String(index)}`} row={row} />
            ))}
          </PanelTable>
            )}
          </Paged>
        )}
      </PanelList>
    </Panel>
  );
}

/** The horizontal padding of every cell of the page's lists. */
const PAD = 'px-1.5 md:first:pl-3 md:last:pr-3';

/** On a phone the namespace is a line of its own, a link; from `md` up it is
 *  the gray words after the name. */
const PHONE_ONLY = 'md:hidden';
/** Said where the list is wide: beside another list it is in the tooltip. */
const WIDE = 'md:hidden md:@2xl:table-cell';

/** A name, then its namespace in gray. Where both are too long each gives way in
 *  proportion: a namespace cut to a letter tells no two objects apart. */
function Named({ reference, scope, title, mark }: { reference: Ref; scope: Ref | undefined; title: string; mark?: ReactNode }): ReactNode {
  return (
    <span className="flex min-w-0 items-baseline gap-1.5">
      <span className="min-w-0">
        <RefLink reference={reference} title={title} fill />
      </span>
      {mark}
      {scope === undefined ? null : <span className="min-w-0 truncate text-xs text-muted max-md:hidden">{scope.text}</span>}
    </span>
  );
}

function nameTitle(scope: { text: string } | undefined, name: string, kind?: string): string {
  const whole = scope === undefined ? name : `${scope.text}/${name}`;
  return kind === undefined ? whole : `${kind} ${whole}`;
}

function TroubleRow({ row }: { row: TroubleEntry }): ReactNode {
  return (
    <tr className={`${LINE_ROW} max-md:grid-cols-[auto_auto_minmax(0,1fr)_auto]`}>
      <td className={`${LINE_CELL} ${bodyCell(false, PAD)}`}>
        <span className="flex items-center">
          <ToneDot tone={row.tone} />
          <span className="sr-only">{row.kind?.text ?? '—'}</span>
        </span>
      </td>
      <td className={`${PHONE_ONLY} ${LINE_CELL} max-md:col-start-2 max-md:row-start-2 max-md:text-xs ${bodyCell(false, PAD)}`}>
        {row.scope === undefined ? (
          '—'
        ) : (
          <span className="block max-w-36 max-md:max-w-24">
            <RefLink reference={row.scope} fill />
          </span>
        )}
      </td>
      <td className={`${LINE_CELL} max-md:col-span-2 max-md:col-start-2 max-md:row-start-1 ${bodyCell(false, PAD)}`}>
        <span className="block md:w-52 md:@2xl:w-72 md:@5xl:w-96">
          <Named reference={row.object} scope={row.scope} title={nameTitle(row.scope, row.object.text, row.kind?.text)} />
        </span>
      </td>
      {/* What takes what the other columns leave, on one line. The object's page
          says it whole. */}
      <td className={`w-full max-w-0 max-md:col-span-2 max-md:col-start-3 max-md:row-start-2 max-md:max-w-none max-md:text-xs ${LINE_CELL} ${bodyCell(false, PAD)}`}>
        <span className="block truncate" title={row.detail}>
          {row.detail}
        </span>
      </td>
      {/* The server's own age, and the instant on hover. A kind that keeps no
          record of it draws the dash and says why: never "0s". */}
      <td
        className={`${LINE_CELL} text-right max-md:col-start-4 max-md:row-start-1 ${bodyCell(false, PAD)} whitespace-nowrap text-muted tabular-nums`}
        title={
          row.since === undefined
            ? 'this kind keeps no record of when it left the state it declares'
            : formatInstant(row.since, { year: true, seconds: true })
        }
      >
        {row.age ?? '—'}
      </td>
    </tr>
  );
}

/* -------------------------------------------------------------------------- */
/* 4. Restarting                                                               */
/* -------------------------------------------------------------------------- */

/**
 * The cheapest early signal there is, and one invisible in a phase breakdown: a
 * CrashLoopBackOff pod counts as Running.
 *
 * The pod name opens the pod.
 */
function Restarting({ page, onRetry }: { page: OverviewPage; onRetry: Retry }): ReactNode {
  const failed = spoilt(page, 'restarting');
  if (page.restarting === undefined) return null;
  if (page.restarting.state === 'empty' && failed.length === 0) return null;

  return (
    <Panel title="Restarting" note={totalOf(page, 'restarting')} spoilt={failed} flush={page.restarting.state === 'ok'}>
      <PanelList result={page.restarting} what="the restarting containers" onRetry={onRetry} spoilt={failed.length > 0}>
        {(all) => (
          <Paged items={all} total={page.restartingTotal} size={ATTENTION_ROWS} what="Containers that keep exiting">
            {(rows) => (
          <PanelTable
            label="Containers that keep exiting"
            stacks
            pad={PAD}
            head={[
              { key: 'namespace', text: 'Namespace', className: PHONE_ONLY },
              { key: 'pod', text: 'Pod' },
              { key: 'container', text: 'Container', className: WIDE },
              { key: 'restarts', text: 'Restarts', numeric: true },
              { key: 'exit', text: 'Last exit' },
              { key: 'when', text: 'When' },
            ]}
          >
            {rows.map((row, index) => (
              <RestartRow key={`${row.object.text}:${row.container}:${String(index)}`} row={row} />
            ))}
          </PanelTable>
            )}
          </Paged>
        )}
      </PanelList>
    </Panel>
  );
}

/**
 * One row. An init container that crashes is marked beside its pod: its logs
 * are in a different place. The mark is toneless, since being an init container
 * is not a fault; the count is what is graded.
 */
function RestartRow({ row }: { row: RestartEntry }): ReactNode {
  return (
    <tr className={`${LINE_ROW} max-md:grid-cols-[minmax(0,max-content)_minmax(0,max-content)_minmax(--spacing(17),1fr)_max-content]`} data-init={row.init ? 'true' : 'false'}>
      <td className={`${PHONE_ONLY} ${LINE_CELL} max-md:col-start-1 max-md:row-start-2 max-md:text-xs ${bodyCell(false, PAD)}`}>
        {row.scope === undefined ? (
          '—'
        ) : (
          <span className="block max-w-36 max-md:max-w-24">
            <RefLink reference={row.scope} fill />
          </span>
        )}
      </td>
      <td className={`w-full max-w-0 md:pl-3 max-md:col-span-3 max-md:col-start-1 max-md:row-start-1 max-md:max-w-none ${LINE_CELL} ${bodyCell(false, PAD)}`}>
        <Named reference={row.object} scope={row.scope} title={`${nameTitle(row.scope, row.object.text)}, ${row.container}`} mark={row.init ? <InitMark /> : undefined} />
      </td>
      <td className={`${WIDE} ${LINE_CELL} max-md:col-start-2 max-md:row-start-2 max-md:text-xs ${bodyCell(false, PAD)}`}>
        <span className="block max-w-40 truncate max-md:max-w-20" title={row.container}>
          {row.container}
        </span>
      </td>
      <td className={`${LINE_CELL} max-md:col-start-4 max-md:row-start-1 ${bodyCell(false, PAD)} text-right`}>
        <span data-tone={row.tone} className={`font-semibold tabular-nums ${toneText(row.tone)} ${STACK_TIMES}`}>
          {row.restarts}
        </span>
      </td>
      <td className={`${LINE_CELL} max-md:col-start-3 max-md:row-start-2 max-md:text-right max-md:text-xs ${bodyCell(false, PAD)}`}>
        <span className="block truncate md:w-24 md:@2xl:w-36" title={row.reason}>
          {row.reason ?? '—'}
        </span>
      </td>
      {/* The server's own age, and the instant on hover; an exit the kubelet no
          longer holds says so rather than leaving a dash to be guessed at. */}
      <td
        className={`${LINE_CELL} text-right max-md:col-start-4 max-md:row-start-2 max-md:text-xs ${bodyCell(false, PAD)} whitespace-nowrap text-muted tabular-nums`}
        title={
          row.lastExitAt === undefined
            ? 'the kubelet no longer holds this container’s last exit'
            : formatInstant(row.lastExitAt, { year: true, seconds: true })
        }
      >
        {row.age ?? '—'}
      </td>
    </tr>
  );
}

/* -------------------------------------------------------------------------- */
/* 5. The leaderboards                                                         */
/* -------------------------------------------------------------------------- */

/**
 * *Most used*, or no panel at all.
 *
 * An empty leaderboard would otherwise draw *"Nothing here - The metrics source
 * answered and produced no leaderboard. This is not a claim that nothing is
 * using anything."*, which is filler on a cluster with no usable series. So an
 * `empty` leaderboard, an `absent` one (no metrics source on this cluster: the
 * server sends `absent` only with `not_installed`), and an `ok` one whose boards
 * all came with no rows draw nothing - and so does a board with no rows beside
 * one that has some, rather than *"This board was produced and has no rows."*,
 * the same filler one level down. A source that
 * did not answer (`unreachable`) draws nothing either: no metrics reads as no
 * block. `unreadable` and `forbidden` keep the panel, with the one quiet
 * *No metrics available* line and the reason on hover (#127): the source
 * answered and was refused or garbled, which is a fault to
 * fix, not an absence. A leaderboard missing from the payload keeps
 * `PanelMissing`, which is a fault in this product and not a quiet cluster.
 */
function Leaderboards({ page, onRetry, refusal }: { page: OverviewPage; onRetry: Retry; refusal: boolean }): ReactNode {
  const top = page.top;
  if (top?.state === 'empty') return null;
  // No metrics: no metrics backend (`absent`, which the server sends
  // only with `not_installed`) or one that did not answer (`unreachable`) - the
  // block is left out rather than drawn as a message.
  if (top?.state === 'absent' || top?.state === 'unreachable') return null;
  if (top?.state === 'ok' && top.items.every((board) => board.entries.length === 0)) return null;

  if (top?.state !== 'ok') {
    return (
      <Panel title="Most used">
        {!refusal && top !== undefined && top.state !== 'pending' ? (
          <NoMetrics state={top.state} reason={top.reason} onRetry={onRetry} />
        ) : (
          <PanelList result={top} what="the leaderboards" onRetry={onRetry}>
            {() => null}
          </PanelList>
        )}
      </Panel>
    );
  }
  const boards = top.items.filter((board) => board.entries.length > 0);
  return (
    <section className={`${PANEL_FRAME} grid ${boards.length > 1 ? 'md:grid-cols-2' : ''}`}>
      {boards.map((board, index) => (
        <Board key={`${board.label}:${String(index)}`} board={board} />
      ))}
    </section>
  );
}

/** Pods a board names: the first ones, the list being a page away. */
const BOARD_ROWS = 3;

function boardTitle(label: string): string {
  if (/\bcpu\b/i.test(label)) return 'Most CPU';
  if (/\bmemory\b/i.test(label)) return 'Most memory';
  return label;
}

function Board({ board }: { board: TopBoard }): ReactNode {
  return (
    <div className="min-w-0 border-line px-3 py-2 not-first:border-t md:not-first:border-t-0 md:not-first:border-l">
      <h2 className="mb-1 text-sm font-semibold">{boardTitle(board.label)}</h2>
      <ol className="flex flex-col">
        {board.entries.slice(0, BOARD_ROWS).map((entry, index) => (
          <li key={`${entry.ref.text}:${String(index)}`} className="flex items-baseline gap-2 py-0.5 text-xs">
            {/* A long name wraps: one unbroken word ran under the reading. */}
            <span className="min-w-0 flex-1">
              <RefLink reference={entry.ref} wraps />
            </span>
            <span className="shrink-0 text-right tabular-nums">
              <ReadingText reading={entry.reading} />
            </span>
          </li>
        ))}
      </ol>
    </div>
  );
}

/* -------------------------------------------------------------------------- */
/* 6. Recent warnings                                                          */
/* -------------------------------------------------------------------------- */

/**
 * Six columns, and the panel carried one.
 *
 * Each row carries the age, the count and both links, not only a label and a
 * destination: *"A `BackOff` that has fired 340 times and one that fired once
 * are the same row."*
 */
function Warnings({ page, onRetry }: { page: OverviewPage; onRetry: Retry }): ReactNode {
  // A panicked event feed would otherwise leave this reading "No warning events.
  // This cluster answered and had none."
  const failed = spoilt(page, 'events');
  // Quiet and read whole: nothing to list. One that was not read stays, and says so.
  if (page.events?.state === 'empty' && failed.length === 0) return null;

  return (
    <Panel title="Recent warnings" note={warningsTotal(page)} spoilt={failed} flush={page.events?.state === 'ok'}>
      <PanelList
        result={page.events}
        what="the warning events"
        onRetry={onRetry}
        spoilt={failed.length > 0}
        empty={<StateNotice state="empty" />}
      >
        {(all) => (
          <Paged items={all} total={page.eventsTotal} size={ATTENTION_ROWS} what="Recent warning events">
            {(events) => (
          <PanelTable
            label="Recent warning events"
            stacks
            pad={PAD}
            head={[
              { key: 'age', text: 'Age', numeric: true },
              { key: 'object', text: 'Object' },
              { key: 'reason', text: 'Reason' },
              { key: 'message', text: 'Message' },
              { key: 'count', text: 'Count', numeric: true },
            ]}
          >
            {events.map((event, index) => (
              <WarningRow key={`${event.text}:${String(index)}`} event={event} />
            ))}
          </PanelTable>
            )}
          </Paged>
        )}
      </PanelList>
    </Panel>
  );
}

/** How many there are, a floor where the read behind them failed or was narrowed. */
function warningsTotal(page: OverviewPage): string | undefined {
  if (page.events?.state !== 'ok') return undefined;
  const total = String(Math.max(page.events.items.length, page.eventsTotal ?? 0));
  return spoilt(page, 'events').length === 0 && page.accessNote === undefined ? total : `≥ ${total}`;
}

function WarningRow({ event }: { event: EventEntry }): ReactNode {
  const message = cleanMessage(event.message ?? event.text);
  return (
    <tr className={`${LINE_ROW} max-md:grid-cols-[minmax(0,max-content)_minmax(0,1fr)_auto]`}>
      <td className={`${LINE_CELL} ${bodyCell(false, PAD)} text-right whitespace-nowrap text-muted tabular-nums max-md:col-start-3 max-md:row-start-1`} title={event.at === undefined ? undefined : formatInstant(event.at, { year: true, seconds: true })}>
        {event.age ?? '—'}
      </td>
      <td className={`${LINE_CELL} max-md:col-span-2 max-md:col-start-1 max-md:row-start-1 ${bodyCell(false, PAD)}`}>
        {event.object === undefined ? (
          '—'
        ) : (
          <span className="block md:w-52 md:@3xl:w-72 md:@6xl:w-96">
            <Named reference={event.object} scope={event.scope} title={nameTitle(event.scope, event.object.text)} />
          </span>
        )}
      </td>
      <td className={`${LINE_CELL} max-md:col-start-1 max-md:row-start-2 max-md:text-xs ${bodyCell(false, PAD)}`}>
        <span title={event.reason} className={`block truncate max-md:max-w-32 md:w-32 md:@4xl:w-46 ${toneText(event.tone)}`}>
          {event.reason ?? '—'}
        </span>
      </td>
      {/* One line, and whole on the page of its object. */}
      <td className={`w-full max-w-0 max-md:col-span-2 max-md:col-start-2 max-md:row-start-2 max-md:max-w-none max-md:text-xs ${LINE_CELL} ${bodyCell(false, PAD)}`}>
        <span className="block truncate" title={message}>
          {message}
        </span>
      </td>
      <td className={`${LINE_CELL} max-md:hidden ${bodyCell(false, PAD)} text-right tabular-nums`}>{event.count ?? '—'}</td>
    </tr>
  );
}

/**
 * **What the access review left out of this page**, said above the panels it
 * shapes. Every count below is then about the namespaces the person may list,
 * and a dashboard that says "3 pods" without saying so is one more place an
 * empty answer and a narrowed one look alike. The sentence is the server's.
 */
function AccessNote({ page }: { page: OverviewPage }): ReactNode {
  if (page.accessNote === undefined) return null;
  return (
    <p className="text-xs text-warn" data-note="access">
      {page.accessNote}
    </p>
  );
}

/* -------------------------------------------------------------------------- */
/* 7. Not shown                                                                */
/* -------------------------------------------------------------------------- */

/**
 * **What this page did not look at, and why.**
 *
 * An empty panel that never says why is how "the cluster is quiet" and "we were
 * not allowed to look" come to look the same.
 *
 * This is a **page-level list**. The per-panel envelope covers a panel that was
 * asked and failed; it says nothing about one that was never asked because a
 * prerequisite was missing, and those panels have no envelope at all. It is one
 * place that says what you are not seeing, which ten scattered per-panel reasons
 * do not.
 *
 * **Nothing here leads anywhere, on purpose.** The subject is a panel that did
 * not load, and the only useful destination would be whatever the reason says to
 * fix - a kubeconfig or an IAM role, and not a page.
 */
function NotShown({ page }: { page: OverviewPage }): ReactNode {
  if (page.notShown.length === 0) return null;

  return (
    <Panel title="Not shown" id="not-shown">
      <PanelTable
        label="Panels this page could not read"
        head={[
          { key: 'panel', text: 'Panel' },
          { key: 'reason', text: 'Why' },
        ]}
      >
        {page.notShown.map((skipped) => (
          <tr key={skipped.panel} className="border-b border-line/50">
            <th scope="row" className={`${bodyCell()} text-left font-medium`}>
              {skipped.panel}
            </th>
            <td className={`message ${bodyCell()} text-muted`}>{skipped.reason}</td>
          </tr>
        ))}
      </PanelTable>
    </Panel>
  );
}
