import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Link } from 'react-router';
import { CopyButton, Dialog, KeyLayer, Mark, btnPrimary, btnSecondary, dialogFoot, objectPath, type Level } from '@kubetower/ui';

import { KEY, applyChange, previewChange, problemCode, type Applied, type ApplyPin, type LimitCheck, type Row } from './data';

/** Where a kind's objects are, as the console's address spells them. */
const PLURAL: Readonly<Record<string, string>> = {
  Deployment: 'deployments',
  StatefulSet: 'statefulsets',
  DaemonSet: 'daemonsets',
  ReplicaSet: 'replicasets',
  CronJob: 'cronjobs',
};

type Step =
  | { at: 'closed' }
  | { at: 'checking' }
  | { at: 'ready'; seen: Applied }
  | { at: 'sending'; seen: Applied }
  | { at: 'done'; seen: Applied }
  | { at: 'failed'; code: string; message: string; seen?: Applied };

const TITLE: Readonly<Record<string, string>> = {
  apply_refused: 'Refused by the cluster',
  apply_denied: 'Not allowed to edit',
  apply_read_only: 'Read-only cluster',
  apply_changed: 'Changed since',
  suggestion_gone: 'No longer suggested',
  apply_no_change: 'Already in place',
  apply_unanswered: 'Result not known',
};

/** How long the dialog waits before it says the result is not known. A later answer is still drawn. */
const PATIENCE_MS = 60_000;

/** After these, the same dry run would answer the same. */
const FINAL: ReadonlySet<string> = new Set(['apply_denied', 'apply_read_only', 'apply_refused', 'apply_unmade', 'apply_no_change', 'suggestion_gone']);

const SAYS: Readonly<Record<string, Level>> = { apply_no_change: 'ok', apply_changed: 'warn', suggestion_gone: 'warn', apply_unanswered: 'warn' };

/**
 * One suggestion's two ways out: applied from here, or its command copied.
 *
 * Apply… makes the dry run first (`…/resources/preview`) and draws what it
 * answered: what the container asks for now, what would restart, and what may
 * put the old value back. Only then can it be applied, on the object the
 * preview was made on. The browser names the suggestion by its command and
 * never sends a value; the server recommends it again or refuses.
 */
export function ApplySuggestion({ cluster, row, readOnly }: { cluster: string; row: Row; readOnly: boolean | undefined }): ReactNode {
  const [step, setStep] = useState<Step>({ at: 'closed' });
  // Said on the row once the cluster has said it.
  const [denied, setDenied] = useState(false);
  // The dialog that asked: an answer to one closed since is dropped.
  const turn = useRef(0);
  // The object a write was sent for, for the checks that follow it.
  const sent = useRef<ApplyPin>(undefined);
  const client = useQueryClient();
  const kind = PLURAL[row.workloadKind];
  if (row.kubectl === '' || kind === undefined) {
    // "No value" is said by the row itself; a Job's template cannot change.
    return row.suggested !== '' && row.workloadKind === 'Job' ? <p className="mt-2 text-xs text-muted">No command for a Job</p> : null;
  }

  const failed = (error: unknown, seen?: Applied): void => {
    const said = problemCode(error);
    if (said === 'apply_denied') setDenied(true);
    // Sent, and what came back is not the route's: a connection cut, a proxy's own page. It may have been made.
    const lost = seen !== undefined && said === '';
    const code = lost ? 'apply_unanswered' : said;
    const message = lost ? 'No answer came back: the change may have been made.' : error instanceof Error && error.message !== '' ? error.message : 'The change could not be made.';
    setStep(seen === undefined ? { at: 'failed', code, message } : { at: 'failed', code, message, seen });
  };
  const check = async (): Promise<void> => {
    const mine = ++turn.current;
    setStep({ at: 'checking' });
    try {
      const seen = await previewChange(cluster, kind, row, sent.current);
      if (mine === turn.current) setStep({ at: 'ready', seen });
    } catch (error) {
      if (mine === turn.current) failed(error);
    }
  };
  const apply = async (seen: Applied): Promise<void> => {
    const mine = ++turn.current;
    sent.current = seen.pin;
    setStep({ at: 'sending', seen });
    const late = setTimeout(() => {
      if (mine === turn.current) failed(new Error('no answer'), seen);
    }, PATIENCE_MS);
    try {
      const done = await applyChange(cluster, kind, row, seen.pin);
      if (mine === turn.current) setStep({ at: 'done', seen: done });
    } catch (error) {
      if (mine === turn.current) failed(error, seen);
    } finally {
      clearTimeout(late);
    }
  };
  const close = (): void => {
    // Sent: what became of it is said before the dialog goes.
    if (step.at === 'sending') return;
    turn.current++;
    sent.current = undefined;
    // What was asked for may have changed: the page reads itself again.
    const stale = step.at === 'done' || (step.at === 'failed' && step.code !== 'apply_denied' && step.code !== 'apply_read_only');
    setStep({ at: 'closed' });
    if (stale) void client.invalidateQueries({ queryKey: [KEY, cluster] });
  };

  return (
    <div data-apply="" className="mt-2 flex flex-wrap items-center gap-2">
      {readOnly !== false ? null : denied ? (
        <span data-apply-denied="" className="text-xs text-muted">
          Not allowed to edit
        </span>
      ) : (
        <button type="button" className={btnSecondary} aria-label={`Apply to ${row.workload}, ${row.container}, ${row.resource}…`} onClick={() => void check()}>
          Apply…
        </button>
      )}
      <CopyButton value={row.kubectl} label="Copy command" />
      {step.at === 'closed' ? null : <Confirm cluster={cluster} kind={kind} row={row} step={step} onApply={(seen) => void apply(seen)} onCheck={() => void check()} onClose={close} />}
    </div>
  );
}

