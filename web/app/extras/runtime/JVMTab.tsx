import { useQuery } from '@tanstack/react-query';
import { useState, type ReactNode } from 'react';
import { Failure, Pending, Pill, ROW, TABLE, bodyCell, btnPrimary, btnSecondary, type ExtensionTabProps } from '@kubetower/ui';

import {
  InspectProblem,
  READ_ONLY_TITLE,
  addTools,
  inspect,
  planTools,
  readPerf,
  blocksJcmd,
  podQuery,
  reveal,
  useJdkTools,
  type Arg,
  type GCWork,
  type Inspection,
  type MemoryBar,
  type PerfReading,
  type PropertyRow,
  type Section,
  type ToolboxPlan,
} from './data';

import { FlightRecordingSection } from './FlightRecording';
import { HeapDumpSection } from './HeapDump';
import { HistogramSection } from './Histogram';
import { HistorySection } from './History';
import { ThreadDumpSection, spans } from './ThreadDump';

/**
 * The JVM tab on a pod: what the JVM says about itself, read with `jcmd` in
 * its container.
 *
 * **Nothing runs when the tab opens.** The tab reads the pod's spec (the same
 * route as the page) to offer its Java containers, and runs jcmd only on a
 * click of Inspect, through the console's exec door: reviewed as `create
 * pods/exec` for the person and recorded with the command. The button's `title`
 * says so before the click; the line beside it names what Inspect gives.
 *
 * The memory bar's geometry is the server's: the tab draws the percentages it
 * is given and never rescales.
 */
export default function JVMTab({ cluster, namespace, name, readOnly }: ExtensionTabProps): ReactNode {
  if (namespace === undefined || namespace === '') {
    return <p className="text-sm text-muted">A pod is namespaced; this one came without its namespace.</p>;
  }
  // The probes the panels run on their own ask nothing on a read-only
  // cluster (#157). The console renders a tab only once it knows.
  return <OnPod cluster={cluster} namespace={namespace} name={name} readOnly={readOnly === true} />;
}

type Run =
  | { status: 'idle' }
  | { status: 'running' }
  | { status: 'done'; answer: Inspection }
  | { status: 'perf'; answer: PerfReading }
  | { status: 'tools'; plan: ToolboxPlan; pid: number | undefined }
  | { status: 'failed'; error: unknown };

