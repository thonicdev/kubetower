import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useId, useRef, useState, useSyncExternalStore, type KeyboardEvent, type MouseEvent, type ReactNode } from 'react';
import { Link, useMatch } from 'react-router';

import { setSeenVersion } from '../api/endpoints';
import { preferencesQuery, queryKeys, useCapabilities, useExtensions } from '../api/queries';
import type { Preferences } from '../api/types';
import { clusterPath } from '../clusters/clusterPath';
import { btnPrimary } from '../components/buttons';
import { Dialog, dialogFoot } from '../components/Dialog';
import { Icon, type IconName } from '../components/Icon';
import { smallTouch } from '../components/smallTouch';
import { useMoreBelow } from '../components/useMoreBelow';
import { externalHref } from '../externalHref';
import { Emblem } from '../figures/Emblem';
import { focusRing } from '../focus';
import { KeyLayer } from '../keyboard/layers';
import { useSettings } from '../pages/settings/data';
import { useOpenSettings } from '../shell/settingsOrigin';
import type { Extension } from '../extension';
import { useShellIfPresent } from '../shell/ShellContext';
import { compareVersions, highlightsBetween, RELEASES, type Highlight, type Release } from './changelog';
import { Mark } from './Mark';
import { rememberSeen, useSeenHere } from './seenMemory';

/**
 * Welcome and What's new (#80): on the first visit of a release this person has
 * not seen, a centred dialog - the one an extra's About opens (#107).
 *
 *   never seen anything  Welcome to KubeTower, and the tour
 *   seen an older one    What's new: the releases since, one at a time, and the
 *                        full changelog
 *   nothing notable      the tour
 *
 * Close, Get started, Escape, a click on the veil or a card closes it, and it
 * stays closed for this release: the desktop
 * keeps the release seen in its state directory (`preferences`), a server
 * console in each browser. Settings › Infos › What's new opens it again, on
 * every release.
 * Nothing on a development build, nor under automation (`navigator.webdriver`)
 * or `?welcome=off`.
 */

type Shown = { kind: 'welcome' } | { kind: 'news'; releases: Release[] } | { kind: 'tour' };

/** The dialog's own state, shared by every surface: opened from About, closed for a release. */
interface DialogState {
  /** Opened from Settings › Infos, whatever was seen. */
  reopened: boolean;
  /** The release closed in this page, before the store has answered. */
  closed: string | undefined;
  /** Why the release closed could not be kept: the dialog is back, saying so. */
  failed: string | undefined;
}

const CLOSED: DialogState = { reopened: false, closed: undefined, failed: undefined };
let dialog: DialogState = CLOSED;
const listeners = new Set<() => void>();
function setDialog(next: DialogState): void {
  dialog = next;
  for (const listener of listeners) listener();
}
function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}
const current = (): DialogState => dialog;

/** Opens the dialog again, from About. */
export function openWhatsNew(): void {
  setDialog({ ...dialog, reopened: true, failed: undefined });
}

/** Test seam. */
export function resetWhatsNew(): void {
  setDialog(CLOSED);
}

/** Automation and an explicit `?welcome=off` show no dialog. */
function suppressed(): boolean {
  try {
    if (typeof navigator !== 'undefined' && navigator.webdriver) return true;
    return new URLSearchParams(window.location.search).get('welcome') === 'off';
  } catch {
    return false;
  }
}
const SUPPRESSED = suppressed();

