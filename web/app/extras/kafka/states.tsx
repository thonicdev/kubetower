import type { ReactNode } from 'react';
import { CopyButton, Failure } from '@kubetower/ui';

import { KafkaProblem, type Source, type Unread } from './data';

/** What an administrator grants for a person to read the operator's
 *  resources: Kubernetes' own view role does not. */
export const GRANT = `apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: kafka-reader
rules:
  - apiGroups: [kafka.strimzi.io]
    resources: [kafkas, kafkanodepools, kafkatopics]
    verbs: [get, list]
  - apiGroups: [apiextensions.k8s.io]
    resources: [customresourcedefinitions]
    verbs: [get, list]`;

/** Not there, not readable, or not answered: three drawings, never one as
 *  another. */
export function Problem({ error, onRetry }: { error: unknown; onRetry?: () => void }): ReactNode {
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
    </section>
  );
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

export const unreadHint = (u: Unread) => (u.detail === undefined ? u.message : `${u.message} ${u.detail}`);