function OnPod({ cluster, namespace, name, readOnly }: { cluster: string; namespace: string; name: string; readOnly: boolean }): ReactNode {
  const pod = useQuery(podQuery(cluster, namespace, name));
  const [picked, setPicked] = useState<string | undefined>(undefined);
  const [run, setRun] = useState<Run>({ status: 'idle' });
  // Set once jcmd could not be used here: Inspect then reads the JVM's
  // performance file instead, with no attach and no signal.
  const [viaFile, setViaFile] = useState(false);
  // Set once a tool container runs beside it: the file is read from there.
  const [viaTools, setViaTools] = useState(false);
  // The container the tab shows, the same as below; empty until the pod is read.
  const shown = pod.data?.containers ?? [];
  const javaNow = shown.filter((c) => c.java);
  const { noJdk, offTitle, attachOff, markNoJdk } = useJdkTools(cluster, namespace, name, picked ?? (javaNow.length > 0 ? javaNow : shown)[0]?.name ?? '', readOnly);

  if (pod.data === undefined) {
    return pod.isError ? (
      <Failure error={pod.error} onRetry={() => void pod.refetch()} />
    ) : (
      <Pending what="this pod's containers" />
    );
  }
  // On a read-only cluster every action that runs jcmd is off, as one without
  // the JDK's tools: disabled, the reason in its tooltip, nothing sent.
  // With no JDK here and a tool container running beside it, the actions go
  // through jattach there; never past an attach the JVM disabled.
  const viaJattach = noJdk && viaTools && attachOff === undefined;
  const reach = viaJattach ? ({ via: 'tools' } as const) : undefined;
  const off = readOnly || (noJdk && !viaJattach);
  const offWhy = readOnly ? READ_ONLY_TITLE : offTitle;
  const fromFile = noJdk || viaFile;
  const java = pod.data.containers.filter((c) => c.java);
  const offered = java.length > 0 ? java : pod.data.containers;
  const container = picked ?? offered[0]?.name ?? '';

  const perf = async (pid?: number, tools = viaTools) => {
    try {
      setRun({ status: 'perf', answer: await readPerf(cluster, namespace, name, container, pid, tools ? 'tools' : undefined) });
    } catch (error) {
      if (!(error instanceof InspectProblem && error.code === 'needs_tools')) {
        setRun({ status: 'failed', error });
        return;
      }
      // No shell here: the plan of a tool container, added only on a click.
      setViaTools(false);
      try {
        setRun({ status: 'tools', plan: await planTools(cluster, namespace, name, container, 'jvm'), pid });
      } catch (planError) {
        setRun({ status: 'failed', error: planError });
      }
    }
  };
  const addAndRead = async (pid?: number) => {
    setRun({ status: 'running' });
    try {
      await addTools(cluster, namespace, name, container, 'jvm');
    } catch (error) {
      setRun({ status: 'failed', error });
      return;
    }
    setViaTools(true);
    await perf(pid, true);
  };
  const go = async (pid?: number) => {
    setRun({ status: 'running' });
    if (fromFile) {
      await perf(pid);
      return;
    }
    try {
      setRun({ status: 'done', answer: await inspect(cluster, namespace, name, container, pid) });
    } catch (error) {
      if (blocksJcmd(error)) markNoJdk(error);
      if (blocksJcmd(error) || (error instanceof InspectProblem && NO_SIGNAL_FALLBACK.has(error.code))) {
        setViaFile(true);
        await perf();
        return;
      }
      setRun({ status: 'failed', error });
    }
  };

  return (
    <div data-jvm-tab="" className="flex flex-col gap-4 text-sm">
      <div className="flex flex-col gap-1">
        <div className="flex flex-wrap items-center gap-2">
          {offered.length > 1 ? (
            <label className="flex items-center gap-1 text-xs text-muted">
              Container
              <select
                className="rounded border border-line bg-panel px-1 py-0.5 text-fg"
                value={container}
                onChange={(e) => {
                  setPicked(e.target.value);
                  setViaFile(false);
                  setViaTools(false);
                  setRun({ status: 'idle' });
                }}
              >
                {offered.map((c) => (
                  <option key={c.name} value={c.name}>
                    {c.name}
                  </option>
                ))}
              </select>
            </label>
          ) : null}
          <button
            type="button"
            data-jvm-inspect=""
            className={btnPrimary}
            disabled={run.status === 'running' || container === '' || readOnly}
            title={
              readOnly
                ? READ_ONLY_TITLE
                : fromFile
                  ? `Reads the JVM's performance file in container ${container}: no attach, no signal (pods/exec, recorded in the audit log)`
                  : `Runs jcmd in container ${container} (pods/exec, recorded in the audit log)`
            }
            onClick={() => void go()}
          >
            {run.status === 'running' ? 'Inspecting…' : run.status === 'idle' ? 'Inspect' : 'Inspect again'}
          </button>
        </div>
        {attachOff === undefined ? null : (
          <div className="flex">
            <Pill tone="warn" title={attachOff}>
              Attach disabled
            </Pill>
          </div>
        )}
        {java.length === 0 ? (
          <p className="text-xs text-warn" title="Nothing in this pod’s spec says it runs Java; jcmd may find no JVM.">
            Not Java by its spec
          </p>
        ) : null}
      </div>
      {run.status === 'idle' ? (
        <p data-jvm-hint="" className="text-xs text-muted">
          Inspect → memory, GC and threads
        </p>
      ) : null}
      {run.status === 'running' ? <Pending what="the JVM's answers" /> : null}
      {run.status === 'failed' ? <Failed error={run.error} onRetry={() => void go()} /> : null}
      {run.status === 'done' && run.answer.state === 'choose' ? (
        <Choose answer={run.answer} onPick={(pid) => void go(pid)} />
      ) : null}
      {run.status === 'done' && run.answer.state === 'inspected' ? <Result answer={run.answer} /> : null}
      {run.status === 'perf' && run.answer.state === 'choose' ? (
        <ChoosePid pids={run.answer.pids ?? []} onPick={(pid) => void go(pid)} />
      ) : null}
      {run.status === 'perf' && run.answer.state === 'read' ? <PerfResult answer={run.answer} /> : null}
      {run.status === 'tools' ? (
        <ToolsPlan
          plan={run.plan}
          onAdd={() => void addAndRead(run.pid)}
          onCancel={() => {
            setRun({ status: 'idle' });
          }}
        />
      ) : null}
      {container === '' ? null : (
        <ThreadDumpSection
          key={container}
          cluster={cluster}
          namespace={namespace}
          name={name}
          container={container}
          failureTitle={FAILURE_TITLE}
          noJdk={off}
          offTitle={offWhy}
          onNoJcmd={markNoJdk}
          reach={reach}
        />
      )}
      {container === '' ? null : (
        <HeapDumpSection
          key={`heap:${container}`}
          cluster={cluster}
          namespace={namespace}
          name={name}
          container={container}
          failureTitle={FAILURE_TITLE}
          noJdk={off}
          offTitle={offWhy}
          onNoJcmd={markNoJdk}
          reach={reach}
        />
      )}
      {container === '' ? null : (
        <HistogramSection
          key={`histogram:${container}`}
          cluster={cluster}
          namespace={namespace}
          name={name}
          container={container}
          failureTitle={FAILURE_TITLE}
          noJdk={off}
          offTitle={offWhy}
          onNoJcmd={markNoJdk}
          reach={reach}
        />
      )}
      {container === '' ? null : (
        <FlightRecordingSection
          key={`jfr:${container}`}
          cluster={cluster}
          namespace={namespace}
          name={name}
          container={container}
          failureTitle={FAILURE_TITLE}
          noJdk={off}
          offTitle={offWhy}
          onNoJcmd={markNoJdk}
          reach={reach}
        />
      )}
      {container === '' ? null : <HistorySection cluster={cluster} namespace={namespace} name={name} />}
    </div>
  );
}