/** What the dialog shows now, and how it closes. */
export function useWhatsNew(): {
  release: string | undefined;
  shown: Shown | null;
  /** How many of the releases came after the last one seen; none where that is not known. */
  unseen: number;
  failed: string | undefined;
  close: () => void;
} {
  const capabilities = useCapabilities().data;
  const release = capabilities?.release;
  // The desktop keeps it; a console that keeps no preferences, each browser.
  const keeps = capabilities?.preferences === true;
  const prefs = useQuery({ ...preferencesQuery(), enabled: keeps });
  const here = useSeenHere();
  const state = useSyncExternalStore(subscribe, current, current);
  const cache = useQueryClient();
  const write = useMutation({
    mutationFn: setSeenVersion,
    onSuccess: (_answer, version) => {
      cache.setQueryData<Preferences>(queryKeys.preferences, (was) =>
        was === undefined ? was : { ...was, seenVersion: version },
      );
    },
    // Not kept: it would come back on the next start unannounced, so it comes back now.
    // Where the preferences never answered, only Infos could have opened it:
    // it comes back as Infos opened it, or nothing would draw the failure.
    onError: (error) =>
      setDialog({ ...dialog, reopened: dialog.reopened || prefs.data === undefined, closed: undefined, failed: error.message || 'Not saved' }),
  });
  const seen = keeps ? prefs.data?.seenVersion : here;
  const close = (): void => {
    if (release === undefined || release === '') return;
    // Closed again over "Not saved": it goes for this session, with no second
    // write - a write that keeps failing would otherwise bring it back on
    // every Close. The next start shows it again, as nothing was kept.
    const dismissing = dialog.failed !== undefined;
    setDialog({ ...dialog, reopened: false, closed: release, failed: undefined });
    if (dismissing) return;
    // An older build, opened from Infos, records nothing: the newer release
    // seen stays the one What's new counts from.
    if (seen !== undefined && seen !== '' && compareVersions(release, seen) <= 0) return;
    if (keeps) write.mutate(release);
    else rememberSeen(release);
  };
  const unseen = seen === undefined || seen === '' || release === undefined ? 0 : highlightsBetween(RELEASES, seen, release).length;
  const off = { release, shown: null, unseen, failed: state.failed, close };
  if (release === undefined || release === '' || SUPPRESSED || capabilities === undefined) return off;
  if (state.reopened) {
    const news = highlightsBetween(RELEASES, undefined, release);
    return { ...off, shown: news.length > 0 ? { kind: 'news', releases: news } : { kind: 'tour' } };
  }
  if (state.closed === release) return off;
  if (keeps && prefs.data === undefined) return off;
  if (seen === undefined || seen === '') return { ...off, shown: { kind: 'welcome' } };
  const news = highlightsBetween(RELEASES, seen, release);
  if (news.length > 0) return { ...off, shown: { kind: 'news', releases: news } };
  // Seen this release or a newer one: nothing. An older one with nothing
  // notable since: the tour.
  return compareVersions(seen, release) < 0 ? { ...off, shown: { kind: 'tour' } } : off;
}

/** A card of the welcome: where it leads, by what it shows. */
interface Card {
  key: string;
  icon: IconName;
  label: string;
  tip: string;
  /** The extra it opens, when it is one: off on this cluster, it leads to Settings › Extra. */
  extra?: string;
  /** Its page under the cluster: '' is the cluster's own. */
  page?: string;
}

/**
 * The product, as cards: each opens its view (#107). Their lines are the
 * site's (kubetower-site, `src/config/landing.ts` and `extras.ts`) where it has
 * one; Cluster, Runtime Inspector and Event Intelligence have their own.
 */
const CARDS: readonly Card[] = [
  { key: 'clusters', icon: 'cluster', label: 'Clusters', tip: 'Every cluster your kubeconfig names, in one window.' },
  { key: 'overview', icon: 'overview', label: 'Cluster', tip: 'Nodes, workloads and capacity at a glance.', page: '' },
  { key: 'netinspect', icon: 'topology', label: 'Network Inspector', tip: 'Would one pod reach another? Read from the rules.', extra: 'netinspect', page: 'x/netinspect' },
  { key: 'runtime', icon: 'coffee', label: 'Runtime Inspector', tip: 'Java, Go and Node.js, inspected on a click.', extra: 'runtime', page: 'x/runtime' },
  { key: 'events', icon: 'pulse', label: 'Event Intelligence', tip: 'Events grouped by cause, under what changed.', extra: 'events', page: 'x/events' },
  { key: 'extras', icon: 'extra', label: 'Extras', tip: 'Pages for what only some clusters run, switched on per cluster.' },
];

