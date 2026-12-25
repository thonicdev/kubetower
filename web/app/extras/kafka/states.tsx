import type { ReactNode } from 'react';
import type { UseQueryResult } from '@tanstack/react-query';
import { CopyButton, Failure, Pill, formatClock } from '@kubetower/ui';

import { KafkaProblem, type Source, type Summary, type Unread } from './data';

/** What an administrator grants for a person to read the operator's
 *  resources: Kubernetes' own view role does not. */
export const GRANT = `apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: kafka-reader
rules:
  - apiGroups: [kafka.strimzi.io]
    resources: [kafkas, kafkanodepools, kafkatopics, kafkausers]
    verbs: [get, list]
  - apiGroups: [apiextensions.k8s.io]
    resources: [customresourcedefinitions]
    verbs: [get, list]`;

/** Not there, not readable, or not answered: three drawings, never one as
 *  another. */
export function Problem({ error, onRetry, action }: { error: unknown; onRetry?: () => void; action?: ReactNode }): ReactNode {
  if (!(error instanceof KafkaProblem) || error.kind === 'failure') return <Failure error={error} onRetry={onRetry} />;
  const refused = error.kind === 'refusal';
  return (
    <section
      className={`flex flex-col gap-2 rounded-lg border px-4 py-3 text-sm ${refused ? 'border-warn/45 bg-warn/10' : 'border-line bg-panel'}`}
      data-state={refused ? 'refused' : 'absent'}
      data-code={error.code}
    >
      <p className="font-medium" title={error.detail}>
        {error.message}
      </p>
      {error.code === 'list_forbidden' ? (
        <div className="flex items-start gap-2">
          <pre className="min-w-0 flex-1 overflow-x-auto rounded border border-line bg-bg p-2 text-xs">{GRANT}</pre>
          <CopyButton value={GRANT} label="Copy the ClusterRole" />
        </div>
      ) : null}
      {action === undefined ? null : <div className="flex">{action}</div>}
    </section>
  );
}

/** A refresh that failed under data read before it: the data stays, marked with
 *  the time it was read at. */
export function Stale({ query: q }: { query: UseQueryResult<unknown> }): ReactNode {
  if (!q.isError || q.data === undefined) return null;
  const hint = q.error instanceof KafkaProblem ? q.error.detail : undefined;
  return (
    <p className="flex flex-wrap items-center gap-2 text-xs text-warn" role="status" data-stale="" title={hint}>
      <Pill tone="warn">Old: read at {formatClock(new Date(q.dataUpdatedAt))}</Pill>
      <span>Refresh failed: {q.error.message}</span>
    </p>
  );
}

/** Why each broker gave nothing: three of them, and how many more. */
export function brokerNotes(unread: readonly { id: number | string; why: Unread }[]): string[] {
  const said = unread.slice(0, 3).map((b) => {
    const name = `Broker ${String(b.id)}`;
    const hint = unreadHint(b.why);
    return hint.startsWith(`${name} `) ? hint : `${name}: ${hint}`;
  });
  return unread.length > 3 ? [...said, `+${String(unread.length - 3)} brokers not read`] : said;
}

/** One line for each secondary read that was cut short, refused or failed. */
export function Notes({ notes }: { notes: readonly (string | undefined)[] }): ReactNode {
  const list = notes.filter((n): n is string => n !== undefined && n !== '');
  if (list.length === 0) return null;
  return (
    <ul className="flex flex-col gap-0.5 text-xs text-warn" data-notes="">
      {list.map((n) => (
        <li key={n}>{n}</li>
      ))}
    </ul>
  );
}

export function noteOf(what: string, s: Source): string | undefined {
  if (s.state === 'absent' || (s.state === 'read' && s.complete)) return undefined;
  return `${what}: ${s.note ?? s.state}`;
}

/** One line for the lists of a cluster that hold only their first entries. */
export const cutNote = (s: Summary) => (s.cut === undefined ? undefined : `Not all listed: ${s.cut.join(', ')}`);

export const unreadHint = (u: Unread) => (u.detail === undefined ? u.message : `${u.message} ${u.detail}`);