/** Inspect reads the performance file instead where the attach is refused or would send a signal. */
const NO_SIGNAL_FALLBACK = new Set(['attach_refused', 'confirm_signal', 'attach_needs_signal', 'reduced_signals', 'tmp_not_writable', 'uid_mismatch']);

/** The headings of the failures the route names; the sentence is the route's. */
const FAILURE_TITLE: Record<string, string> = {
  attach_needs_signal: 'Attach signal off on this cluster',
  reduced_signals: 'SIGQUIT would end this JVM',
  tmp_not_writable: 'No room for the attach file',
  uid_mismatch: 'Another user than the JVM’s',
  no_jattach: 'No jattach in the tools image',
  no_jcmd: 'No jcmd: use a JDK image',
  attach_refused: 'The JVM refused the attach',
  attach_disabled: 'Attach disabled',
  no_jvm: 'No JVM found',
  exec_forbidden: 'You may not run commands in this pod',
  read_only: 'Read-only cluster',
  exec_unreviewed: 'Your access could not be checked',
  exec_busy: 'Too many commands running',
  exec_timed_out: 'jcmd timed out',
  not_running: 'The pod is not running',
  no_perfdata: 'No performance file',
  not_hotspot: 'OpenJ9: no performance file',
  perf_unreadable: 'The performance file could not be read',
  no_process_reader: 'No shell in this image',
  needs_tools: 'Needs a tool container',
  tools_off: 'Tool containers are off on this cluster',
  tools_image: 'No tools image pinned',
  pod_security: 'Refused by Pod Security',
  admission_denied: 'Refused by an admission webhook',
  not_supported_here: 'This pod takes no ephemeral container',
  uid_unknown: 'The container’s user is unknown',
  low_headroom: 'Too close to its memory limit',
  tools_not_started: 'The tool container did not start',
  verb_denied: 'You may not add a tool container here',
  unreviewed: 'Your access could not be checked',
  unknown_pod: 'Pod no longer exists',
};

function Failed({ error, onRetry }: { error: unknown; onRetry: () => void }): ReactNode {
  if (!(error instanceof InspectProblem)) return <Failure error={error} onRetry={onRetry} />;
  // The badge beside Inspect says it.
  if (error.code === 'attach_disabled') return null;
  return (
    <div data-jvm-failure={error.code} className="flex flex-col gap-1">
      <p className="font-medium text-warn" title={error.message}>
        {FAILURE_TITLE[error.code] ?? 'The inspection failed'}
      </p>
    </div>
  );
}

function Choose({ answer, onPick }: { answer: Inspection; onPick: (pid: number) => void }): ReactNode {
  return (
    <div data-jvm-choose="" className="flex flex-col gap-2">
      <p>jcmd lists several JVMs in this container. Which one?</p>
      <ul className="flex flex-col gap-1">
        {(answer.jvms ?? []).map((j) => (
          <li key={j.pid}>
            <button type="button" className={btnSecondary} onClick={() => onPick(j.pid)}>
              {j.mainClass} <span className="text-muted">(pid {j.pid})</span>
            </button>
          </li>
        ))}
      </ul>
    </div>
  );
}

