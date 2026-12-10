import { useState, type ReactNode } from 'react';
import { Dialog, Failure, KeyLayer, Pending, Pill, btnPrimary, btnSecondary, dialogFoot } from '@kubetower/ui';

import {
  InspectProblem,
  PYSPY_SECONDS,
  READ_ONLY_TITLE,
  addTools,
  planTools,
  pythonRecord,
  pythonStacks,
  type PyRecord,
  type PyStackGroup,
  type PyStacks,
  type PyspySeconds,
  type ToolboxPlan,
} from './data';
import { FlameGraph } from './FlameGraph';
import { Countdown, durationLabel } from './FlightRecording';
import { ToolsPlan } from './ToolsPlan';

/**
 * py-spy on a Python container (`pyspy.go`), from the tool container of
 * purpose python beside it: the threads' stacks, and a flame graph sampled
 * for 10, 30 or 60 seconds. The tool container is added behind its plan the
 * first time either needs it; the process is never paused.
 */

const PYSPY_TITLE = 'py-spy --nonblocking in a tool container beside it (pods/exec, recorded in the audit log)';

type Step<T> =
  | { status: 'idle' }
  | { status: 'running' }
  | { status: 'tools'; plan: ToolboxPlan }
  | { status: 'done'; answer: T }
  | { status: 'failed'; error: unknown };

/** Runs `act`; where no tool container runs, asks for its plan instead. */
async function withTools<T>(act: () => Promise<T>, plan: () => Promise<ToolboxPlan>): Promise<Step<T>> {
  try {
    return { status: 'done', answer: await act() };
  } catch (error) {
    if (!(error instanceof InspectProblem && error.code === 'needs_tools')) return { status: 'failed', error };
    try {
      return { status: 'tools', plan: await plan() };
    } catch (planError) {
      return { status: 'failed', error: planError };
    }
  }
}

/** A refusal of the route's own, in one line; anything else, the shared failure. */
function Refusal({ error, onRetry }: { error: unknown; onRetry: () => void }): ReactNode {
  if (error instanceof InspectProblem) {
    return (
      <p data-python-failure={error.code} className="text-xs font-medium text-warn">
        {error.message}
      </p>
    );
  }
  return <Failure error={error} onRetry={onRetry} />;
}

interface Target {
  cluster: string;
  namespace: string;
  name: string;
  container: string;
  readOnly: boolean;
}

export function PythonStacks({ cluster, namespace, name, container, readOnly }: Target): ReactNode {
  const [step, setStep] = useState<Step<PyStacks>>({ status: 'idle' });
  const read = async () => {
    setStep({ status: 'running' });
    setStep(
      await withTools(
        () => pythonStacks(cluster, namespace, name, container),
        () => planTools(cluster, namespace, name, container, 'python'),
      ),
    );
  };
  const addAndRead = async () => {
    setStep({ status: 'running' });
    try {
      await addTools(cluster, namespace, name, container, 'python');
    } catch (error) {
      setStep({ status: 'failed', error });
      return;
    }
    await read();
  };
  return (
    <section data-python-stacks="" className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="text-sm font-medium">Stacks</h3>
        {step.status === 'done' ? <StacksPills stacks={step.answer} /> : null}
        <button
          type="button"
          data-python-stacks-read=""
          aria-label="Read stacks"
          className={`ml-auto ${btnSecondary}`}
          title={readOnly ? READ_ONLY_TITLE : `py-spy dump ${PYSPY_TITLE}`}
          disabled={readOnly || step.status === 'running'}
          onClick={() => void read()}
        >
          {step.status === 'running' ? 'Reading…' : step.status === 'done' ? 'Read again' : 'Read'}
        </button>
      </div>
      {step.status === 'running' ? <Pending what="the stacks" /> : null}
      {step.status === 'tools' ? <ToolsPlan plan={step.plan} onAdd={() => void addAndRead()} onCancel={() => setStep({ status: 'idle' })} /> : null}
      {step.status === 'failed' ? <Refusal error={step.error} onRetry={() => void read()} /> : null}
      {step.status === 'done' ? <StackGroups stacks={step.answer} /> : null}
    </section>
  );
}

