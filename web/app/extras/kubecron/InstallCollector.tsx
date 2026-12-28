import type { ReactNode } from 'react';
import { CopyButton, ExtraSettingsLink, focusRing } from '@kubetower/ui';

import { KEY, type CollectorCheck, type CollectorState } from './data';

/**
 * The KubeCron collector where it is not read: one per cluster, and what the
 * run history comes from.
 *
 * **No collector is the ordinary case and not an error.** The verdicts need
 * nothing; what is missing is history. So the pages and the object tab draw a
 * short state and a button (`CollectorNotice`), and everything needed to
 * install one is in KubeCron's window in Settings (`InstallCommands`).
 */

export const COLLECTOR_REPO = 'https://github.com/schmitech-fr/kubecron';

/** The name the server gives the cluster it runs in (`InClusterContext`),
 *  which is no context of anybody's kubeconfig. */
const IN_CLUSTER = 'in-cluster';

/** A value as one word of a POSIX shell: as it is where nothing in it is
 *  special, else between single quotes. */
export function shellWord(value: string): string {
  return /^[\w@%+=:,./-]+$/.test(value) ? value : `'${value.replaceAll("'", "'\\''")}'`;
}

/** A value as Helm's `--set-string` reads it back whole: a comma would start
 *  another value, a backslash escapes, and a leading brace opens a list. */
