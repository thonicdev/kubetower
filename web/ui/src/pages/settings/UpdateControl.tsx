import type { ReactNode } from 'react';

import { btnPrimary, btnSecondary } from '../../components/buttons';
import { smallTouch } from '../../components/smallTouch';
import { Icon } from '../../components/Icon';
import { Pill } from '../../components/Pill';
import { ExtraSwitch } from './extraParts';
import { SettingLine } from './SettingLine';
import { needsPerson, MOVING, PHASES, useUpdateInstall, type UpdateInstall } from './updateInstall';

/**
 * The update's control, in the place it is drawn: the banner atop Settings and
 * Settings › About's update line (#48), never both on one screen. One
 * component, so the two offer the same for a step. The banner has said on its
 * left that the update is ready and which version it is: `named`, the control
 * does not say it again.
 *
 *   idle        by hand, Download and restart; automatic, nothing (the
 *               server downloads on its own)
 *   downloading a bar and the megabytes
 *   verifying   Verifying
 *   ready       Ready and the version unless `named`, Password for a package,
 *               the reason it was not installed, Restart now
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
export function UpdateControl({ named = false }: { named?: boolean }): ReactNode {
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
          {named ? null : (
            <span className="flex" data-update-step="ready">
              <Pill tone="ok" title={install.asset}>
                Ready {install.version}
              </Pill>
            </span>
          )}
          {install.password ? (
            <span className="flex" data-update-password="">
              <Pill tone="warn" title="pkexec">
                <span className="flex items-center gap-1">
                  <Icon name="lock" />
                  Password
                </span>
              </Pill>
            </span>
          ) : null}
          {install.reason === undefined || install.reason === '' ? null : (
            <span className="min-w-0 wrap-anywhere text-bad" data-update-reason="">
              {install.reason}
            </span>
          )}
          <button
            type="button"
            className={`${btnPrimary} ${smallTouch}`}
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
          <button type="button" className={`${btnSecondary} ${smallTouch}`} onClick={waitAgain} data-update-wait="">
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
          <span className="min-w-0 wrap-anywhere text-bad" data-update-step="failed">
            {install.reason === undefined || install.reason === '' ? 'Failed' : install.reason}
          </span>
          {/* An earlier helper still alive: Download is refused until
              KubeTower restarts, so a Retry would only fail (#178). */}
          {install.helperAlive === true ? null : (
            <button
              type="button"
              className={`${btnSecondary} ${smallTouch}`}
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
            className={`${btnPrimary} ${smallTouch}`}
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
            className={`${btnSecondary} ${smallTouch}`}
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
          className={`${btnPrimary} ${smallTouch}`}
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
    <span className="flex min-w-0 flex-wrap items-center justify-end gap-2 text-xs pointer-coarse:gap-y-3" data-update-control={install.phase}>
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
    <span className="flex min-w-0 items-center gap-2" data-update-step="downloading">
      <span
        role="progressbar"
        aria-label="Download"
        aria-valuemin={0}
        aria-valuemax={100}
        {...(share === undefined ? {} : { 'aria-valuenow': share })}
        className="relative inline-block h-1.5 w-40 min-w-0 overflow-hidden rounded-full bg-panel-2"
      >
        {share === undefined ? (
          <span className="absolute inset-0 animate-pulse rounded-full bg-accent/50" />
        ) : (
          <span className="absolute inset-y-0 left-0 rounded-full bg-accent" style={{ width: `${String(share)}%` }} />
        )}
      </span>
      {share === undefined && done === 0 ? null : (
        <span className="whitespace-nowrap tabular-nums text-muted" title={install.asset} data-update-size="">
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

/** The update in a word, beside its version: with a step under way, the step is
 *  named elsewhere, and the release is no longer "available" (#1095). */
function updateWord(install: UpdateInstall | undefined): string {
  return install !== undefined && MOVING.has(install.phase) ? 'Update' : 'Update available';
}

/** Settings' banner: by hand, while a newer release can be installed or one is
 *  on its way; automatic (#290), once it is ready, failed or not writable.
 *  Its left side names the version, and its right side the step or what to do. */
export function UpdateBanner(): ReactNode {
  const { latest, install, offered } = useUpdateInstall();
  if (install === undefined || !install.supported) return null;
  if (!needsPerson(install, offered)) return null;
  if (!PHASES.has(install.phase)) return null;
  const version = install.version ?? latest;
  const ready = install.phase === 'ready';
  return (
    <section
      aria-label="Update"
      data-update-banner=""
      className="flex flex-wrap items-center gap-3 rounded-lg border border-accent/40 bg-accent/10 px-3 py-2 text-sm"
    >
      <span className="font-medium text-fg" data-update-title="">{ready ? 'Update ready' : updateWord(install)}</span>
      {version === undefined ? null : (
        <Pill tone={ready ? 'ok' : 'info'} {...(ready ? { title: install.asset } : {})}>
          {version}
        </Pill>
      )}
      <span className="ml-auto min-w-0 max-w-full">
        <UpdateControl named />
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
    <SettingLine
      name="Install updates automatically"
      below={
        allow.error === null ? null : (
          <p className="text-xs wrap-anywhere text-bad" role="alert">
            {allow.error.message}
          </p>
        )
      }
      data-install-updates={on ? 'on' : 'off'}
    >
      <ExtraSwitch
        finger
        on={on}
        label="Install updates automatically"
        disabled={false}
        pending={allow.isPending}
        onToggle={() => allow.mutate({ enabled: !on })}
      />
    </SettingLine>
  );
}

/** The badge on every Settings entry while an update can be installed. */
export function useUpdateBadge(): { shown: boolean; word: string; title: string } {
  const { running, latest, install, offered } = useUpdateInstall();
  const word = updateWord(install);
  return { shown: offered, word, title: badgeTitle(word, running, nextVersion(install, latest)) };
}

/** The release the next step is about: the one this console is fetching or holds
 *  verified, and otherwise the latest, which Download and Retry would take. */
function nextVersion(install: UpdateInstall | undefined, latest: string | undefined): string | undefined {
  const held = install !== undefined && (MOVING.has(install.phase) || install.phase === 'ready' || install.phase === 'manual');
  return (held ? install.version : undefined) ?? latest;
}

/** The badge's tooltip: the running build and the release it would become (#48). */
function badgeTitle(word: string, running: string | undefined, latest: string | undefined): string {
  const lines = [word];
  if (running !== undefined && running !== '') lines.push(`Running: ${running}`);
  if (latest !== undefined && latest !== '') lines.push(`New: ${latest}`);
  return lines.join('\n');
}
