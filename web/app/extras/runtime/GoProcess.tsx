import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Failure, HEAD_ROW, Pending, Pill, ROW, TABLE, bodyCell, btnSecondary, formatInstant, headCell } from '@kubetower/ui';

import {
  InspectProblem,
  addTools,
  planTools,
  readGoProcess,
  type GoBuild,
  type GoProcLimit,
  type GoProcReading,
  type GoProcess,
  type ToolboxPlan,
} from './data';
import { ToolsPlan } from './ToolsPlan';

/**
 * A Go process read from /proc (`goproc.go`), for a container whose pprof
 * does not answer, or beside pprof's own actions where it does: threads,
 * memory, file descriptors and TCP sockets, limits, CPU time, and the Go
 * version and modules of its binary. No signal, no read of its memory; a
 * container with no shell is read from a tool container of purpose proc,
 * added only on a click.
 */

type Run =
  | { status: 'idle' }
  | { status: 'running' }
  | { status: 'done'; answer: GoProcReading }
  | { status: 'tools'; plan: ToolboxPlan; pid: number | undefined }
  | { status: 'failed'; error: unknown };

export function GoProcessSection({
  cluster,
  namespace,
  name,
  container,
  auto = false,
}: {
  cluster: string;
  namespace: string;
  name: string;
  container: string;
  /** Read once on arrival: where pprof does not answer, this is the tab's view. */
  auto?: boolean;
}): ReactNode {
  const [run, setRun] = useState<Run>({ status: 'idle' });
  const [viaTools, setViaTools] = useState(false);

  const read = async (pid?: number, tools = viaTools) => {
    setRun({ status: 'running' });
    try {
      setRun({ status: 'done', answer: await readGoProcess(cluster, namespace, name, container, pid, tools ? 'tools' : undefined) });
    } catch (error) {
      if (!(error instanceof InspectProblem && error.code === 'needs_tools')) {
        setRun({ status: 'failed', error });
        return;
      }
      setViaTools(false);
      try {
        setRun({ status: 'tools', plan: await planTools(cluster, namespace, name, container, 'proc'), pid });
      } catch (planError) {
        setRun({ status: 'failed', error: planError });
      }
    }
  };
  // Once per container: each read is a recorded exec, so a re-render never
  // sends another.
  const readFor = useRef<string | undefined>(undefined);
  const key = `${cluster}/${namespace}/${name}/${container}`;
  useEffect(() => {
    if (!auto || readFor.current === key) return;
    readFor.current = key;
    void read();
    // read is a fresh closure each render; the key is what decides.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [auto, key]);
  const addAndRead = async (pid?: number) => {
    setRun({ status: 'running' });
    try {
      await addTools(cluster, namespace, name, container, 'proc');
    } catch (error) {
      setRun({ status: 'failed', error });
      return;
    }
    setViaTools(true);
    await read(pid, true);
  };

  return (
    <section data-goproc="" className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">Process</span>
        <button
          type="button"
          data-goproc-read=""
          className={btnSecondary}
          disabled={run.status === 'running'}
          title="pods/exec of a fixed script that reads /proc (recorded in the audit log)"
          onClick={() => void read()}
        >
          {run.status === 'running' ? 'Reading…' : run.status === 'done' ? 'Read again' : 'Read'}
        </button>
      </div>
      {run.status === 'failed' ? <Failure error={run.error} onRetry={() => void read()} /> : null}
      {run.status === 'running' ? <Pending what="the process" /> : null}
      {run.status === 'tools' ? (
        <ToolsPlan plan={run.plan} onAdd={() => void addAndRead(run.pid)} onCancel={() => setRun({ status: 'idle' })} />
      ) : null}
      {run.status === 'done' && run.answer.state === 'choose' ? (
        <div data-goproc-choose="" className="flex flex-wrap items-center gap-2">
          {run.answer.processes.map((p) => (
            <button key={p.pid} type="button" className={btnSecondary} title={p.exe} onClick={() => void read(p.pid)}>
              <span className="font-mono tabular-nums">{p.pid}</span> {p.comm}
            </button>
          ))}
        </div>
      ) : null}
      {run.status === 'done' && run.answer.process !== undefined ? <ProcessView answer={run.answer} process={run.answer.process} /> : null}
    </section>
  );
}

function ProcessView({ answer, process: p }: { answer: GoProcReading; process: GoProcess }): ReactNode {
  const soft = p.limits.openFiles?.soft ?? null;
  return (
    <div data-goproc-pid={p.pid} className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <Pill neutral="normal" title={p.exe}>
          <span className="font-mono">
            {p.pid} {p.comm}
          </span>
        </Pill>
        <BuildPill build={answer.build} />
        {answer.via === 'tools' ? (
          <Pill tone="info" title="Read from the tool container beside this container">
            tool container
          </Pill>
        ) : null}
        {answer.sharedProcesses === true ? (
          <Pill tone="warn" title="The pod's containers share one process namespace">
            shared processes
          </Pill>
        ) : null}
        {p.startedAt === undefined ? null : (
          <span className="text-xs text-muted" title={p.startedAt}>
            started {formatInstant(p.startedAt)}
          </span>
        )}
      </div>

      <dl className="grid grid-cols-[max-content_1fr] gap-x-6 gap-y-1 text-xs sm:grid-cols-[max-content_1fr_max-content_1fr]">
        <Term label="Threads" data="threads">
          <span className="tabular-nums">{p.threads}</span>
          {Object.entries(p.threadStates)
            .sort(([a], [b]) => a.localeCompare(b))
            .map(([state, n]) => (
              <span key={state} className="ml-2 text-muted" title={THREAD_STATE[state] ?? state}>
                {state} {n}
              </span>
            ))}
          {p.threadsTruncated === true ? <span className="ml-2 text-muted">…</span> : null}
        </Term>
        <Term label="Resident" data="rss">
          {bytes(p.memory.rss)}
          {p.memory.hwm === null ? null : <span className="ml-2 text-muted" title="Peak resident (VmHWM)">peak {bytes(p.memory.hwm)}</span>}
        </Term>
        <Term label="Proportional" data="pss">
          <span title="PSS: shared pages divided among the processes that map them">{bytes(p.memory.pss)}</span>
          {p.memory.anonymous === null ? null : <span className="ml-2 text-muted">anon {bytes(p.memory.anonymous)}</span>}
        </Term>
        <Term label="Swap" data="swap">
          {bytes(p.memory.swap)}
        </Term>
        <Term label="File descriptors" data="fds">
          <span className="tabular-nums">
            {p.fds.total}
            {p.fds.truncated === true ? '+' : ''}
          </span>
          {soft === null ? null : <span className="text-muted"> / {soft.toLocaleString('en-US')}</span>}
          <span className="ml-2 text-muted">
            files {p.fds.files} · sockets {p.fds.sockets} · pipes {p.fds.pipes} · anon {p.fds.anon}
          </span>
        </Term>
        <Term label="Address space" data="as">
          {limit(p.limits.addressSpace, bytes)}
        </Term>
        <Term label="CPU" data="cpu">
          <span title="User / system">
            {seconds(p.cpu.userSeconds)} / {seconds(p.cpu.systemSeconds)}
          </span>
          {p.cpu.waitSeconds === null ? null : (
            <span className="ml-2 text-muted" title="Time waiting for a CPU (schedstat)">
              waited {seconds(p.cpu.waitSeconds)}
            </span>
          )}
        </Term>
        <Term label="Context switches" data="switches">
          <span title="Voluntary / involuntary">
            {count(p.cpu.voluntary)} / {count(p.cpu.involuntary)}
          </span>
        </Term>
      </dl>

      {p.sockets.length === 0 ? null : (
        <div className="overflow-x-auto">
          <table data-goproc-sockets="" className={`${TABLE} w-full`}>
            <thead>
              <tr className={HEAD_ROW}>
                <th className={headCell()}>State</th>
                <th className={headCell()}>Local</th>
                <th className={headCell()}>Remote</th>
                <th className={headCell()}>Proto</th>
              </tr>
            </thead>
            <tbody>
              {p.sockets.map((s, i) => (
                <tr key={`${String(i)}:${s.local}:${s.remote}`} className={ROW}>
                  <td className={bodyCell(true)}>
                    <Pill tone={s.state === 'LISTEN' ? 'info' : s.state === 'ESTABLISHED' ? 'ok' : undefined} neutral="muted">
                      {s.state}
                    </Pill>
                  </td>
                  <td className={`${bodyCell(true)} font-mono`}>{s.local}</td>
                  <td className={`${bodyCell(true)} font-mono`}>{s.state === 'LISTEN' ? <span className="text-muted">—</span> : s.remote}</td>
                  <td className={`${bodyCell(true)} text-muted`}>{s.proto}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {p.socketsTruncated === true ? <p className="text-xs text-muted">…</p> : null}
        </div>
      )}

      {answer.build?.state === 'read' && answer.build.deps.length > 0 ? <Modules build={answer.build} /> : null}
    </div>
  );
}

function BuildPill({ build }: { build: GoBuild | undefined }): ReactNode {
  if (build === undefined) return null;
  if (build.state !== 'read') {
    return (
      <span data-goproc-build="unknown">
        <Pill neutral="muted" title={build.reason}>
          Go version unknown
        </Pill>
      </span>
    );
  }
  const main = build.main === undefined ? build.path : `${build.main.path}${build.main.version === '' || build.main.version === '(devel)' ? '' : `@${build.main.version}`}`;
  return (
    <span data-goproc-build="read" className="flex items-center gap-2">
      <Pill tone="info">{build.version}</Pill>
      {main === undefined || main === '' ? null : <span className="font-mono text-xs text-muted">{main}</span>}
    </span>
  );
}

function Modules({ build }: { build: GoBuild }): ReactNode {
  return (
    <details data-goproc-modules="" className="text-xs">
      <summary className="cursor-pointer select-none">
        Modules <span className="tabular-nums text-muted">{build.deps.length}{build.depsTruncated === true ? '+' : ''}</span>
      </summary>
      <ul className="mt-1 columns-1 font-mono sm:columns-2">
        {build.deps.map((d) => (
          <li key={d.path} className="truncate" title={`${d.path}@${d.version}`}>
            {d.path} <span className="text-muted">{d.version}</span>
          </li>
        ))}
      </ul>
    </details>
  );
}

function Term({ label, data, children }: { label: string; data: string; children: ReactNode }): ReactNode {
  return (
    <>
      <dt className="text-muted">{label}</dt>
      <dd data-goproc-term={data}>{children}</dd>
    </>
  );
}

const THREAD_STATE: Readonly<Record<string, string>> = {
  R: 'Running',
  S: 'Sleeping',
  D: 'Waiting on I/O',
  T: 'Stopped',
  t: 'Traced',
  Z: 'Zombie',
  I: 'Idle',
};

function limit(l: GoProcLimit | null, format: (n: number | null) => string): string {
  if (l === null) return '—';
  return l.soft === null ? 'unlimited' : format(l.soft);
}

function count(n: number | null): string {
  return n === null ? '—' : Math.round(n).toLocaleString('en-US');
}

function seconds(n: number | null): string {
  if (n === null) return '—';
  if (n < 60) return `${n.toFixed(n < 10 ? 2 : 1)} s`;
  const m = Math.floor(n / 60);
  return m < 60 ? `${String(m)} min ${String(Math.round(n % 60))} s` : `${String(Math.floor(m / 60))} h ${String(m % 60)} min`;
}

function bytes(n: number | null): string {
  if (n === null) return '—';
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  let v = n;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(i === 0 || v >= 100 ? 0 : 1)} ${units[i] ?? 'B'}`;
}