function ChoosePid({ pids, onPick }: { pids: number[]; onPick: (pid: number) => void }): ReactNode {
  return (
    <ul data-jvm-choose="" className="flex flex-wrap gap-2">
      {pids.map((pid) => (
        <li key={pid}>
          <button type="button" className={btnSecondary} onClick={() => onPick(pid)}>
            pid {pid}
          </button>
        </li>
      ))}
    </ul>
  );
}

/** Seconds as days, hours and minutes: `3 d 4 h`, `2 h 5 min`, `42 s`. */
function uptime(seconds: number | null): string {
  if (seconds === null) return 'unknown';
  const s = Math.floor(seconds);
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  const m = Math.floor((s % 3600) / 60);
  if (d > 0) return `${String(d)} d ${String(h)} h`;
  if (h > 0) return `${String(h)} h ${String(m)} min`;
  if (m > 0) return `${String(m)} min`;
  return `${String(s)} s`;
}

const count = (v: number | null | undefined) => (v === null || v === undefined ? '?' : v.toLocaleString('en-US'));

/**
 * The JVM read from its performance file (`/tmp/hsperfdata_<user>/<pid>`):
 * the heap and metaspace, the collectors, threads, classes, safepoints and
 * the JIT compiler's time. jcmd is not run, nothing attaches, no signal is
 * sent.
 */
/**
 * The plan of a tool container beside a container with no shell: what would
 * run, as whom, until when, against which memory. Nothing is added before the
 * click; a running one is reused.
 */
function ToolsPlan({ plan, onAdd, onCancel }: { plan: ToolboxPlan; onAdd: () => void; onCancel: () => void }): ReactNode {
  const digest = plan.image.split('@')[1] ?? plan.image;
  const until = new Date(plan.until);
  return (
    <div data-jvm-tools-plan="" className="flex flex-col gap-3 rounded border border-line bg-panel p-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">Tool container</span>
        {plan.reused ? (
          <Pill tone="info" title={plan.name}>
            running
          </Pill>
        ) : null}
        {plan.stays ? (
          <Pill tone="warn" title="An ephemeral container stays in the pod's spec until the pod is recreated">
            stays in the pod spec
          </Pill>
        ) : null}
      </div>
      <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-xs">
        <dt className="text-muted">Image</dt>
        <dd className="truncate font-mono" title={plan.image}>
          {plan.image.split('@')[0]}@{digest.slice(0, 19)}…
        </dd>
        <dt className="text-muted">Runs as</dt>
        <dd>{plan.user === null || plan.group === null ? 'the container’s user' : `${String(plan.user)}:${String(plan.group)}`}</dd>
        <dt className="text-muted">Capabilities</dt>
        <dd>{plan.capabilities.length === 0 ? 'none' : plan.capabilities.join(', ')}</dd>
        <dt className="text-muted">Until</dt>
        <dd>{Number.isNaN(until.getTime()) ? plan.until : until.toLocaleTimeString()}</dd>
        <dt className="text-muted">Memory</dt>
        <dd>
          {String(plan.budgetMiB)} MiB · {plan.headroomMiB === null ? 'headroom unknown' : `${String(plan.headroomMiB)} MiB left`}
        </dd>
      </dl>
      <div className="flex justify-end gap-2">
        <button type="button" className={btnSecondary} onClick={onCancel}>
          Cancel
        </button>
        <button
          type="button"
          data-jvm-tools-add=""
          className={btnPrimary}
          title="patch pods/ephemeralcontainers, then pods/exec in it (recorded in the audit log)"
          onClick={onAdd}
        >
          {plan.reused ? 'Read' : 'Add and read'}
        </button>
      </div>
    </div>
  );
}