/** The welcome's words, the site's hero (#107): the one screen with a sentence. */
const TAGLINE = 'The free Kubernetes console.';
const INTRO = 'Every cluster in your kubeconfig in one window, from a single binary on your machine or a Helm chart in your cluster.';

/**
 * Where a card leads, on the cluster in the address when there is one.
 * Settings › Extra is asked for that cluster (`?cluster=`), so its switches are
 * that cluster's and not the first one listed.
 */
function cardHref(card: Card, cluster: string | undefined, on: ReadonlySet<string>): string {
  const extras = cluster === undefined ? '/settings/extra' : `/settings/extra?cluster=${encodeURIComponent(cluster)}`;
  if (card.key === 'clusters') return '/';
  if (card.page === undefined) return extras;
  if (cluster === undefined) return card.extra === undefined ? '/' : extras;
  if (card.extra !== undefined && !on.has(card.extra)) return extras;
  return card.page === '' ? clusterPath(cluster) : `${clusterPath(cluster)}/${card.page}`;
}

/** A click the browser keeps for itself: a new tab or window, not this page. */
function elsewhere(event: MouseEvent<HTMLAnchorElement>): boolean {
  return event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey;
}

export function WhatsNewDialog(): ReactNode {
  const { release, shown, unseen, failed, close } = useWhatsNew();
  if (shown === null || release === undefined) return null;
  const news = shown.kind === 'news';
  const title = shown.kind === 'welcome' ? 'Welcome to KubeTower' : news ? "What's new" : `KubeTower ${release}`;
  return (
    <Dialog title={title} onClose={close} layer={KeyLayer.Dialog} size="wide" place={news ? 'top' : 'center'} showClose={false}>
      <div data-whats-new={shown.kind} className="flex flex-col gap-4">
        {shown.kind === 'news' ? <News releases={shown.releases} unseen={unseen} onOpen={close} /> : <Welcome onOpen={close} />}
        <div className={`flex flex-wrap items-center gap-3 ${dialogFoot}`} data-whats-new-foot="">
          <MoreBelow />
          {news ? <ChangelogLink /> : null}
          {/* Always in the dialog, so a screen reader announces "Not saved" as it arrives. */}
          <span role="status" data-whats-new-status="">
            {failed !== undefined ? (
              <span className="text-bad" title={failed} data-whats-new-failed="">
                Not saved
              </span>
            ) : null}
          </span>
          <button type="button" className={`ml-auto ${btnPrimary} ${smallTouch}`} onClick={close} data-whats-new-done="" data-dialog-focus="">
            {news ? 'Close' : 'Get started'}
          </button>
        </div>
      </div>
    </Dialog>
  );
}

/** A fade over the bottom of the dialog's scroll while more of it is below. */
function MoreBelow(): ReactNode {
  const mark = useRef<HTMLSpanElement>(null);
  const more = useMoreBelow(() => mark.current?.closest('[data-dialog-body]'));
  return (
    <span
      ref={mark}
      aria-hidden="true"
      data-whats-new-more={more ? '' : undefined}
      className={`pointer-events-none absolute -inset-x-4 bottom-full h-10 bg-linear-to-t from-panel to-transparent transition-opacity ${more ? 'opacity-100' : 'opacity-0'}`}
    />
  );
}

/**
 * The repository's CHANGELOG, from the settings read: asked only once news is
 * drawn, so a dialog with no news reads nothing more.
 */
function ChangelogLink(): ReactNode {
  const repository = externalHref(useSettings().data?.info.repositoryUrl);
  if (repository === undefined) return null;
  return (
    <a
      href={`${repository.replace(/\/+$/, '')}/blob/main/CHANGELOG.md`}
      target="_blank"
      rel="noopener noreferrer"
      className={`inline-flex items-center gap-1 text-accent underline underline-offset-2 ${focusRing}`}
      data-whats-new-changelog=""
    >
      Changelog
      <Icon name="external" />
    </a>
  );
}

