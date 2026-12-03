import type { ReactNode } from 'react';
import { useLocation } from 'react-router';

import { btnPrimary, btnSecondary } from '../../components/buttons';
import { Icon } from '../../components/Icon';
import { Pill } from '../../components/Pill';
import { ExtraSwitch } from './extraParts';
import { needsPerson, PHASES, useForgetRefusals, useUpdateInstall, type UpdateInstall } from './updateInstall';

/**
 * The update's control, in the place it is drawn: the banner atop Settings and
 * Settings › Infos' version line (#48). One component, so the two always show
 * the same step:
 *
 *   idle        by hand, Download and restart; automatic, nothing (the
 *               server downloads on its own)
 *   downloading a bar and the megabytes
 *   verifying   Verifying
 *   ready       Ready and the version, Password for a package, Restart now
 *   installing  Installing…, then Failed and Retry if the console is not back
 *               within INSTALL_TIMEOUT_MS
 *   failed      the reason, Retry
 *   manual      Not writable, Open folder on the verified file
 *   (any other) nothing
 *
 * One click, and it says what it ends before it is clicked (#290): by hand,
 * Download and restart asks the server for the whole of it, so a tab closed
 * mid-download still ends in the install; automatic, the release waits ready
 * for the quit, and Restart now installs it sooner. Either button carries the
 * terminals and port-forwards the restart ends in its tooltip. Nothing is
 * drawn where installing is not supported here.
 */
export function UpdateControl({ prominent = false }: { prominent?: boolean }): ReactNode {
  const { latest, install, offered, busy, timedOut, waitAgain, refused, download, downloadAndRestart, restart, openFolder } =
    useUpdateInstall();
  if (install === undefined || !install.supported) return null;
  // A download in any state is drawn; idle only while a newer release exists.
  if (install.phase === 'idle' && !offered) return null;
  if (!PHASES.has(install.phase)) return null;
  // Retry asks again for what the mode asks: by hand, the whole of it.
  const start = (): void => {
    if (busy) return;
    if (install.enabled) download.mutate();
    else downloadAndRestart.mutate();
  };
  const primary = prominent ? btnPrimary : btnSecondary;
  const ends = endsText(install);
  const closes = ends === undefined ? undefined : `Closes ${ends}`;
  // By hand, Retry restarts too, so it says what it closes before the click.
  const retryCloses = install.enabled ? undefined : closes;

  let step: ReactNode;
  switch (install.phase) {
    case 'downloading':
      step = <Progress install={install} />;
      break;
    case 'verifying':
      step = (
        <span data-update-step="verifying" role="status">
          <Pill tone="info" title="Signature and sha256">
            Verifying
          </Pill>
        </span>
      );
      break;
    case 'ready':
      step = (
        <>
          <span data-update-step="ready">
            <Pill tone="ok" title={install.asset}>
              Ready {install.version}
            </Pill>
          </span>
          {install.password ? (
            <span data-update-password="">
              <Pill tone="warn" title="pkexec">
                <span className="inline-flex items-center gap-1">
                  <Icon name="lock" />
                  Password
                </span>
              </Pill>
            </span>
          ) : null}
          {install.reason === undefined || install.reason === '' ? null : (
            <span className="min-w-0 max-w-full truncate text-bad" data-update-reason="" title={install.reason}>
              {install.reason}
            </span>
          )}
          <button
            type="button"
            className={btnPrimary}
            disabled={busy}
            title={closes}
            onClick={() => {
              if (!busy) restart.mutate();
            }}
            data-update-restart=""
          >
            Restart now
          </button>
        </>
      );
      break;
    case 'installing':
      step = timedOut ? (
        <>
          <span className="text-bad" data-update-step="timed-out" title="No answer from the restarted console">
            Failed
          </span>
          <button type="button" className={btnSecondary} onClick={waitAgain} data-update-wait="">
            Retry
          </button>
        </>
      ) : (
        <span data-update-step="installing" role="status">
          <Pill tone="info" title="KubeTower closes, installs and starts again">
            Installing…
          </Pill>
        </span>
      );
      break;
    case 'failed':
      step = (
        <>
          <span className="min-w-0 truncate text-bad" data-update-step="failed" title={install.reason}>
            {install.reason === undefined || install.reason === '' ? 'Failed' : install.reason}
          </span>
          {/* An earlier helper still alive: Download is refused until
              KubeTower restarts, so a Retry would only fail (#178). */}
          {install.helperAlive === true ? null : (
            <button
              type="button"
              className={btnSecondary}
              disabled={busy}
              onClick={start}
              title={retryCloses}
              data-update-retry=""
            >
              Retry
            </button>
          )}
        </>
      );
      break;
    case 'manual':
      step = (
        <>
          <span data-update-step="manual">
            <Pill tone="warn" title={install.asset}>
              Not writable
            </Pill>
          </span>
          <button
            type="button"
            className={primary}
            disabled={busy}
            onClick={() => {
              if (!busy) openFolder.mutate();
            }}
            title={install.folder}
            data-update-open-folder=""
          >
            Open folder
          </button>
          {/* The way out once the folder can be written, or the file was put
              in place by hand: download and check the folder again (#178). */}
          <button
            type="button"
            className={btnSecondary}
            disabled={busy}
            onClick={start}
            title={['Download again and check the folder', retryCloses].filter((line) => line !== undefined).join('\n')}
            data-update-retry=""
          >
            Retry
          </button>
        </>
      );
      break;
    default:
      step = (
        <button
          type="button"
          className={primary}
          disabled={busy}
          onClick={start}
          title={[latest === undefined ? undefined : `KubeTower ${latest}`, closes].filter((line) => line !== undefined).join('\n') || undefined}
          data-update-download=""
        >
          Download and restart
        </button>
      );
  }
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-2 text-xs" data-update-control={install.phase}>
      {step}
      {refused === null ? null : (
        <span className="text-bad" role="alert" data-update-refused="">
          {refused.message}
        </span>
      )}
    </span>
  );
}

