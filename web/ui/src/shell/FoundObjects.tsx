import { useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { Link } from 'react-router';

import { findObjectsQuery, type Found, type ValueResult } from '../api';
import { Icon } from '../components/Icon';
import { useDebounced } from '../components/useDebounced';
import { focusRingInside } from '../focus';
import { glyphForKind } from './kindGlyph';

/** Below this the server refuses the question: one letter matches a cluster. */
const SHORTEST = 2;
/** Longer than a list's box waits: one search is a dozen reads. */
const SETTLE_MS = 400;

/**
 * The question a term is answered from: itself, or a shorter one already
 * answered whole. Every name holding `ledger` is among those holding `led`, so
 * where that answer is in hand and nothing was cut from it or left unread, the
 * rest of the word is narrowed here and the cluster is not asked again.
 */
export function questionFor(client: QueryClient, cluster: string, term: string): string {
  for (let length = SHORTEST; length < term.length; length++) {
    const shorter = findObjectsQuery(cluster, term.slice(0, length));
    const held = client.getQueryState<ValueResult<Found>>(shorter.queryKey);
    const answer = held?.data;
    if (
      held !== undefined &&
      Date.now() - held.dataUpdatedAt < shorter.staleTime &&
      answer?.state === 'ok' &&
      !answer.data.more &&
      answer.data.notRead.length === 0
    ) {
      return term.slice(0, length);
    }
  }
  return term;
}

/** What the search for `term` has to say so far; undefined where nothing is
 *  asked: a term too short, or `off`. */
interface FoundNow {
  /** The answer in hand, or undefined before one. */
  readonly answer: ValueResult<Found> | undefined;
  readonly items: Found['items'];
  readonly failed: boolean;
  readonly waiting: boolean;
}

/** One search, for whoever draws a part of it: the menu's line about its kinds
 *  and the objects under them read the same answer, asked for once. */
export function useFoundObjects(cluster: string, term: string, off = false): FoundNow | undefined {
  const needle = term.trim().toLowerCase();
  const settled = useDebounced(needle, SETTLE_MS);
  const client = useQueryClient();
  const ready = !off && needle.length >= SHORTEST && settled.length >= SHORTEST;
  const question = ready ? questionFor(client, cluster, settled) : '';
  const search = useQuery({ ...findObjectsQuery(cluster, question), enabled: ready });
  if (off || needle.length < SHORTEST) return undefined;

  const answer = needle.includes(question) && ready ? search.data : undefined;
  const failed = search.isError || (answer !== undefined && answer.state !== 'ok');
  const found = answer?.state === 'ok' ? answer.data : undefined;
  return {
    answer,
    items: (found?.items ?? []).filter((item) => item.ref.text.toLowerCase().includes(needle)),
    failed,
    waiting: !failed && (found === undefined || settled !== needle),
  };
}

/**
 * The objects whose name holds what is typed in the box, under the kinds.
 *
 * The rows are links with a `data-kind`, so the box's keyboard walks and
 * follows them as it does the kinds. What is drawn is always narrowed to the
 * term on screen: an answer to an earlier one never puts a wrong row under
 * Enter.
 */
export function FoundObjects({ cluster, term }: { cluster: string; term: string }): ReactNode {
  const now = useFoundObjects(cluster, term);
  if (now === undefined) return null;
  const { answer, items, failed, waiting } = now;
  const found = answer?.state === 'ok' ? answer.data : undefined;
  const unread = found?.notRead ?? [];

  return (
    <section aria-label="Objects" data-found="" className="border-t border-line py-2">
      <h2 className="px-3 pb-1 text-sm font-semibold">Objects</h2>
      <ul>
        {items.map((item) => (
          <li key={`${item.kind}/${item.namespace ?? ''}/${item.ref.text}`}>
            <Link
              to={item.ref.href ?? ''}
              data-kind={item.kind}
              data-object={item.ref.text}
              title={[item.label, item.namespace, item.ref.text].filter((part) => part !== undefined).join(' / ')}
              className={`mx-2 flex items-start gap-2 rounded-md px-2 py-1 text-sm text-muted hover:bg-panel-2 ${focusRingInside}`}
            >
              <span className="flex h-5 items-center">
                <Icon name={glyphForKind(item.kind)} />
              </span>
              <span className="min-w-0">
                {/* Whole, on two lines if need be: the end of a pod's name is what
                    tells it from the one above. */}
                <span className="block wrap-anywhere text-fg">{item.ref.text}</span>
                <span className="block truncate text-2xs">
                  {item.namespace === undefined ? item.label : `${item.label} · ${item.namespace}`}
                </span>
              </span>
            </Link>
          </li>
        ))}
      </ul>
      <div role="status" className="px-3 text-xs text-muted">
        {waiting ? <p>Searching…</p> : null}
        {failed ? (
          <p className="text-warn" title={answer !== undefined && answer.state !== 'ok' ? answer.reason?.message : undefined}>
            The search failed
          </p>
        ) : null}
        {!waiting && !failed && items.length === 0 ? <p>No object matches</p> : null}
        {found?.more === true ? <p className="text-warn">More match than are shown</p> : null}
        <Unread said="Not searched" kinds={unread.filter((kind) => kind.partial !== true)} />
        <Unread said="Not fully searched" kinds={unread.filter((kind) => kind.partial === true)} />
      </div>
    </section>
  );
}

function Unread({ said, kinds }: { said: string; kinds: Found['notRead'] }): ReactNode {
  if (kinds.length === 0) return null;
  return (
    <p className="text-warn" title={kinds.map((kind) => `${kind.label}: ${kind.reason.message}`).join('\n')}>
      {said}: {kinds.map((kind) => kind.label).join(', ')}
    </p>
  );
}
