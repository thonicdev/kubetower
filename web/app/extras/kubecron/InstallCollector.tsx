import type { ReactNode } from 'react';
import { Link } from 'react-router';
import { CopyButton } from '@kubetower/ui';

import type { CollectorCheck, CollectorState } from './data';

import howItWorks from './assets/how-it-works.svg';
import pageWithHistory from './assets/page-with-history.png';

/**
 * What to install before the history columns can fill: the KubeCron collector,
 * one per cluster. Drawn where somebody meets the absence, on this page, rather
 * than in a document they would have to know to look for.
 *
 * **No collector is the ordinary case and not an error.** The verdicts above
 * this panel need nothing; what is missing is history, and the panel says so in
 * those words rather than in a warning color.
 */

export const COLLECTOR_REPO = 'https://github.com/schmitech-fr/kubecron';

/**
 * The chart's own install, in server mode. `image.tag=main` because the chart's
 * default tag (its appVersion) has no published image yet; drop it the day the
 * project publishes release images.
 */
export function installCommand(cluster: string): string {
  return [
    `git clone ${COLLECTOR_REPO}.git`,
    'helm install kubecron kubecron/charts/kubecron -n kubecron --create-namespace \\',
    '  --set mode=server \\',
    `  --set clusterID=${cluster} \\`,
    '  --set api.token="$(openssl rand -hex 32)" \\',
    '  --set image.tag=main',
  ].join('\n');
}

const CHECK = 'kubectl get svc -A -l kubecron.io/collector=true';

/** Where this cluster's collector is set: the Settings page's Extra tab, on
 *  this cluster. */
export function settingsHref(cluster: string): string {
  return `/settings/extra?cluster=${encodeURIComponent(cluster)}`;
}