function PerfResult({ answer }: { answer: PerfReading }): ReactNode {
  const rt = answer.runtime;
  const max = answer.memory?.heapMax ?? null;
  const limit = answer.memory?.markers.find((m) => m.key === 'limit');
  return (
    <div data-jvm-result="" data-jvm-source={answer.source} className="flex flex-col gap-4">
      <div className="flex flex-wrap gap-2">
        <Pill tone="info" title="Read from the JVM's performance file: no jcmd, no attach, no signal">
          hsperfdata
        </Pill>
        {answer.via === 'tools' ? (
          <Pill tone="info" title="Read from the tool container beside this container">
            tool container
          </Pill>
        ) : null}
        {answer.sharedProcesses === true ? (
          <Pill tone="warn" title="The pod's containers share their processes: this JVM may be another container's">
            shared processes
          </Pill>
        ) : null}
        {answer.noFile !== undefined && answer.noFile.length > 0 ? (
          <Pill tone="warn" title={`pid ${answer.noFile.join(', ')}`}>
            {`${String(answer.noFile.length)} JVM without a file`}
          </Pill>
        ) : null}
      </div>
      <ul data-jvm-cards="" className="grid grid-cols-2 gap-2 sm:grid-cols-4">
        <Card
          label="Uptime"
          value={rt?.uptimeEstimated === true && rt.uptime !== null ? `≈ ${uptime(rt.uptime)}` : uptime(rt?.uptime ?? null)}
          hint={`pid ${String(answer.pid ?? '')}`}
        />
        <Card
          label="Threads"
          value={count(rt?.threadsLive)}
          hint={`peak ${count(rt?.threadsPeak)} · daemon ${count(rt?.threadsDaemon)}`}
        />
        <Card label="Classes" value={count(rt?.classesLoaded)} hint={`${count(rt?.classesUnloaded)} unloaded`} />
        <Card label="Max heap" value={max === null ? 'unknown' : max.text} hint={limit === undefined ? 'no memory limit' : `limit ${limit.text}`} />
      </ul>
      {answer.memory === undefined ? null : (
        <div className="flex flex-wrap items-start gap-6">
          {answer.memory.heapGauge === null ? null : <HeapRing bar={answer.memory} />}
          <div className="min-w-64 flex-1">
            <Memory bar={answer.memory} />
          </div>
        </div>
      )}
      {answer.gc === undefined ? null : <GCGauge gc={answer.gc} from="the performance file" />}
      <dl data-jvm-perf="" className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-xs">
        {answer.policy === undefined || answer.policy === '' ? null : <FlagRow name="GC policy" value={answer.policy} />}
        {(rt?.generations ?? []).map((g, i) => (
          <FlagRow key={`${String(i)}:${g.name}`} name={`Generation ${g.name}`} value={`${g.used.text} used · ${g.committed.text} committed · ${g.max.text} max`} />
        ))}
        {rt?.safepoints === null || rt?.safepoints === undefined ? null : (
          <FlagRow name="Safepoints" value={`${count(rt.safepoints)} · ${String(rt.safepointSeconds ?? '?')} s`} />
        )}
        {rt?.compileSeconds === null || rt?.compileSeconds === undefined ? null : (
          <FlagRow name="JIT compilation" value={`${String(rt.compileSeconds)} s`} />
        )}
      </dl>
    </div>
  );
}

function Result({ answer }: { answer: Inspection }): ReactNode {
  const s = answer.summary;
  const other = (answer.sections ?? []).filter((x) => x.state !== 'ok' || x.truncated === true);
  const max = answer.memory?.heapMax ?? null;
  const limit = answer.memory?.markers.find((m) => m.key === 'limit');
  return (
    <div data-jvm-result="" className="flex flex-col gap-4">
      {answer.notes.map((n) => (
        <p key={n} data-jvm-note="" className="truncate text-xs text-warn" title={n}>
          {n}
        </p>
      ))}
      {s === undefined ? null : (
        <ul data-jvm-cards="" className="grid grid-cols-2 gap-2 sm:grid-cols-4">
          <Card label="JVM" value={s.version === '' ? 'unknown' : s.version.replace(/^JDK /, 'JDK ')} hint={s.vm} />
          <Card label="Garbage collector" value={s.gc === '' ? 'not named' : s.gc} />
          <Card label="Uptime" value={s.uptime === '' ? 'unknown' : s.uptime} hint={`pid ${String(answer.pid ?? '')}${answer.pidFrom === 'pid1' ? ' · not listed' : ''}`} />
          <Card
            label="Max heap"
            value={max === null ? 'unknown' : max.text}
            hint={limit === undefined ? 'no memory limit' : `limit ${limit.text}`}
          />
        </ul>
      )}
      {answer.memory === undefined ? null : (
        <div className="flex flex-wrap items-start gap-6">
          {answer.memory.heapGauge === null ? null : <HeapRing bar={answer.memory} />}
          <div className="min-w-64 flex-1">
            <Memory bar={answer.memory} />
          </div>
        </div>
      )}
      {answer.gc === undefined ? null : <GCGauge gc={answer.gc} />}
      {s === undefined || s.flags.length === 0 ? null : (
        <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-xs">
          {s.flags.map((f) => (
            <FlagRow key={f.name} name={f.name} value={f.text ?? f.value} />
          ))}
        </dl>
      )}
      {other.length === 0 ? null : <Sections sections={other} />}
      <Details answer={answer} />
    </div>
  );
}

