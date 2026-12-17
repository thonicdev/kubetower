import { useQuery } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { btnSecondary, type ExtensionSettingsStatusProps } from '@kubetower/ui';

import { KEY, getStatus } from './data';
import { CollectorChecks, CollectorSource, InstallCommands, collectorLabel, given, sentence } from './InstallCollector';

/**
 * The collector's standing on this cluster, in KubeCron's tile on the Settings
 * page: found or not, its Secret, reached, its token -
 * with where each value came from - and, where there is none, the commands that
 * install one. Read again after each save of the tile's
 * settings (`revision`), and on Recheck.
 */
export default function CollectorStatus({ cluster, revision }: ExtensionSettingsStatusProps): ReactNode {
  const status = useQuery({
    queryKey: [KEY, 'status', cluster, revision],
    queryFn: ({ signal }) => getStatus(cluster, signal),
    retry: false,
  });
  const recheck = (
    <button
      type="button"
      onClick={() => void status.refetch()}
      disabled={status.isFetching}
      className={`self-start ${btnSecondary}`}
    >
      {status.isFetching ? 'Checking…' : 'Recheck'}
    </button>
  );
  if (status.isPending) {
    return <p className="text-xs text-muted">Looking for the collector…</p>;
  }
  if (status.isError) {
    return (
      <div className="flex flex-col gap-1" data-collector-status="error">
        <p role="alert" className="text-xs text-bad">
          The collector&apos;s standing could not be read: {status.error instanceof Error ? status.error.message : 'no reason was given'}
        </p>
        {recheck}
      </div>
    );
  }
  const state = status.data;
  // A short label; the route's sentence is its tooltip.
  // Not read: the pages' own label, so one state reads one way.
  // Found and not asked, where there is no CronJob to ask about: `where` is the
  // collector that answered, so only its check names it.
  const found = state.checks?.find((one) => one.step === 'collector' && one.state === 'ok')?.value;
  const unasked = state.state === 'ok' && given(state.where) === undefined && given(found) !== undefined;
  const headline = unasked
    ? `Collector: ${found} · not asked`
    : state.state === 'ok'
      ? `Collector: ${given(state.where) ?? 'read'}`
      : collectorLabel(state);
  const why = state.detail === undefined || state.detail === '' ? undefined : sentence(state.detail);
  return (
    <section className="flex flex-col gap-1 border-t border-line pt-2" data-collector-status={state.state} aria-label="KubeCron collector">
      <p
        className={`text-xs ${state.state === 'ok' && !unasked ? 'text-ok' : unasked || state.state === 'absent' ? 'text-muted' : 'text-warn'}`}
        data-collector-headline=""
        title={why}
      >
        {headline}
        {why === undefined ? null : <span className="sr-only">: {why}</span>}
      </p>
      <CollectorChecks state={state} cluster={cluster} />
      <CollectorSource state={state} />
      {state.state === 'absent' ? <InstallCommands cluster={cluster} /> : null}
      {recheck}
    </section>
  );
}