function StacksPills({ stacks }: { stacks: PyStacks }): ReactNode {
  const unread = stacks.processes.filter((p) => p.problem !== undefined && p.problem !== '');
  return (
    <>
      <Pill>{`${String(stacks.threads)} threads`}</Pill>
      <Pill neutral="muted">{`${String(stacks.groups.length)} stacks`}</Pill>
      {stacks.processes.length > 1 ? <Pill neutral="muted">{`${String(stacks.processes.length)} processes`}</Pill> : null}
      {unread.length > 0 ? (
        <span data-python-unread="">
          <Pill tone="warn" title={unread.map((p) => `${String(p.pid)}: ${p.detail ?? p.problem ?? ''}`).join('\n')}>
            {`${String(unread.length)} unread`}
          </Pill>
        </span>
      ) : null}
      {stacks.more ? <Pill tone="warn" title="At most 16 processes are read">more</Pill> : null}
    </>
  );
}

function StackGroups({ stacks }: { stacks: PyStacks }): ReactNode {
  const [filter, setFilter] = useState('');
  const needle = filter.trim().toLowerCase();
  const shown = needle === '' ? stacks.groups : stacks.groups.filter((g) => groupMatches(g, needle));
  if (stacks.groups.length === 0) return null;
  return (
    <div className="flex flex-col gap-1">
      {stacks.groups.length > 5 ? (
        <input
          type="search"
          aria-label="Filter stacks"
          placeholder="Filter"
          className="w-48 rounded border border-line bg-panel px-2 py-0.5 text-xs"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
        />
      ) : null}
      <ul className="flex flex-col gap-1">
        {shown.map((g) => (
          <StackRow key={`${String(g.active)}|${String(g.ownsGil)}|${g.frames.map((f) => `${f.path}:${String(f.line)}`).join('|')}`} g={g} />
        ))}
      </ul>
    </div>
  );
}

function frameText(f: { name: string; file: string; line: number }): string {
  return `${f.name} (${f.file}:${String(f.line)})`;
}

function StackRow({ g }: { g: PyStackGroup }): ReactNode {
  const top = g.frames[0];
  const threads = g.threads.join(', ');
  return (
    <li data-python-stack={g.active ? 'active' : 'idle'} className="rounded border border-line px-2 py-1">
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <Pill>{g.count}</Pill>
        {g.active ? <Pill tone="ok">running</Pill> : <Pill neutral="muted">idle</Pill>}
        {g.ownsGil ? <Pill tone="info">GIL</Pill> : null}
        <span className="max-w-48 truncate text-xs text-muted" title={threads}>
          {threads}
        </span>
        {g.pids.length > 1 ? (
          <span className="text-xs text-muted tabular-nums" title={g.pids.join(', ')}>
            {`${String(g.pids.length)} processes`}
          </span>
        ) : null}
        {top === undefined ? null : (
          <code className="min-w-0 truncate text-xs" title={top.path}>
            {frameText(top)}
          </code>
        )}
      </div>
      {g.frames.length > 1 ? (
        <details>
          <summary className="cursor-pointer text-xs text-muted">{`${String(g.frames.length)} frames`}</summary>
          <pre className="overflow-x-auto text-xs">{g.frames.map(frameText).join('\n')}</pre>
        </details>
      ) : null}
    </li>
  );
}

function groupMatches(g: PyStackGroup, needle: string): boolean {
  return (
    g.threads.some((t) => t.toLowerCase().includes(needle)) ||
    g.frames.some((f) => f.name.toLowerCase().includes(needle) || f.path.toLowerCase().includes(needle))
  );
}

type Recording = Step<PyRecord> | { status: 'confirming' } | { status: 'recording'; seconds: PyspySeconds };