/**
 * One release at a time: its number in large, what the changelog calls it, a
 * tile with its emblem for each extra that is new or drawn anew, then what is
 * new and what is fixed. The others, if any, are a row above it, each under the emblem
 * of the extra it is about or the console's mark, those not seen yet in full
 * ink. Every word is the CHANGELOG's: nothing else to keep in step.
 *
 * The row, the number and the two buttons stay where they are from one release
 * to the next, whatever its length: only what is under them grows or scrolls.
 */
function News({ releases, unseen, onOpen }: { releases: readonly Release[]; unseen: number; onOpen: () => void }): ReactNode {
  const [picked, setPicked] = useState(releases[0]?.version);
  const at = Math.max(0, releases.findIndex((each) => each.version === picked));
  const one = releases[at];
  const panel = useId();
  const head = useRef<HTMLDivElement>(null);
  // A release starts at its first line. Where the head scrolls with the rest, in a low window, moving it would move the buttons.
  useEffect(() => {
    const box = head.current?.closest('[data-dialog-body]');
    if (head.current !== null && box instanceof HTMLElement && getComputedStyle(head.current).position === 'sticky') box.scrollTop = 0;
  }, [at]);
  // What is reached with Tab stops under the head, not behind it.
  useEffect(() => {
    const held = head.current;
    if (held === null || typeof ResizeObserver === 'undefined') return undefined;
    const sized = new ResizeObserver(() => {
      const sticks = getComputedStyle(held).position === 'sticky';
      held.parentElement?.style.setProperty('--whats-new-head', sticks ? `${String(held.offsetHeight)}px` : '0px');
    });
    sized.observe(held);
    return () => sized.disconnect();
  }, []);
  if (one === undefined) return null;
  const step = (to: number): void => setPicked(releases[to]?.version);
  return (
    <div className="flex flex-col" data-whats-new-release={one.version}>
      <div ref={head} className="-top-3 z-10 -mx-1 -mt-3 flex flex-col gap-4 bg-panel px-1 pt-3 pb-4 [@media(min-height:32rem)]:sticky" data-whats-new-head="">
        {releases.length > 1 ? <Releases releases={releases} unseen={unseen} at={at} panel={panel} onPick={step} /> : null}
        <div className="flex items-start gap-3">
          <div className="min-w-0 flex-1">
            <p className="text-4xl font-semibold tabular-nums">{one.version}</p>
            {one.name === undefined ? null : <p className="text-base text-muted">{one.name}</p>}
          </div>
          {releases.length > 1 ? (
            <span className="flex shrink-0 gap-1">
              <Step label="Older release" glyph="‹" to={releases[at + 1]?.version} onPick={() => step(at + 1)} />
              <Step label="Newer release" glyph="›" to={releases[at - 1]?.version} onPick={() => step(at - 1)} />
            </span>
          ) : null}
        </div>
      </div>
      <section id={panel} {...(releases.length > 1 ? { role: 'tabpanel' } : {})} aria-label={one.version} className="flex min-w-0 flex-col gap-4">
        <Highlights of={one.highlights} onOpen={onOpen} />
      </section>
    </div>
  );
}

function Step({ label, glyph, to, onPick }: { label: string; glyph: string; to: string | undefined; onPick: () => void }): ReactNode {
  return (
    <button
      type="button"
      aria-label={to === undefined ? label : `${label}: ${to}`}
      title={to}
      aria-disabled={to === undefined || undefined}
      onClick={to === undefined ? undefined : onPick}
      className={`grid size-8 place-items-center rounded-md border border-line hover:bg-panel-2 aria-disabled:opacity-40 pointer-coarse:size-11 ${focusRing}`}
    >
      <span aria-hidden="true" className="text-lg leading-none">
        {glyph}
      </span>
    </button>
  );
}

