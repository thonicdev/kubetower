import type { ReactNode } from 'react';

import { ApiError } from '../api';
import { Pill } from './Pill';

/**
 * Who said no to a write, in a word, by the code the server answered with: a
 * problem's `code` on a preview or an act, a `reason.code` on a row.
 *
 * A code that is not here has no word, and is drawn as the failure it is.
 */
const WORDS: Readonly<Record<string, string>> = {
  quota_exceeded: 'Quota',
  admission_denied: 'Policy',
  pod_security: 'Pod Security',
  disruption_budget: 'Disruption budget',
  rbac_denied: 'Missing right',
  verb_denied: 'Missing right',
  rbac_not_in_profile: 'Not in this profile',
  write_refused: 'Refused',
  not_found: 'Refused',
  conflict: 'Refused',
  cluster_error: 'Cluster error',
};

/** The word for a code, or nothing for a code that has none. */
export function refusalWord(code: string | undefined): string | undefined {
  return code === undefined || !Object.hasOwn(WORDS, code) ? undefined : WORDS[code];
}

/** That word as a badge: orange for a refusal, red for a cluster that failed,
 *  where nobody said no. */
export function RefusalWord({ code }: { code: string | undefined }): ReactNode {
  const word = refusalWord(code);
  return word === undefined ? null : <Pill tone={code === 'cluster_error' ? 'bad' : 'warn'}>{word}</Pill>;
}

/**
 * A write that was not made: who refused it, and the cluster's sentence under
 * it. Any other failure is its message alone, in red.
 *
 * It takes the error and not its message, so the word can never be the one of
 * an earlier failure.
 */
export function WriteRefused({ error }: { error: Error | string }): ReactNode {
  const message = typeof error === 'string' ? error : error.message;
  const code = error instanceof ApiError ? error.code : undefined;
  if (refusalWord(code) === undefined) {
    return (
      <p role="alert" className="min-w-0 text-xs wrap-anywhere whitespace-pre-wrap text-bad">
        {message}
      </p>
    );
  }
  return (
    <div role="alert" data-write-refused={code} className="flex min-w-0 flex-col items-start gap-1 text-xs">
      <RefusalWord code={code} />
      <p className="max-w-full min-w-0 wrap-anywhere whitespace-pre-wrap text-muted">{message}</p>
    </div>
  );
}