export function PythonFlame({ cluster, namespace, name, container, readOnly }: Target): ReactNode {
  const [step, setStep] = useState<Recording>({ status: 'idle' });
  const [seconds, setSeconds] = useState<PyspySeconds>(10);
  const record = async () => {
    setStep({ status: 'recording', seconds });
    setStep(
      await withTools(
        () => pythonRecord(cluster, namespace, name, container, seconds),
        () => planTools(cluster, namespace, name, container, 'python'),
      ),
    );
  };
  const addAndRecord = async () => {
    setStep({ status: 'running' });
    try {
      await addTools(cluster, namespace, name, container, 'python');
    } catch (error) {
      setStep({ status: 'failed', error });
      return;
    }
    await record();
  };
  const busy = step.status === 'recording' || step.status === 'running';
  return (
    <section data-python-flame="" className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="text-sm font-medium">Flame graph</h3>
        {step.status === 'done' ? <RecordPills record={step.answer} /> : null}
        <span role="group" aria-label="Duration" className="ml-auto flex gap-1">
          {PYSPY_SECONDS.map((s) => (
            <button
              key={s}
              type="button"
              data-python-flame-seconds={s}
              aria-pressed={seconds === s}
              disabled={busy}
              className={seconds === s ? btnPrimary : btnSecondary}
              onClick={() => setSeconds(s)}
            >
              {durationLabel(s)}
            </button>
          ))}
        </span>
        <button
          type="button"
          data-python-flame-record=""
          aria-label="Record flame graph"
          className={btnSecondary}
          title={readOnly ? READ_ONLY_TITLE : `py-spy record ${PYSPY_TITLE}`}
          disabled={readOnly || busy}
          onClick={() => setStep({ status: 'confirming' })}
        >
          Record
        </button>
      </div>
      {step.status === 'confirming' ? (
        <Dialog title="Flame graph" layer={KeyLayer.Confirm} onClose={() => setStep({ status: 'idle' })}>
          <div data-python-flame-confirm="" className="flex flex-col gap-3 text-sm">
            <div className="flex flex-wrap gap-2">
              <Pill neutral="normal">{`${durationLabel(seconds)} · 50 samples/s`}</Pill>
              <Pill neutral="muted" title="--nonblocking: py-spy reads the interpreter's memory without stopping it">
                not paused
              </Pill>
            </div>
            <div className={`flex justify-end gap-2 ${dialogFoot}`}>
              <button type="button" className={btnSecondary} onClick={() => setStep({ status: 'idle' })}>
                Cancel
              </button>
              <button type="button" data-python-flame-go="" className={btnPrimary} onClick={() => void record()}>
                {`Record ${durationLabel(seconds)}`}
              </button>
            </div>
          </div>
        </Dialog>
      ) : null}
      {step.status === 'running' ? <Pending what="the tool container" /> : null}
      {step.status === 'recording' ? (
        <div className="flex flex-col gap-1">
          <Pending what="the samples" />
          <Countdown seconds={step.seconds} />
        </div>
      ) : null}
      {step.status === 'tools' ? <ToolsPlan plan={step.plan} onAdd={() => void addAndRecord()} onCancel={() => setStep({ status: 'idle' })} /> : null}
      {step.status === 'failed' ? <Refusal error={step.error} onRetry={() => setStep({ status: 'confirming' })} /> : null}
      {step.status === 'done' ? (
        step.answer.samples === 0 ? (
          <p data-python-flame-none="" className="text-xs text-muted">
            No thread ran
          </p>
        ) : (
          <FlameGraph root={step.answer.root} />
        )
      ) : null}
    </section>
  );
}

function RecordPills({ record }: { record: PyRecord }): ReactNode {
  return (
    <>
      <Pill>{`${record.samples.toLocaleString('en-US')} samples`}</Pill>
      <Pill neutral="muted">{`${durationLabel(record.seconds)} · pid ${String(record.pid)}`}</Pill>
      {record.subprocesses ? <Pill neutral="muted">with children</Pill> : null}
      {record.errors > 0 ? <Pill tone="warn" title="Samples py-spy could not read">{`${String(record.errors)} errors`}</Pill> : null}
    </>
  );
}