function Card({ label, value, hint }: { label: string; value: string; hint?: string }): ReactNode {
  return (
    <li className="flex min-w-0 flex-col rounded-md border border-line bg-panel-2 px-3 py-2" title={hint}>
      <span className="text-2xs tracking-eyebrow text-muted uppercase">{label}</span>
      <span className="truncate text-sm font-medium tabular-nums">{value}</span>
      {hint === undefined || hint === '' ? null : <span className="truncate text-2xs text-muted">{hint}</span>}
    </li>
  );
}

/**
 * The heap as a ring: the whole circle is the maximum heap, the pale arc what
 * the JVM committed, the strong arc what it uses. The arcs are the server's
 * percentages (`heapGauge`), drawn as given.
 */
function HeapRing({ bar }: { bar: MemoryBar }): ReactNode {
  const g = bar.heapGauge;
  if (g === null) return null;
  const arc = (pct: number) => `${String(Math.min(100, Math.max(0, pct)))} 100`;
  return (
    <figure data-jvm-heap-ring="" className="flex flex-col items-center gap-1">
      <div className="relative h-36 w-36">
        <svg
          viewBox="0 0 120 120"
          className="absolute inset-0 h-full w-full -rotate-90"
          role="img"
          aria-label={`Heap: ${bar.heapUsed?.text ?? '?'} used, ${bar.heapCommitted?.text ?? '?'} committed, of ${bar.heapMax?.text ?? '?'}`}
        >
          <circle cx="60" cy="60" r="50" fill="none" strokeWidth="10" className="stroke-white/10" />
          <circle cx="60" cy="60" r="50" fill="none" strokeWidth="10" pathLength={100} strokeDasharray={arc(g.committedPct)} className="stroke-plate-blue-pale" />
          <circle cx="60" cy="60" r="50" fill="none" strokeWidth="10" pathLength={100} strokeDasharray={arc(g.usedPct)} className="stroke-plate-blue" />
        </svg>
        <div className="absolute inset-0 flex flex-col items-center justify-center text-center leading-tight">
          <span className="text-sm font-semibold tabular-nums">{bar.heapUsed?.text ?? '?'}</span>
          <span className="text-2xs text-muted">of {bar.heapMax?.text ?? '?'}</span>
        </div>
      </div>
      <figcaption className="text-2xs text-muted">Heap · {bar.heapCommitted?.text ?? '?'} committed</figcaption>
    </figure>
  );
}

/**
 * The garbage collectors' work since the JVM started, from its performance
 * counters: the share of the uptime spent in each collector, on a scale of
 * 10 % (100 % once the share is above it), and how many collections each ran.
 */
