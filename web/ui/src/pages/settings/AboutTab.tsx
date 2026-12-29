import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { ReactNode } from 'react';

import { useCapabilities } from '../../api/queries';
import { btnSecondary } from '../../components/buttons';
import { smallTouch } from '../../components/smallTouch';
import { Pill } from '../../components/Pill';
import { externalHref } from '../../externalHref';
import { focusRing } from '../../focus';

import { checkUpdates, settingsKey, useUpdateWatch, type Settings } from './data';
import { openWhatsNew } from '../../whatsnew/WhatsNew';
import { CARD, CARD_TITLE, SettingLine } from './SettingLine';
import { InstallUpdatesSetting, UpdateControl } from './UpdateControl';

/**
 * About: which version this is, whether a newer one exists, and where
 * KubeTower lives - its repository, its issues and its documentation.
 *
 * It is deliberately not a page of explanations: nothing about the listening
 * address, signing in, cluster access, the kubeconfig files or the stored state
 * is drawn here. The server still sends those fields (`Settings['info']`):
 * General reads `statePersistent`, the start-up log says the rest, and the
 * contract is not narrowed for a page that does not draw them. The three links
 * are links, not a section of explanations.
 */
export function AboutTab({ info }: { info: Settings['info'] }): ReactNode {
  // The scheduled check's answer reaches an open page without a remount.
  useUpdateWatch();
  const version = info.version === undefined || info.version === '' ? undefined : info.version;
  return (
    // Wide enough for the whole `--version` line on one row, its commit and its
    // toolchain included.
    <section className={`max-w-3xl ${CARD}`} data-about="">
      <h2 className={CARD_TITLE}>KubeTower</h2>
      <SettingLine
        name="Version"
        wide
        // A separate flag rather than something read back out of the string: a
        // page parsing a value it was handed is a second opinion about it.
        badge={
          info.development === true ? (
            <Pill tone="warn" title="Not stamped by the release script">
              development build
            </Pill>
          ) : null
        }
      >
        {version === undefined ? (
          <span className="text-muted max-sm:mr-auto">Not stamped</span>
        ) : (
          <span className="min-w-0 font-mono text-xs wrap-anywhere max-sm:mr-auto" data-version="">
            {version}
          </span>
        )}
        <WhatsNewButton />
      </SettingLine>
      <Update update={info.update} />
      <Links repositoryUrl={info.repositoryUrl} documentationUrl={info.documentationUrl} />
    </section>
  );
}

/** Opens the What's new banner again (#80), where this build has a release. */
function WhatsNewButton(): ReactNode {
  const release = useCapabilities().data?.release;
  if (release === undefined || release === '') return null;
  return (
    <button type="button" className={`${btnSecondary} ${smallTouch} shrink-0 whitespace-nowrap`} onClick={openWhatsNew} data-whats-new-open="">
      What&apos;s new
    </button>
  );
}

/**
 * The repository, its issues and the documentation, each leaving the console.
 *
 * Both addresses are the server's (`update.Repository` and Help ▸ KubeTower
 * Help's `helpURL`), so the page holds no second spelling of either; the issues
 * are the repository's own `/issues`. Each goes through `externalHref` like the
 * release link: only an http or https address is a link, any other is drawn as
 * the text it is, and one that was not sent is left out rather than drawn dead.
 */
function Links({
  repositoryUrl,
  documentationUrl,
}: {
  repositoryUrl: string | undefined;
  documentationUrl: string | undefined;
}): ReactNode {
  const repository = externalHref(repositoryUrl);
  const links: { label: string; raw: string; href: string | undefined }[] = [];
  if (repositoryUrl !== undefined && repositoryUrl !== '') {
    links.push({ label: 'GitHub repository', raw: repositoryUrl, href: repository });
  }
  if (repository !== undefined) {
    const issues = `${repository.replace(/\/+$/, '')}/issues`;
    links.push({ label: 'Issues', raw: issues, href: issues });
  }
  if (documentationUrl !== undefined && documentationUrl !== '') {
    links.push({ label: 'Documentation', raw: documentationUrl, href: externalHref(documentationUrl) });
  }
  if (links.length === 0) {
    return null;
  }
  return (
    <ul className="flex flex-wrap items-center gap-x-5 gap-y-1 border-t border-line/50 py-2 text-sm pointer-coarse:gap-y-3" data-about-links="">
      {links.map((one) => (
        <li key={one.label}>
          {one.href === undefined ? (
            <span className="break-all text-muted" data-refused-href="">
              {one.raw}
            </span>
          ) : (
            <a
              href={one.href}
              target="_blank"
              rel="noopener noreferrer"
              className={`text-accent underline underline-offset-2 ${focusRing}`}
            >
              {one.label}
            </a>
          )}
        </li>
      ))}
    </ul>
  );
}

/**
 * Whether a newer release exists, in a few words.
 *
 * **"Could not check" and "up to date" must not look the same** (an empty
 * answer and a failed one are drawn differently): a failed check drawn as quiet reassurance
 * confirms something nothing established. So each of the five states has its
 * own words, `failed` is warn-colored, and the server's full sentence - the
 * one the start-up log writes - is on hover rather than on the page.
 *
 * Where this console can install, the update's control sits under the line
 * (`UpdateControl.tsx`): Download and restart, or Restart now (#290). It is the
 * one update button of this tab, where the banner is not drawn.
 */