function Line({ label, children }: { label: string; children: ReactNode }): ReactNode {
  return (
    <div className="grid grid-cols-[calc(var(--spacing)*26)_minmax(0,1fr)] gap-x-3 border-b border-line/60 py-2 text-sm last:border-b-0">
      <dt className="text-muted">{label}</dt>
      <dd className="min-w-0 wrap-anywhere">{children}</dd>
    </div>
  );
}

function Said({ level, children }: { level: Level; children: ReactNode }): ReactNode {
  return (
    <span className="flex items-start gap-1.5">
      <span className="flex h-5 shrink-0 items-center">
        <Mark level={level} size={13} />
      </span>
      <span className="min-w-0">{children}</span>
    </span>
  );
}

const pods = (n: number): string => `${String(n)} ${n === 1 ? 'pod' : 'pods'}`;

/** What replaces the pods, in the workload's own strategy. */
function Restarts({ seen }: { seen: Applied }): ReactNode {
  switch (seen.restart) {
    case 'rolling':
      return seen.pods === 0 ? (
        'No pod'
      ) : (
        <Said level="warn">
          <strong>{pods(seen.pods)}</strong>, rolling
        </Said>
      );
    case 'recreate':
      return seen.pods === 0 ? (
        'No pod'
      ) : (
        <Said level="warn">
          <strong>{pods(seen.pods)}</strong>, all stopped at once
        </Said>
      );
    case 'on-delete':
      return 'Each pod once it is deleted';
    case 'next-run':
      return 'No pod, from the next run on';
    case 'paused':
      return 'Once the rollout is resumed';
    default:
      return 'No pod, new ones only';
  }
}

/** The limits the new pods break: the cluster takes the change and refuses them. */
function Limits({ limits }: { limits: LimitCheck }): ReactNode {
  if (limits.broken.length === 0 && limits.unread === '') return null;
  return (
    <Line label="LimitRange">
      <ul data-limits="" className="flex flex-col gap-1.5">
        {limits.broken.map((b) => (
          <li key={`${b.limitRange} ${b.container} ${b.says}`}>
            <Said level="bad">
              <strong>{b.limitRange}</strong> <span className="text-muted">{b.container === '' ? 'whole pod' : b.container}</span>
              <span className="block">{b.says}</span>
            </Said>
          </li>
        ))}
        {limits.unread === '' ? null : (
          <li>
            <Said level="warn">Not checked: {limits.unread}</Said>
          </li>
        )}
      </ul>
    </Line>
  );
}