function GCGauge({ gc, from = 'PerfCounter.print' }: { gc: GCWork; from?: string }): ReactNode {
  const scale = gc.share > 10 ? 100 : 10;
  const laid = spans(gc.collectors.map((c) => (c.share / scale) * 100));
  const parts = gc.collectors.map((c, i) => {
    const start = Math.min(100, laid[i]?.start ?? 0);
    return { c, start, width: Math.min(100 - start, laid[i]?.width ?? 0) };
  });
  const fill = (young: boolean) => (young ? 'bg-plate-green' : 'bg-plate-amber');
  return (
    <section data-jvm-gc="" className="flex flex-col gap-2">
      <h3 className="text-xs font-semibold" title={`From ${from}: pause time as a share of the uptime`}>
        GC{' '}
        <span className="font-normal text-muted">
          {gc.share} % of uptime · scale {scale} %
        </span>
      </h3>
      <div className="relative h-3 rounded bg-white/10" role="img" aria-label={`${String(gc.share)} % of the uptime in GC pauses`}>
        {parts.map((p) => (
          <div
            key={p.c.name}
            data-gc-part={p.c.young ? 'young' : 'old'}
            className={`absolute inset-y-0 ${fill(p.c.young)}`}
            style={{ left: percent(p.start), width: percent(Math.max(p.width, p.c.seconds > 0 ? 0.5 : 0)) }}
            title={`${p.c.name}: ${String(p.c.share)} %`}
          />
        ))}
      </div>
      <ul className="flex flex-wrap gap-x-4 gap-y-1 text-2xs tabular-nums">
        {gc.collectors.map((c) => (
          <li key={c.name} className="flex items-center gap-1">
            <span className={`inline-block h-2 w-2 rounded-sm ${fill(c.young)}`} />
            <span title={c.name}>{c.young ? 'Young' : 'Other'}</span>
            <span className="text-muted">
              {c.invocations} × · {c.seconds} s
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}

function FlagRow({ name, value }: { name: string; value: string }): ReactNode {
  return (
    <>
      <dt className="text-muted">{name}</dt>
      <dd className="tabular-nums">{value}</dd>
    </>
  );
}

function Sections({ sections }: { sections: Section[] }): ReactNode {
  return (
    <ul data-jvm-sections="" className="flex flex-col gap-1 text-xs">
      {sections.map((x) => (
        <li key={x.command} data-jvm-section={x.state} title={x.sentence}>
          <code>{x.command}</code>{' '}
          <Pill tone={x.state === 'failed' ? 'bad' : x.state === 'truncated' ? 'warn' : undefined} neutral="muted">
            {x.state === 'not-enabled'
              ? x.command.includes('native_memory')
                ? 'NMT off: add -XX:NativeMemoryTracking=summary to JAVA_TOOL_OPTIONS'
                : 'not enabled'
              : x.state === 'unavailable'
                ? 'not on this JDK'
                : x.state === 'truncated'
                  ? 'cut, not read'
                  : x.state === 'skipped'
                    ? 'not run'
                    : x.state}
          </Pill>
        </li>
      ))}
    </ul>
  );
}

/** The color of each part of the bar, by the key the server gives it. */
const SEGMENT_FILL: Record<string, string> = {
  heap: 'bg-plate-blue-pale',
  metaspace: 'bg-plate-violet',
  code: 'bg-plate-teal',
  threads: 'bg-plate-amber',
  gc: 'bg-plate-green',
  cds: 'bg-plate-lime',
  other: 'bg-plate-pink',
  outside: 'bg-muted opacity-50',
};

const MARKER_FILL: Record<string, string> = {
  request: 'bg-fg',
  limit: 'bg-bad',
  workingSet: 'bg-warn',
  heapMax: 'bg-accent',
};

const percent = (v: number) => `${String(v)}%`;

/**
 * The memory bar: the parts the JVM committed end to end, the heap's used
 * part inside its own, and what the working set holds beyond them, against
 * the request, the limit, the working set and the maximum heap.
 */
function Memory({ bar }: { bar: MemoryBar }): ReactNode {
  return (
    <section data-jvm-memory={bar.source} className="flex flex-col gap-2">
      <h3 className="text-xs font-semibold" title={[bar.workingSetNote ?? '', ...bar.notes].filter((n) => n !== '').join('\n')}>
        Memory{' '}
        <span className="font-normal text-muted">
          {bar.source === 'nmt' ? 'NMT' : bar.source === 'hsperfdata' ? 'heap · metaspace' : 'heap · metaspace · code cache'} · scale{' '}
          {bar.track.text}
        </span>
      </h3>
      <div className="relative h-6 rounded bg-white/10">
        {bar.segments.map((s) => (
          <div
            key={s.key}
            data-segment={s.key}
            className={`absolute inset-y-0 ${SEGMENT_FILL[s.key] ?? 'bg-plate-pink'}`}
            style={{ left: percent(s.start), width: percent(s.width) }}
            title={`${s.label}: ${s.text}`}
          >
            {s.used === undefined ? null : (
              <div className="h-full bg-plate-blue" style={{ width: percent(s.width === 0 ? 0 : (s.used.width / s.width) * 100) }} />
            )}
          </div>
        ))}
        {bar.markers.map((m) => (
          <span
            key={m.key}
            data-marker={m.key}
            className={`absolute -top-1 -ml-px h-8 w-0.5 ${MARKER_FILL[m.key] ?? 'bg-fg'}`}
            style={{ left: percent(m.at) }}
            title={`${m.label}: ${m.text}`}
          />
        ))}
      </div>
      <ul className="flex flex-wrap gap-x-4 gap-y-1 text-2xs tabular-nums">
        {bar.segments.map((s) => (
          <li key={s.key} className="flex items-center gap-1">
            <span className={`inline-block h-2 w-2 rounded-sm ${SEGMENT_FILL[s.key] ?? 'bg-plate-pink'}`} />
            {s.label} {s.text}
            {s.used === undefined ? null : <span className="text-muted"> ({s.used.text} used)</span>}
          </li>
        ))}
      </ul>
      <ul className="flex flex-wrap gap-x-4 gap-y-1 text-2xs tabular-nums">
        {bar.markers.map((m) => (
          <li key={m.key} className="flex items-center gap-1">
            <span className={`inline-block h-2 w-0.5 ${MARKER_FILL[m.key] ?? 'bg-fg'}`} />
            {m.label} {m.text}
          </li>
        ))}
      </ul>
    </section>
  );
}

/** The flags, the command line and the system properties, folded. */
function Details({ answer }: { answer: Inspection }): ReactNode {
  const [shown, setShown] = useState<Record<string, string | { error: unknown } | 'loading'>>({});
  const pid = answer.pid ?? 1;
  const doReveal = async (kind: 'property' | 'option', key: string) => {
    const id = `${kind}:${key}`;
    setShown((s) => ({ ...s, [id]: 'loading' }));
    try {
      const value = await reveal(answer.cluster, answer.namespace, answer.pod, answer.container, pid, kind, key);
      setShown((s) => ({ ...s, [id]: value }));
    } catch (error) {
      setShown((s) => ({ ...s, [id]: { error } }));
    }
  };
  const revealed = (kind: 'property' | 'option', key: string, maskedText: ReactNode): ReactNode => {
    const v = shown[`${kind}:${key}`];
    if (typeof v === 'string' && v !== 'loading') return <span data-revealed={key}>{v}</span>;
    return (
      <>
        {maskedText}{' '}
        <button
          type="button"
          data-reveal={key}
          className="text-2xs text-accent hover:underline"
          disabled={v === 'loading'}
          title="Runs jcmd again in the container to read this value; the run is recorded in the audit log"
          onClick={() => void doReveal(kind, key)}
        >
          {v === 'loading' ? 'reading…' : 'Reveal'}
        </button>
        {typeof v === 'object' ? (
          <span className="text-2xs text-bad"> {v.error instanceof Error ? v.error.message : 'could not be read'}</span>
        ) : null}
      </>
    );
  };
  const args = (list: Arg[]) =>
    list.map((a, i) => (
      <span key={`${String(i)}:${a.text}`} className="mr-1 break-all">
        {a.secret === undefined ? a.text : <>{a.text}{revealed('option', a.secret, '••••••')}</>}
      </span>
    ));
  const property = (p: PropertyRow) => (p.masked ? revealed('property', p.key, p.value) : p.value);

  return (
    <div className="flex flex-col gap-2 text-xs">
      {answer.allFlags === undefined ? null : (
        <details>
          <summary className="cursor-pointer">Flags ({answer.allFlags.length})</summary>
          <ul className="mt-1 font-mono">
            {answer.allFlags.map((f) => (
              <li key={f.name}>
                {f.name} = {f.value}
              </li>
            ))}
          </ul>
        </details>
      )}
      {answer.commandLine === undefined ? null : (
        <details>
          <summary className="cursor-pointer">Command line</summary>
          <p className="mt-1 font-mono">
            <span className="text-muted">JVM options: </span>
            {args(answer.commandLine.jvmArgs)}
          </p>
          <p className="font-mono">
            <span className="text-muted">Command: </span>
            {args(answer.commandLine.javaCommand)}
          </p>
        </details>
      )}
      {answer.properties === undefined ? null : (
        <details>
          <summary className="cursor-pointer">System properties ({answer.properties.length})</summary>
          <table className={`${TABLE} mt-1 font-mono`}>
            <tbody>
              {answer.properties.map((p) => (
                <tr key={p.key} className={ROW}>
                  <td className={`${bodyCell(true)} align-top text-muted`}>{p.key}</td>
                  <td className={`${bodyCell(true)} break-all`}>{property(p)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </details>
      )}
      {answer.memory?.nmt === undefined ? null : (
        <details>
          <summary className="cursor-pointer">Native memory tracking ({answer.memory.nmt.length} categories)</summary>
          <table className={`${TABLE} mt-1 tabular-nums`}>
            <tbody>
              {answer.memory.nmt.map((c) => (
                <tr key={c.name} className={ROW}>
                  <td className={bodyCell(true)}>{c.name}</td>
                  <td className={`${bodyCell(true)} text-right`}>{c.committed.text}</td>
                  <td className={`${bodyCell(true)} text-right text-muted`}>{c.reserved.text} reserved</td>
                </tr>
              ))}
            </tbody>
          </table>
        </details>
      )}
    </div>
  );
}