const MIB = 1024 * 1024;

function mebibytes(n: number): string {
  return (n / MIB).toFixed(1);
}

/** The download's bar and its figures. */
function Progress({ install }: { install: UpdateInstall }): ReactNode {
  const done = install.done ?? 0;
  const total = install.total ?? 0;
  // An unknown size has no share: the bar is indeterminate and only what came is counted.
  const share = total > 0 ? Math.min(100, Math.round((done / total) * 100)) : undefined;
  return (
    <span className="flex items-center gap-2" data-update-step="downloading">
      <span
        role="progressbar"
        aria-label="Download"
        aria-valuemin={0}
        aria-valuemax={100}
        {...(share === undefined ? {} : { 'aria-valuenow': share })}
        className="relative inline-block h-1.5 w-40 overflow-hidden rounded-full bg-panel-2"
      >
        {share === undefined ? (
          <span className="absolute inset-0 animate-pulse rounded-full bg-accent/50" />
        ) : (
          <span className="absolute inset-y-0 left-0 rounded-full bg-accent" style={{ width: `${String(share)}%` }} />
        )}
      </span>
      {share === undefined && done === 0 ? null : (
        <span className="tabular-nums text-muted" title={install.asset} data-update-size="">
          {share === undefined ? `${mebibytes(done)} MiB` : `${mebibytes(done)} / ${mebibytes(total)} MiB`}
        </span>
      )}
    </span>
  );
}

/** What the restart ends, as words; nothing when nothing is open. */
function endsText(install: UpdateInstall): string | undefined {
  const parts: string[] = [];
  const { terminals, forwards } = install.ends;
  if (terminals > 0) parts.push(`${String(terminals)} ${terminals === 1 ? 'terminal' : 'terminals'}`);
  if (forwards > 0) parts.push(`${String(forwards)} ${forwards === 1 ? 'forward' : 'forwards'}`);
  return parts.length === 0 ? undefined : parts.join(' · ');
}

/** Settings' banner: by hand, while a newer release can be installed or one is
 *  on its way; automatic (#290), once it is ready, failed or not writable.
 *  Ready, the control says it all: Ready and the version, and Restart now. */
export function UpdateBanner(): ReactNode {
  const { latest, install, offered } = useUpdateInstall();
  // The banner is on every Settings tab: it forgets a refusal for all of them.
  useForgetRefusals(useLocation().pathname);
  if (install === undefined || !install.supported) return null;
  if (!needsPerson(install, offered)) return null;
  if (!PHASES.has(install.phase)) return null;
  const version = install.version ?? latest;
  return (
    <section
      aria-label="Update"
      data-update-banner=""
      className="flex flex-wrap items-center gap-3 rounded-lg border border-accent/40 bg-accent/10 px-3 py-2 text-sm"
    >
      {install.phase === 'ready' ? null : (
        <>
          <span className="font-medium text-fg">Update available</span>
          {version === undefined ? null : <Pill tone="info">{version}</Pill>}
        </>
      )}
      <span className="ml-auto min-w-0 max-w-full">
        <UpdateControl prominent />
      </span>
    </section>
  );
}

/**
 * "Install updates automatically" (#122, #290), where this console can
 * install: the switch alone. On, the server downloads and the quit installs;
 * off, Download and restart.
 */
export function InstallUpdatesSetting(): ReactNode {
  const { install, allow } = useUpdateInstall();
  if (install?.supported !== true) return null;
  const on = install.enabled;
  return (
    <div className="mt-1 flex flex-wrap items-center gap-2 text-xs text-fg" data-install-updates={on ? 'on' : 'off'}>
      <ExtraSwitch
        on={on}
        label="Install updates automatically"
        disabled={false}
        pending={allow.isPending}
        onToggle={() => allow.mutate({ enabled: !on })}
      />
      <span>Install updates automatically</span>
      {allow.error === null ? null : (
        <span className="text-bad" role="alert">
          {allow.error.message}
        </span>
      )}
    </div>
  );
}

/** The badge on every Settings entry while an update can be installed. */
export function useUpdateBadge(): { shown: boolean; title: string } {
  const { running, latest, offered } = useUpdateInstall();
  return { shown: offered, title: badgeTitle(running, latest) };
}

/** The badge's tooltip: the running build and the release it would become (#48). */
export function badgeTitle(running: string | undefined, latest: string | undefined): string {
  const lines = ['Update available'];
  if (running !== undefined && running !== '') lines.push(`Running: ${running}`);
  if (latest !== undefined && latest !== '') lines.push(`New: ${latest}`);
  return lines.join('\n');
}