function helmValue(value: string): string {
  return value.replace(/[\\,]/g, '\\$&').replace(/^\{/, '\\{');
}

/** The option naming the cluster's own context, so that a copied command never
 *  lands on whichever cluster the terminal happens to be on. */
function onContext(option: string, cluster: string): string {
  return cluster === IN_CLUSTER ? '' : ` ${option} ${shellWord(cluster)}`;
}

/**
 * The chart's own install, in server mode. `image.tag=main` because the chart's
 * default tag (its appVersion) has no published image yet; drop it the day the
 * project publishes release images.
 */
export function installCommand(cluster: string): string {
  return [
    `git clone ${COLLECTOR_REPO}.git`,
    'helm install kubecron kubecron/charts/kubecron \\',
    ` ${onContext('--kube-context', cluster)} -n kubecron --create-namespace \\`,
    '  --set mode=server \\',
    `  --set-string clusterID=${shellWord(helmValue(cluster))} \\`,
    '  --set api.token="$(openssl rand -hex 32)" \\',
    '  --set image.tag=main',
  ].join('\n');
}

/** What lists the collector's Service once it is installed. */
export function checkCommand(cluster: string): string {
  return `kubectl${onContext('--context', cluster)} get svc -A -l kubecron.io/collector=true`;
}

const MARK: Record<CollectorCheck['state'], { mark: string; tone: string; said: string }> = {
  ok: { mark: '✓', tone: 'text-ok', said: 'ok' },
  skipped: { mark: '–', tone: 'text-muted', said: 'not needed' },
  missing: { mark: '✕', tone: 'text-warn', said: 'not found' },
  several: { mark: '!', tone: 'text-warn', said: 'several' },
  denied: { mark: '✕', tone: 'text-bad', said: 'refused' },
  refused: { mark: '✕', tone: 'text-bad', said: 'refused' },
  failed: { mark: '✕', tone: 'text-bad', said: 'failed' },
  // Not a failure: the marking holds, and nothing in Settings lifts it.
  read_only: { mark: '⊘', tone: 'text-warn', said: 'read-only cluster' },
  unlisted: { mark: '✕', tone: 'text-warn', said: 'none you may list' },
  unset: { mark: '✕', tone: 'text-warn', said: 'not set' },
};

/** Whether a check was stopped by the cluster's read-only marking. */
function readOnlyCheck(state: CollectorState): boolean {
  return state.checks?.some((one) => one.state === 'read_only') === true;
}

const STEP: Record<CollectorCheck['step'], string> = {
  collector: 'Collector',
  secret: 'Token Secret',
  reach: 'Reached',
  token: 'Token',
};

const SOURCE: Record<NonNullable<CollectorCheck['source']>, string> = {
  environment: 'environment',
  setting: 'this cluster’s setting',
  default: 'default',
};

/** A check's short value: what was looked for when the route names it, and
 *  the outcome in a word or two unless it is plain ok. */
export function checkValue(one: CollectorCheck): string {
  const said = (MARK[one.state] ?? MARK.failed).said;
  if (one.value === undefined || one.value === '') return said;
  return one.state === 'ok' ? one.value : `${one.value} · ${said}`;
}

/**
 * Each step of finding and reading the collector, one line each: a mark, the
 * step, and a short value - the Service or Secret looked for, or the outcome
 * in a word. The route's sentence is the row's tooltip, and read out to a
 * screen reader. Where a value came from - the environment, this cluster's
 * setting or the default - is said beside it.
 */
export function CollectorChecks({ state, cluster }: { state: CollectorState; cluster?: string }): ReactNode {
  const checks = state.checks ?? [];
  if (checks.length === 0) return null;
  return (
    <ul className="flex flex-col gap-1 text-xs" data-collector-checks="">
      {checks.map((one, i) => {
        const mark = MARK[one.state] ?? MARK.failed;
        const said = sentence(one.detail);
        return (
          <li
            key={`${one.step}-${i}`}
            className="flex items-baseline gap-2"
            data-check={one.step}
            data-check-state={one.state}
            title={said === '' ? undefined : said}
          >
            <span
              aria-hidden="true"
              className={`w-3 shrink-0 text-center ${mark.tone}`}
              data-check-mark=""
              title={one.state === 'read_only' ? `Read-only cluster${cluster === undefined ? '' : `: ${cluster}`}` : undefined}
            >
              {mark.mark}
            </span>
            <span className="w-24 shrink-0 text-muted">{STEP[one.step] ?? one.step}</span>
            <span className="min-w-0 flex-1 break-words">
              <span data-check-value="">{checkValue(one)}</span>
              {said === '' ? null : <span className="sr-only">: {said}</span>}
              {one.source === undefined ? null : (
                <span className="ml-1 text-muted" data-check-source={one.source}>
                  ({SOURCE[one.source] ?? one.source})
                </span>
              )}
            </span>
          </li>
        );
      })}
    </ul>
  );
}

/**
 * A collector that is not read, as a short label: none, none the person may
 * list, not found where it was named, its variable not set, invalid settings, read-only, several (naming each labelled Service) or
 * not read.
 *
 * One function for the pages, the object tab and the Settings tile's headline:
 * each once had its own chain, and the same cluster read "several · a/…, b/…"
 * on one screen and "not read" on the other.
 */
export function collectorLabel(state: CollectorState): string {
  if (state.state === 'absent') {
    const named = given(state.configured) ?? given(state.checks?.find((one) => one.step === 'collector' && one.state === 'missing')?.value);
    if (named !== undefined) return `Collector: not found · ${named}`;
    const unset = state.checks?.find((one) => one.state === 'unset');
    if (unset !== undefined) return `Collector: ${given(unset.value) ?? 'its variable'} not set`;
    return state.checks?.some((one) => one.state === 'unlisted') === true ? 'No collector you may list' : 'No collector';
  }
  if (state.state === 'misconfigured') return 'Collector: invalid settings';
  if (readOnlyCheck(state)) return 'Collector: read-only cluster';
  if (state.candidates !== undefined && state.candidates.length > 0) {
    return `Collector: several · ${state.candidates.join(', ')}`;
  }
  return 'Collector: not read';
}

/** A cluster that simply has no collector: the ordinary case, said in gray. */
export const collectorIsMissed = (state: CollectorState): boolean => state.state !== 'ok' && !collectorLabel(state).startsWith('No collector');

/** What stopped a collector whose label does not say it: the step, by what it
 *  looked for, or the route's own words where the step names nothing (the
 *  settings, the tunnel, the token) and where no step failed (a collector that
 *  answered what this build cannot use).
 *
 *  **The step that stopped it is the one whose sentence is the state's.** A
 *  step can fail and stop nothing - a token's Secret that is not there, for a
 *  collector that may want none - and is then never the cause. */
function stoppedBy(state: CollectorState): string | undefined {
  if (state.state === 'absent' || readOnlyCheck(state) || (state.candidates ?? []).length > 0) return undefined;
  const detail = given(state.detail);
  const stop = state.checks?.find((one) => one.state !== 'ok' && one.state !== 'skipped' && one.detail === detail);
  if (stop === undefined || given(stop.value) === undefined) return detail;
  return `${STEP[stop.step] ?? stop.step} ${checkValue(stop)}`;
}

/**
 * Where the history would be, when no collector is read: the state and what
 * stopped it in one line, and the button to KubeCron's window in Settings,
 * where the install commands, the settings and every check are. The route's
 * sentence is the line's tooltip.
 */
export function CollectorNotice({ cluster, state }: { cluster: string; state: CollectorState }): ReactNode {
  if (state.state === 'ok') return null;
  const reason = stoppedBy(state);
  const line = [collectorLabel(state), reason].filter(Boolean).join(' · ');
  const detail = given(state.detail);
  const why = detail === undefined ? undefined : sentence(detail);
  return (
    <div className="flex flex-wrap items-center gap-2 text-sm" data-collector={state.state}>
      <span className={`min-w-0 break-words ${collectorIsMissed(state) ? 'text-warn' : 'text-muted'}`} title={why} data-collector-line="">
        {line}
        {why === undefined || reason === detail ? null : <span className="sr-only">: {why}</span>}
      </span>
      {/* A read-only cluster is not something Settings can change. */}
      {readOnlyCheck(state) ? null : <ExtraSettingsLink cluster={cluster} extra={KEY} label="KubeCron" />}
    </div>
  );
}

/** A value the route sent, or undefined where it sent none or an empty one. */
export function given(value: string | undefined): string | undefined {
  return value === undefined || value === '' ? undefined : value;
}

/**
 * How the collector was reached, in short tokens: how it was found, the
 * Service, and the token. Empty where the route said none of them.
 *
 * **An empty string is no value**, at every token: a `where` of `""` falls back
 * to the collector check's value (`??` alone keeps the `""`), and a Secret
 * whose value is `""` is no token rather than "token " with nothing after it.
 */
export function sourceTokens(state: CollectorState): string {
  const step = (name: CollectorCheck['step']) => state.checks?.find((one) => one.step === name);
  const where = given(state.where) ?? given(step('collector')?.value);
  const secret = step('secret');
  const value = given(secret?.value);
  const token = secret?.state === 'skipped' ? 'no token' : value === undefined ? undefined : `token ${value}`;
  const via = state.via === 'label' ? 'by label' : state.via === 'configuration' ? 'configured' : undefined;
  return [via, where, token].filter((t): t is string => t !== undefined).join(' · ');
}

/** How the collector was reached, when the route says: short tokens on screen,
 *  the route's sentence as their tooltip. Nothing where there is no token to
 *  draw: a placeholder word on its own says nothing. */
export function CollectorSource({ state, className }: { state: CollectorState; className?: string }): ReactNode {
  if (state.source === undefined || state.state === 'absent') return null;
  const tokens = sourceTokens(state);
  if (tokens === '') return null;
  const why = sentence(state.source);
  return (
    <p data-collector-source={state.via ?? ''} className={className ?? 'text-xs text-muted'} title={why}>
      {tokens}
      <span className="sr-only">: {why}</span>
    </p>
  );
}

/** The route's sentence as the opening of a paragraph: Go writes it lower-case
 *  and unterminated, to sit inside other sentences. */
export function sentence(text: string): string {
  const t = text.trim();
  if (t === '') return t;
  const capital = t.charAt(0).toUpperCase() + t.slice(1);
  return /[.!?]$/.test(capital) ? capital : `${capital}.`;
}

/** Installing the collector on this cluster: the commands, each to copy, and
 *  the project they come from. */
export function InstallCommands({ cluster }: { cluster: string }): ReactNode {
  return (
    <div className="flex flex-col gap-2 text-xs" data-collector-install="">
      <Command label="Install" name="install" value={installCommand(cluster)} />
      <Command label="Check" name="check" value={checkCommand(cluster)} />
      <p className="flex gap-2">
        <span className="text-muted">Project</span>
        <a href={COLLECTOR_REPO} target="_blank" rel="noreferrer" className={`min-w-0 break-words text-accent hover:underline ${focusRing}`}>
          {COLLECTOR_REPO.replace('https://', '')}
        </a>
      </p>
    </div>
  );
}

function Command({ label, name, value }: { label: string; name: string; value: string }): ReactNode {
  return (
    <div className="flex flex-col gap-1" data-command={name}>
      <span className="text-muted">{label}</span>
      <div className="flex items-start gap-2">
        <pre className="min-w-0 flex-1 overflow-x-auto rounded-md border border-line bg-panel-2 p-2 font-mono text-xs">{value}</pre>
        <CopyButton value={value} label={`Copy the ${name} command`} />
      </div>
    </div>
  );
}