const WORDS: Readonly<Record<string, { text: string; tone?: string }>> = {
  current: { text: 'Up to date', tone: 'ok' },
  failed: { text: 'Could not check', tone: 'warn' },
  off: { text: 'Check off' },
  notApplicable: { text: 'No check for this build' },
};

function Update({ update }: { update: Settings['info']['update'] }): ReactNode {
  // Nothing checks at all - no checker was wired in. An empty line here would
  // report a state that does not exist.
  if (update === undefined) {
    return null;
  }
  return (
    <>
      <UpdateLine update={update} />
      <InstallUpdatesSetting />
    </>
  );
}

/**
 * The states Check now can change. `off` and
 * `notApplicable` make no request however they are asked - the server answers
 * them before any socket - so a button there would be a control for nothing.
 */
const ASKABLE: ReadonlySet<string> = new Set(['current', 'newer', 'failed']);

/**
 * The update's line: its state and Check now; under it, where there is a newer
 * release, its page and the button that installs it.
 *
 * Check now asks GitHub past the day the answer is kept for, and draws the
 * running check while it is out - this press, or the one the server runs at
 * startup and on its schedule (`checking`, which the settings read polls on;
 * `useUpdateWatch` reads again while the page is open).
 * The answer replaces the badge in place; nothing else on the page moves.
 */
function UpdateLine({ update }: { update: NonNullable<Settings['info']['update']> }): ReactNode {
  const cache = useQueryClient();
  const check = useMutation({
    mutationFn: checkUpdates,
    onSuccess: (next) => {
      // An answer without `install` (an older server) keeps the one the page
      // holds: a ready download, its Install and the checkbox survive a check
      // (#96).
      cache.setQueryData<Settings>(settingsKey, (was) => {
        if (was === undefined) return was;
        const install = next.install ?? was.info.update?.install;
        return { ...was, info: { ...was.info, update: install === undefined ? next : { ...next, install } } };
      });
    },
  });
  const running = check.isPending || update.checking;
  const failure = check.isError ? (check.error instanceof Error ? check.error.message : String(check.error)) : undefined;
  const newer = update.state === 'newer';
  // A state this page has no words for is named rather than guessed at.
  const words: { text: string; tone?: string } = newer
    ? { text: `${update.latest === undefined || update.latest === '' ? 'A newer version' : update.latest} available`, tone: 'info' }
    : (WORDS[update.state] ?? { text: update.state });
  // Why it could not check is the one thing a user can act on, so a
  // failure carries the server's sentence on the page, not only on hover.
  const note = update.note === undefined || update.note === '' ? undefined : update.note;
  const why = update.state === 'failed' ? note : undefined;
  return (
    <SettingLine
      name="Updates"
      badge={
        <Pill tone={words.tone} neutral="muted" title={why === undefined ? note : undefined}>
          {words.text}
        </Pill>
      }
      below={
        <>
          {why === undefined ? null : (
            <p className="pb-1 text-xs wrap-anywhere text-muted" data-update-why="">
              {why}
            </p>
          )}
          {failure === undefined ? null : (
            <p className="pb-1 text-xs wrap-anywhere text-warn" data-update-check-failed="">
              The check could not be asked: {failure}
            </p>
          )}
          <div
            className="flex flex-wrap items-center justify-end gap-x-3 gap-y-1 empty:hidden pointer-coarse:gap-y-2 pointer-coarse:py-1.5"
            data-update-action=""
          >
            {newer ? <Release url={update.releaseUrl} /> : null}
            <UpdateControl />
          </div>
        </>
      }
      data-update={update.state}
    >
      {ASKABLE.has(update.state) ? (
        <span className="flex items-center gap-2" data-update-check="">
          {running ? (
            <span className="sr-only" role="status" data-update-checking="">
              Checking for updates…
            </span>
          ) : null}
          <button type="button" disabled={running} onClick={() => check.mutate()} className={`${btnSecondary} ${smallTouch}`}>
            {running ? 'Checking…' : 'Check now'}
          </button>
        </span>
      ) : null}
    </SettingLine>
  );
}

/** A finger's 44 px are past the drawing. On the narrowest phones the link has
 *  a line of its own over the button: at its left, clear of Check now, it
 *  reaches further up than down. */
const RELEASE =
  'relative text-xs text-accent hover:underline pointer-coarse:after:absolute pointer-coarse:after:inset-x-0 pointer-coarse:after:-inset-y-3.25 ' +
  "pointer-coarse:after:content-[''] " +
  'max-[359px]:mr-auto max-[359px]:after:-top-4.5! max-[359px]:after:-bottom-2!'; // style-allow: the narrowest phones, under the theme's first step

/**
 * The release's page. `releaseUrl` is GitHub's `html_url` - the release page,
 * with its notes and its downloads, not a file - so the link says "View
 * release". It is copied unvalidated (`internal/update/update.go`): only an http
 * or https one is a link (`externalHref`), any other is drawn as the text it is.
 */
function Release({ url }: { url: string | undefined }): ReactNode {
  const release = externalHref(url);
  if (release !== undefined) {
    return (
      <a
        href={release}
        target="_blank"
        rel="noopener noreferrer"
        data-release=""
        className={`${RELEASE} ${focusRing}`}
      >
        View release
      </a>
    );
  }
  return url === undefined || url === '' ? null : (
    <span className="text-xs break-all text-muted" data-refused-href="">
      {url}
    </span>
  );
}