function Confirm({
  cluster,
  kind,
  row,
  step,
  onApply,
  onCheck,
  onClose,
}: {
  cluster: string;
  kind: string;
  row: Row;
  step: Exclude<Step, { at: 'closed' }>;
  onApply: (seen: Applied) => void;
  onCheck: () => void;
  onClose: () => void;
}): ReactNode {
  const seen = step.at === 'checking' ? undefined : step.seen;
  const title = step.at === 'done' ? (step.seen.limits.broken.length > 0 ? 'Applied, new pods refused' : 'Applied') : step.at === 'failed' ? (TITLE[step.code] ?? 'Not applied') : 'Apply this suggestion';
  const resource = row.resource.split(' ')[0] ?? row.resource;
  const again = step.at === 'failed' && !FINAL.has(step.code);
  const restarts = seen !== undefined && (seen.restart === 'rolling' || seen.restart === 'recreate') && seen.pods > 0;
  const body = useRef<HTMLDivElement>(null);
  // The button pressed may be gone or off with the step: the keyboard stays in the dialog.
  useEffect(() => {
    const at = document.activeElement;
    if (at === null || at === document.body || at.matches(':disabled')) body.current?.focus();
  }, [step.at]);
  return (
    <Dialog title={title} layer={KeyLayer.Confirm} onClose={onClose} showClose={step.at !== 'sending'}>
      <div ref={body} tabIndex={-1} className="outline-none" data-apply-step={step.at} aria-busy={step.at === 'checking' || step.at === 'sending'}>
        <dl>
          <Line label={row.workloadKind}>
            <strong>{row.workload}</strong> <span className="text-muted">{row.namespace}</span>
          </Line>
          <Line label="Container">{row.container}</Line>
          {seen === undefined ? (
            <Line label={resource}>
              {step.at === 'failed' && step.code === 'apply_no_change' ? null : (
                <>
                  <span className="text-muted">{row.current}</span> →{' '}
                </>
              )}
              <strong>{row.suggested}</strong>
            </Line>
          ) : (
            seen.changes.map((c) => (
              <Line key={c.field} label={`${resource} ${c.field}`}>
                <span className="text-muted">{c.from}</span> → <strong>{c.to}</strong>
              </Line>
            ))
          )}
          {seen === undefined || step.at === 'failed' ? null : (
            <Line label="Restarts">
              <Restarts seen={seen} />
            </Line>
          )}
          {seen === undefined || step.at === 'failed' ? null : <Limits limits={seen.limits} />}
          {seen === undefined || seen.managedBy === '' || step.at === 'failed' ? null : (
            <Line label="Managed by">
              <Said level="warn">
                {seen.managedBy} <strong>{seen.managerName}</strong>, may put the old value back
              </Said>
            </Line>
          )}
          {step.at === 'done' ? null : (
            <Line label={step.at === 'failed' && seen !== undefined ? 'Change' : 'Dry run'}>
              {step.at === 'checking' ? (
                <span role="status">
                  <Said level="busy">Checking</Said>
                </span>
              ) : step.at === 'failed' ? (
                <span role="alert">
                  <Said level={SAYS[step.code] ?? 'bad'}>{step.message}</Said>
                </span>
              ) : (
                <Said level="ok">Accepted</Said>
              )}
            </Line>
          )}
        </dl>
        {step.at === 'done' ? null : (
          <div className="mt-3 flex items-start gap-2 rounded-md border border-line bg-panel-2 p-2">
            <code className="min-w-0 flex-1 font-mono text-2xs wrap-anywhere">{row.kubectl}</code>
            <CopyButton value={row.kubectl} label="Copy" />
          </div>
        )}
        <div className={`flex flex-wrap justify-end gap-2 ${dialogFoot}`}>
          <button type="button" className={btnSecondary} disabled={step.at === 'sending'} onClick={onClose}>
            {step.at === 'done' || step.at === 'failed' ? 'Close' : 'Cancel'}
          </button>
          {step.at === 'ready' || step.at === 'sending' ? (
            <button type="button" className={btnPrimary} disabled={step.at === 'sending'} onClick={() => onApply(step.seen)}>
              {restarts ? `Apply, restart ${pods(step.seen.pods)}` : 'Apply'}
            </button>
          ) : null}
          {again ? (
            <button type="button" className={btnPrimary} onClick={onCheck}>
              Check again
            </button>
          ) : null}
          {step.at === 'done' ? (
            <Link className={btnPrimary} to={objectPath({ cluster, kind, namespace: row.namespace, name: row.workload })}>
              Open {row.workloadKind}
            </Link>
          ) : null}
        </div>
      </div>
    </Dialog>
  );
}