export function SettingsLink({ cluster }: { cluster: string }): ReactNode {
  return (
    <Link to={settingsHref(cluster)} className="underline" data-collector-settings="">
      Settings › Extra › KubeCron
    </Link>
  );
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

/** Where the collector is set, for the tooltip of the Settings link. */
export const SETTINGS_TITLE =
  "Where the collector and its token are: set there, with no restart. The deployment's KT_KUBECRON_COLLECTOR and KT_KUBECRON_TOKEN_SECRET, where set, win over it.";

/**
 * What a collector that is not read needs from the person, under the sentence
 * that says why: each step, and where to set it - the cluster's settings, or
 * the deployment's variables when they are what decided. The install for none.
 */
export function CollectorHelp({ cluster, state }: { cluster: string; state: CollectorState }): ReactNode {
  if (state.state === 'absent') {
    const fromEnvironment = state.checks?.some((one) => one.step === 'collector' && one.source === 'environment') === true;
    return (
      <InstallCollector
        cluster={cluster}
        detail={state.detail}
        configured={state.configured}
        fromEnvironment={fromEnvironment}
      />
    );
  }
  if (state.state === 'ok') return null;
  return (
    <section data-collector-help={state.state} className="flex flex-col gap-2 rounded-lg border border-line bg-panel-2 p-4 text-sm">
      <CollectorChecks state={state} cluster={cluster} />
      {/* A read-only cluster is not something Settings can change. */}
      {readOnlyCheck(state) ? null : (
        <p className="text-xs text-muted" data-collector-where="" title={SETTINGS_TITLE}>
          <SettingsLink cluster={cluster} />
          <span className="sr-only">: {SETTINGS_TITLE}</span>
        </p>
      )}
    </section>
  );
}

/** A short label on screen, the route's sentence as its tooltip and read out
 *  to a screen reader. */
function Short({ label, why, tone, data }: { label: string; why: string; tone: string; data: Record<string, string> }): ReactNode {
  return (
    <span className={tone} title={why === '' ? undefined : why} {...data}>
      {label}
      {why === '' ? null : <span className="sr-only">: {why}</span>}
    </span>
  );
}

/**
 * Why a collector is not read, as a short label: invalid settings, read-only,
 * several (naming each labelled Service) or not read.
 *
 * One function for the KubeCron page's line and the Settings tile's headline:
 * each once had its own chain, and the tile's lacked `several`, so the same
 * cluster read "several · a/…, b/…" on one screen and "not read" on the other.
 */
export function notReadLabel(state: CollectorState): string {
  if (state.state === 'misconfigured') return 'Collector: invalid settings';
  if (readOnlyCheck(state)) return 'Collector: read-only cluster';
  if (state.candidates !== undefined && state.candidates.length > 0) {
    return `Collector: several · ${state.candidates.join(', ')}`;
  }
  return 'Collector: not read';
}

/** Why a collector is not read, as a short label (`notReadLabel`). The route's
 *  words, and `after`, are its tooltip. Nothing for `ok` and `absent`, which
 *  the history line and the install panel say. */
export function CollectorSentence({ state, after }: { state: CollectorState; after?: string }): ReactNode {
  if (state.state !== 'unusable' && state.state !== 'misconfigured') return null;
  const lead = state.state === 'misconfigured' ? "KubeTower's KubeCron configuration is invalid" : 'The KubeCron collector could not be read';
  const why = [`${lead}: ${state.detail ?? ''}`, after].filter(Boolean).join('. ');
  const label = notReadLabel(state);
  const data: Record<string, string> = { 'data-collector-line': state.state };
  if (readOnlyCheck(state)) data['data-collector-read-only'] = '';
  return <Short label={label} why={why} tone="text-warn" data={data} />;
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

/** The collector's standing where it is not read: the sentence, and the help. */
export function CollectorStanding({ cluster, state }: { cluster: string; state: CollectorState }): ReactNode {
  if (state.state === 'ok') return null;
  return (
    <>
      {state.state === 'absent' ? null : (
        <p className="text-sm">
          <CollectorSentence state={state} />
        </p>
      )}
      <CollectorSource state={state} />
      <CollectorHelp cluster={cluster} state={state} />
    </>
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

export function InstallCollector({
  cluster,
  detail,
  configured,
  fromEnvironment = false,
}: {
  cluster: string;
  detail?: string | undefined;
  /** `configured` is the environment's, not this cluster's setting. */
  fromEnvironment?: boolean;
  /** The Service the environment or this cluster's setting names, which this
   *  cluster does not have. */
  configured?: string | undefined;
}): ReactNode {
  const command = installCommand(cluster);
  return (
    <section data-collector="absent" aria-labelledby="kc-install" className="rounded-lg border border-line bg-panel-2 p-4 text-sm">
      <h2 id="kc-install" className="text-base font-medium">
        Run history needs the KubeCron collector
      </h2>
      <p className="mt-1 text-muted">
        {sentence(detail ?? 'No KubeCron collector runs in this cluster')} The verdicts on this page need nothing more: they come
        from the CronJobs themselves. What the collector adds is what Kubernetes throws away within minutes of a run
        ending — outcomes, durations, exit codes, logs and resource use, kept for weeks.
      </p>

      <figure className="mt-4">
        <img src={howItWorks} alt="" className="w-full max-w-3xl" width={720} height={220} />
        <figcaption className="mt-1 text-xs text-muted">
          The collector runs in the cluster, read-only, and KubeTower reads it through a port-forward. Its token is read
          from a Secret in the collector&apos;s own namespace, and sent only to that collector.
        </figcaption>
      </figure>

      <ol className="mt-4 flex list-decimal flex-col gap-3 pl-5">
        <li>
          <p>
            Install the collector from the{' '}
            <a href={COLLECTOR_REPO} target="_blank" rel="noreferrer" className="underline">
              KubeCron project
            </a>{' '}
            (Apache-2.0), with its chart, in <strong>server</strong> mode:
          </p>
          <div className="mt-2 flex items-start gap-2">
            <pre className="flex-1 overflow-x-auto rounded-md bg-panel p-2 font-mono text-xs">{command}</pre>
            <CopyButton value={command} label="Copy the install command" />
          </div>
          <p className="mt-1 text-xs text-muted">
            Server mode serves only the read-only API and the chart grants it no write.
          </p>
        </li>
        {configured === undefined ? (
          <li data-install-step="configure">
            <p>
              Nothing to configure: KubeTower reads the Service labeled <code>kubecron.io/collector=true</code>, and its
              token from the <code>api-token</code> key of the Secret <code>kubecron-api</code> in that Service&apos;s
              namespace - what the command above creates. Installed under another name, or with several collectors in
              the cluster, set it in <SettingsLink cluster={cluster} />.
            </p>
          </li>
        ) : (
          <li data-install-step="configured">
            <p>
              KubeTower is set to read <code>{configured}</code>, which this cluster does not have: install the collector
              so that its Service is <code>{configured}</code>, or{' '}
              {fromEnvironment ? (
                // The variable decides it on every cluster, and the Settings
                // page refuses the write while it is set.
                <>
                  change <code>KT_KUBECRON_COLLECTOR</code> in KubeTower&apos;s environment.
                </>
              ) : (
                <>
                  change it in <SettingsLink cluster={cluster} />.
                </>
              )}
            </p>
          </li>
        )}
        <li>
          <p>Check that its Service is there:</p>
          <div className="mt-2 flex items-start gap-2">
            <pre className="flex-1 overflow-x-auto rounded-md bg-panel p-2 font-mono text-xs">{CHECK}</pre>
            <CopyButton value={CHECK} label="Copy the check" />
          </div>
        </li>
        <li>
          <p>
            Press <strong>Refresh</strong>. History starts from the moment the collector starts watching: it does not
            invent the past, and days before it are drawn as not watched rather than as days nothing ran.
          </p>
        </li>
      </ol>

      <figure className="mt-4">
        <img
          src={pageWithHistory}
          alt="The KubeCron page once a collector answers: each CronJob with its verdict, its failure rate and its durations."
          className="w-full max-w-3xl rounded-md border border-line"
        />
        <figcaption className="mt-1 text-xs text-muted">What this page shows once the collector answers.</figcaption>
      </figure>
    </section>
  );
}