/** The releases, oldest at the left: one stop for Tab, the arrows inside. No
 *  scrollbar: the arrows beside the version, the keyboard and a finger move it. */
function Releases({ releases, unseen, at, panel, onPick }: { releases: readonly Release[]; unseen: number; at: number; panel: string; onPick: (to: number) => void }): ReactNode {
  const row = useRef<HTMLDivElement>(null);
  // The picked release is kept in view: when another is picked, and when the row gets narrower, as a phone is turned.
  useEffect(() => {
    const all = row.current;
    if (all === null) return undefined;
    const follow = (): void => {
      const picked = all.querySelector<HTMLElement>('[aria-selected="true"]');
      if (picked === null) return;
      // The row alone moves: `scrollIntoView` could move the page behind it too.
      const [left, right] = [picked.offsetLeft - all.offsetLeft, picked.offsetLeft - all.offsetLeft + picked.offsetWidth];
      if (left < all.scrollLeft) all.scrollLeft = left - 4;
      else if (right > all.scrollLeft + all.clientWidth) all.scrollLeft = right - all.clientWidth + 4;
    };
    follow();
    const sized = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(follow);
    sized?.observe(all);
    return () => sized?.disconnect();
  }, [at]);
  const onKey = (event: KeyboardEvent<HTMLDivElement>): void => {
    const last = releases.length - 1;
    const to = { ArrowLeft: Math.min(last, at + 1), ArrowRight: Math.max(0, at - 1), Home: last, End: 0 }[event.key];
    if (to === undefined) return;
    event.preventDefault();
    onPick(to);
    row.current?.querySelector<HTMLElement>(`[data-whats-new-pick="${releases[to]?.version ?? ''}"]`)?.focus();
  };
  return (
    <div ref={row} role="tablist" aria-label="Releases" onKeyDown={onKey} className="-mx-1 flex items-end gap-1 overflow-x-auto px-1 py-1 [scrollbar-width:none]" data-whats-new-row="">
      {[...releases].reverse().map((each) => {
        const on = each === releases[at];
        const fresh = releases.indexOf(each) < unseen;
        return (
          <button
            key={each.version}
            type="button"
            role="tab"
            aria-selected={on}
            aria-controls={panel}
            tabIndex={on ? 0 : -1}
            onClick={() => onPick(releases.indexOf(each))}
            data-whats-new-pick={each.version}
            data-unseen={fresh ? '' : undefined}
            // `relative`: its hidden words are placed from here, or they widen the dialog.
            className={`relative flex shrink-0 flex-col items-center gap-1 rounded-lg border px-2.5 py-1.5 ${on ? 'border-accent bg-panel-2 text-fg' : 'border-transparent text-muted hover:bg-panel-2'} ${focusRing}`}
          >
            <Brings of={each.highlights} />
            <span className={`text-xs tabular-nums ${fresh ? 'font-semibold text-fg' : 'font-medium'}`}>{each.version}</span>
            {fresh ? <span className="sr-only">, not seen yet</span> : null}
          </button>
        );
      })}
    </div>
  );
}

/** The shipped extra a line names, by its menu label: "Postgres (CNPG)" is either name. */
function useNamed(): (title: string) => Extension | undefined {
  const shipped = useShellIfPresent()?.extensions;
  return (title) => shipped?.find((own) => own.nav.label.split(/[()]/).some((name) => name.trim() !== '' && ` ${title.replace(/[^\p{L}\p{N}]+/gu, ' ')} `.includes(` ${name.trim()} `)));
}

/** What a release is about: the extra it introduces or redraws, else the first
 *  one it names, else the console itself. */
function Brings({ of }: { of: readonly Highlight[] }): ReactNode {
  const shipped = useShellIfPresent()?.extensions;
  const named = useNamed();
  const key = of.find((each) => each.extra !== undefined)?.extra ?? of.map((each) => named(each.title)?.key).find((each) => each !== undefined);
  return <span className="flex h-11 items-center justify-center">{key === undefined ? <Mark className="size-6" /> : <Emblem name={shipped?.find((own) => own.key === key)?.emblem} of={key} width={54} />}</span>;
}

function Highlights({ of, onOpen }: { of: readonly Highlight[]; onOpen: () => void }): ReactNode {
  const shipped = useShellIfPresent()?.extensions;
  const cluster = useMatch('/c/:cluster/*')?.params.cluster;
  const extensions = useExtensions(cluster);
  const on = new Set(extensions.data?.state === 'ok' ? extensions.data.items.filter((one) => one.enabled).map((one) => one.key) : []);
  const openSettings = useOpenSettings().onClick;
  // Its page where it is on, its switch where it is off or no cluster is open.
  const hrefOf = (key: string) => cardHref({ key, icon: 'extra', label: '', tip: '', extra: key, page: shipped?.find((own) => own.key === key)?.nav.path ?? `x/${key}` }, cluster, on);
  const onClick = (href: string) => (event: MouseEvent<HTMLAnchorElement>): void => {
    if (elsewhere(event)) return;
    if (href.startsWith('/settings/')) openSettings(href)(event);
    onOpen();
  };
  const extras = of.filter((each) => each.extra !== undefined);
  const groups = ([['changed', 'Changed'], ['added', 'New'], ['fixed', 'Fixed']] as const)
    .map(([kind, label]) => ({ kind, label, of: of.filter((each) => each.kind === kind && each.extra === undefined) }))
    .filter((group) => group.of.length > 0);
  return (
    <>
      {extras.length === 0 ? null : (
        <ul className={`grid gap-3 ${extras.length > 1 ? 'sm:grid-cols-2' : ''}`}>
          {extras.map((each) => (
            <li key={each.title} data-highlight={each.kind} data-highlight-extra={each.extra} className="min-w-0">
              <Link
                to={hrefOf(each.extra ?? '')}
                onClick={onClick(hrefOf(each.extra ?? ''))}
                className={`flex h-full min-w-0 items-center gap-3 rounded-xl border border-line bg-bg/60 p-3 hover:border-accent/60 hover:bg-panel-2 scroll-mt-(--whats-new-head) scroll-mb-16 ${focusRing}`}
              >
                <span className="flex w-28 shrink-0 justify-center">
                  <Emblem name={shipped?.find((own) => own.key === each.extra)?.emblem} of={each.extra ?? ''} width={112} />
                </span>
                <span className="flex min-w-0 flex-col gap-1">
                  <span className="text-xs font-semibold text-muted">{each.kind === 'changed' ? 'Redrawn' : 'New extra'}</span>
                  <span className="text-base font-medium">{each.title}</span>
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}
      {groups.length === 0 ? null : (
        <div className={`grid gap-x-6 gap-y-4 ${groups.length > 1 ? 'sm:grid-cols-2' : ''}`}>
          {groups.map((group) => (
            <Group key={group.kind} {...group} />
          ))}
        </div>
      )}
    </>
  );
}

/** One list, its lines led by the shape of what they are. */
function Group({ kind, label, of }: { kind: Highlight['kind']; label: string; of: readonly Highlight[] }): ReactNode {
  return (
    <div className="flex min-w-0 flex-col gap-2" data-whats-new-group={kind}>
      <h3 className="text-xs font-semibold text-muted">{label}</h3>
      <ul className="flex min-w-0 flex-col gap-2">
        {of.map((each) => (
          <li key={each.title} data-highlight={kind} className="flex min-w-0 items-start gap-2.5">
            <Glyph kind={kind} />
            <span className="min-w-0 text-fg">{each.title}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

/** A plate for what is new, one drawn again over its outline for what changed, an outlined one with a check for what is fixed. */
function Glyph({ kind }: { kind: Highlight['kind'] }): ReactNode {
  return (
    <span aria-hidden="true" className="flex h-[1lh] shrink-0 items-center" data-glyph={kind}>
      <svg viewBox="0 0 20 14" className="h-3.5 w-5">
        {kind === 'added' ? (
          <>
            <path d="M1 6 L10 10.5 L19 6 L19 8.5 L10 13 L1 8.5 Z" className="fill-deck/60" />
            <path d="M10 1.5 L19 6 L10 10.5 L1 6 Z" className="fill-deck" />
          </>
        ) : kind === 'changed' ? (
          <>
            <path d="M1 8.5 L10 13 L19 8.5" className="fill-none stroke-muted" strokeWidth={1.2} />
            <path d="M10 1.5 L19 6 L10 10.5 L1 6 Z" className="fill-deck/30 stroke-deck" strokeWidth={1.2} />
          </>
        ) : (
          <>
            <path d="M10 1 L19 7 L10 13 L1 7 Z" className="fill-none stroke-muted" strokeWidth={1.2} />
            <path d="M7 7 L9.2 9 L13 5" className="fill-none stroke-fg" strokeWidth={1.6} strokeLinecap="round" strokeLinejoin="round" />
          </>
        )}
      </svg>
    </span>
  );
}

/** The logo, and a card per view: a click opens it and closes the dialog. */
function Welcome({ onOpen }: { onOpen: () => void }): ReactNode {
  const match = useMatch('/c/:cluster/*');
  const cluster = match?.params.cluster;
  const extensions = useExtensions(cluster);
  const on = new Set(extensions.data?.state === 'ok' ? extensions.data.items.filter((one) => one.enabled).map((one) => one.key) : []);
  return (
    <div className="flex flex-col items-center gap-4" data-whats-new-welcome="">
      <Mark className="size-16" />
      <div className="flex flex-col items-center gap-1 text-center">
        <p className="text-base font-medium text-fg" data-whats-new-tagline="">
          {TAGLINE}
        </p>
        <p className="max-w-xl text-muted" data-whats-new-intro="">
          {INTRO}
        </p>
      </div>
      <ul className="grid w-full grid-cols-2 gap-2 sm:grid-cols-3" data-whats-new-cards="">
        {CARDS.map((card) => (
          <WelcomeCard key={card.key} card={card} href={cardHref(card, cluster, on)} onOpen={onOpen} />
        ))}
      </ul>
    </div>
  );
}

/**
 * One card: its icon, its label and its line, which is also the link's
 * description (`aria-describedby`), never a `title` that reaches neither a
 * keyboard nor a touch screen.
 */
function WelcomeCard({ card, href, onOpen }: { card: Card; href: string; onOpen: () => void }): ReactNode {
  const tip = useId();
  const openSettings = useOpenSettings().onClick;
  // A Ctrl-, Shift- or middle-click opens the view elsewhere: this dialog stays,
  // and nothing is recorded. Settings is opened the console's way, with Back.
  const onClick = (event: MouseEvent<HTMLAnchorElement>): void => {
    if (elsewhere(event)) return;
    if (href.startsWith('/settings/')) openSettings(href)(event);
    onOpen();
  };
  return (
    <li className="min-w-0">
      <Link
        to={href}
        onClick={onClick}
        aria-describedby={tip}
        data-whats-new-card={card.key}
        className={`flex h-full min-w-0 flex-col items-center gap-2 rounded-lg border border-line px-2 py-3 text-center hover:border-accent/60 hover:bg-white/5 ${focusRing}`}
      >
        <span aria-hidden="true" className="grid size-10 place-items-center rounded-lg border border-accent/40 bg-accent/10 text-accent [--icon:calc(var(--spacing)*5)]">
          <Icon name={card.icon} />
        </span>
        <span className="min-w-0 truncate font-medium text-fg">{card.label}</span>
        <span id={tip} data-whats-new-tip="" className="text-2xs text-muted">
          {card.tip}
        </span>
      </Link>
    </li>
  );
}
