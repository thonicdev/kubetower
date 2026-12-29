import { type ReactNode } from 'react';
import { NavLink, Navigate, useLocation, useParams, useSearchParams } from 'react-router';

import { BackArrow } from '../../components/PageHeader';
import { focusRing } from '../../focus';
import { KeyLayer } from '../../keyboard/layers';
import { useKeyLayer } from '../../keyboard/useKeyLayer';
import { useDeclarePageFacts } from '../../shell/pageFacts';
import { useNoteSettingsScroll, useSettingsBack } from '../../shell/settingsOrigin';
import { CLUSTER_PARAM, useExtraTab, useSettings, type ExtraTab as ExtraTabState } from './data';
import { AboutTab } from './AboutTab';
import { AuditTab } from './AuditTab';
import { ClustersTab } from './ClustersTab';
import { COLUMNS_HASH } from './ColumnsCard';
import { CustomExtras } from './CustomExtras';
import { ExtraTab } from './ExtraTab';
import { GeneralTab } from './GeneralTab';
import { UpdateBanner } from './UpdateControl';
import { useForgetRefusals } from './updateInstall';

/**
 * The console's settings, at `/settings/:tab`.
 *
 * ## Each tab is a real address
 *
 * The addressability is deliberate: a `useState` tab strip loses reload
 * and loses a bookmark, and this is the page somebody is told to open by
 * somebody else. `TABS` is the vocabulary in **one place** so a tab renamed here
 * cannot leave a link pointing at one that no longer exists.
 *
 * **The Extra tab is drawn only where there is something to show.** One tile per
 * extension the build carries, every one off until it is turned on, with a
 * button to turn it on and the extension's own settings. In a cluster the
 * chart's values (`KT_EXTRAS`) say which may be turned on, and a person holding
 * the `use` permission on one turns it on; the listing says per row whether this
 * person may, and why not (`ExtraTab.tsx`). Drawn on any profile only where the
 * listing names at least one extra (`useExtraTab`). A build that carries none
 * has no such tab, and `/settings/extra` is not a dead address: where the tab is
 * not drawn it lands on General like any other stale bookmark, so removing a tab
 * needs no redirect of its own.
 *
 * ## The whole width
 *
 * The page uses the whole width of the screen rather than a narrow column. A
 * form label must not sit a screen away from its control, and that is each
 * tab's job: General lays its sections out as cards in a grid
 * that adds a column as the screen widens, so a section is never wider than a
 * card, Clusters is one table of the contexts (`ClustersTab.tsx`), Extra draws
 * its tiles the same way, Audit is one table of the console's
 * audit records (`AuditTab.tsx`), and About is one small card.
 *
 * ## The way back
 *
 * Opened from a console page, Settings draws « ← Back » before its title,
 * with the page's whole address in its tooltip. It returns to that page
 * exactly - its address and its scroll - and Escape does the same where no
 * dialog, menu or text field holds the key. The tabs replace the history entry
 * and carry the origin along, so the browser's Back leaves Settings in one
 * press. `../../shell/settingsOrigin.ts` holds the mechanism.
 *
 * **Anything unrecognized lands on General** rather than on an empty panel.
 * A stale bookmark is a stale bookmark, not an error page. The two tabs that
 * had another name lead to where they went: `infos` is About, and `columns` is
 * a card of General.
 *
 * ## One update button on a screen
 *
 * The banner is on every tab but About, whose update line has the button. Where
 * the settings cannot be read again there is no line: the banner is back, with
 * the step of the update and its way out.
 *
 * ## What is deliberately not here
 *
 * **Emptying the archive.** There is no control for it: `ClearRequest.scope` is
 * `preferences | clusterState | all` and has no arm for the archive. It would
 * be a **destructive** act needing either a fourth scope or an endpoint of its
 * own, so it is not offered here.
 *
 * **A read-only guardrail section and a change-password section** are not built
 * here either.
 */

/** The tabs, and the vocabulary in one place. */
const TABS = [
  { key: 'general', label: 'General' },
  { key: 'clusters', label: 'Clusters' },
  { key: 'extra', label: 'Extra' },
  { key: 'audit', label: 'Audit' },
  { key: 'about', label: 'About' },
] as const;

/** One tab: the look of `Tabs`, on a link. A finger's 44 px are past the
 *  drawing. On the narrowest phone the five are smaller and share the line, to
 *  stay on one whatever the font, and the room around them makes up for it. */
const TAB =
  'relative shrink-0 border-b-2 px-2 py-1.5 text-sm whitespace-nowrap md:px-3 pointer-coarse:min-w-11 ' +
  'max-[389px]:px-1.5 ' + // style-allow: the phones between, whose five tabs need 20 px less for one line
  'max-[359px]:min-w-0! max-[359px]:px-0.5 max-[359px]:text-xs max-[359px]:after:-top-1.75! max-[359px]:after:-bottom-2.25! ' + // style-allow: the narrowest phones, under the theme's first step
  'pointer-coarse:after:absolute pointer-coarse:after:inset-x-0 pointer-coarse:after:-top-1.25 ' +
  `pointer-coarse:after:-bottom-1.75 pointer-coarse:after:content-[''] ${focusRing}`;

const TABS_ROW =
  'relative z-1 flex flex-wrap border-b border-line md:gap-x-1 pointer-coarse:gap-y-3 ' +
  'max-[359px]:justify-between'; // style-allow: the narrowest phones, as for TAB

type TabKey = (typeof TABS)[number]['key'];

function isTab(value: string | undefined): value is TabKey {
  return TABS.some((tab) => tab.key === value);
}

export function SettingsPage(): ReactNode {
  const { tab } = useParams<{ tab: string }>();
  const settings = useSettings();
  const extra = useExtraTab();
  const asked = useSearchParams()[0].get(CLUSTER_PARAM);
  const carried = asked === null ? '' : `?${CLUSTER_PARAM}=${encodeURIComponent(asked)}`;
  // Where Settings was opened from, carried in the history entry's state, and
  // forwarded by every move inside Settings.
  const { state } = useLocation();
  const way = useSettingsBack();
  useNoteSettingsScroll(way?.origin);
  // SettingsBack.test.tsx finds this claim by this component's name, read in
  // the call stack: rename it, or move the claim to another function, there too.
  useKeyLayer(
    KeyLayer.Page,
    (event) => {
      if (event.key !== 'Escape' || way === undefined || editing(event.target)) return false;
      way.back();
      return true;
    },
    way !== undefined,
  );
  // The tabs this console draws: Extra only where `useExtraTab` says so.
  const drawn = TABS.filter((one) => one.key !== 'extra' || extra.state === 'shown');
  // For the banner and for About's update line alike, and here because the
  // banner is not on every tab.
  useForgetRefusals(useLocation().pathname);
  // The tab title and the breadcrumb's last segment. A page that declares
  // nothing leaves the window titled "KubeTower" alone, which is a taskbar of
  // identical entries.
  // Declared above the redirect: a hook behind a condition changes the hook
  // order with the address.
  useDeclarePageFacts({
    title: `Settings / ${TABS.find((one) => one.key === tab)?.label ?? 'General'}`,
  });

  if (tab === 'infos') return <Navigate to={`/settings/about${carried}`} state={state} replace />;
  if (tab === 'columns') return <Navigate to={`/settings/general${carried}${COLUMNS_HASH}`} state={state} replace />;
  // A stale bookmark or a hand-edited address. It lands on General rather than
  // on an empty panel or a 404; the page the user wanted is one of the tabs.
  if (!isTab(tab)) return <Navigate to={`/settings/general${carried}`} state={state} replace />;
  // Extra where this console draws no Extra tab is a stale address like any
  // other. Not while that is still being read: a reload of the tab would
  // otherwise land on General before the answer came in.
  if (tab === 'extra' && extra.state === 'none') return <Navigate to={`/settings/general${carried}`} state={state} replace />;

  return (
    // The whole width: the menu column is gone on this route (`Menu.tsx`), and
    // each tab lays its sections out in a grid of cards rather than stretching
    // one form across it. Not centered - the page starts at the rail's edge like
    // every other.
    <div className="flex w-full min-w-0 flex-col gap-4 p-4">
      <header className="flex flex-wrap items-center gap-3">
        {way === undefined ? null : (
          <BackArrow onClick={way.back} title={way.origin.path} data-settings-back={way.origin.path} />
        )}
        <h1 className="text-xl font-medium">Settings</h1>
      </header>

      {tab === 'about' && !settings.isError ? null : <UpdateBanner />}

      <nav aria-label="Settings sections" className={TABS_ROW}>
        {drawn.map((each) => (
          <NavLink
            key={each.key}
            to={`/settings/${each.key}${carried}`}
            state={state}
            replace
            className={({ isActive }) =>
              `${TAB} ${isActive ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg'}`
            }
          >
            {each.label}
          </NavLink>
        ))}
      </nav>

      {settings.isPending ? (
        <p role="status" className="text-sm text-muted">
          Reading the settings…
        </p>
      ) : settings.isError ? (
        // Not one of the six states, and it must not be dressed as one. Settings
        // are this process's own file: they cannot be unreachable, and a file the
        // console cannot read is a broken console.
        <div role="alert" className="rounded-lg border border-line bg-panel-2 p-3 text-sm">
          <p className="font-medium text-bad">The console could not read its own settings</p>
          <p className="mt-1 break-words text-muted">
            {settings.error instanceof Error ? settings.error.message : 'No reason was given.'}
          </p>
          <p className="mt-1 text-muted">
            That is a fault in this console rather than anything about a cluster.
          </p>
        </div>
      ) : (
        <Tab tab={tab} settings={settings.data} extra={extra} cluster={asked ?? undefined} />
      )}
    </div>
  );
}

/** Inputs that take no typing: Escape on one of them still goes back. */
const PRESSED = new Set(['checkbox', 'radio', 'button', 'submit', 'reset', 'range', 'color', 'file', 'image']);

/** A field being typed in keeps its own Escape. */
function editing(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  if (target.isContentEditable || target.closest('textarea, select, [contenteditable="true"]') !== null) return true;
  const input = target.closest('input');
  return input !== null && !PRESSED.has(input.type);
}

function Tab({
  tab,
  settings,
  extra,
  cluster,
}: {
  tab: TabKey;
  cluster?: string | undefined;
  settings: ReturnType<typeof useSettings>['data'] & object;
  extra: ExtraTabState;
}): ReactNode {
  switch (tab) {
    case 'extra':
      return extra.state === 'shown' ? (
        <div className="flex flex-col gap-6">
          <ExtraTab cluster={extra.cluster} clusters={extra.clusters} items={extra.items} />
          <CustomExtras cluster={extra.cluster} />
        </div>
      ) : (
        <p role="status" className="text-sm text-muted">
          Reading which extra pages this console carries…
        </p>
      );
    case 'clusters':
      return <ClustersTab />;
    case 'audit':
      return <AuditTab />;
    case 'about':
      return <AboutTab info={settings.info} />;
    default:
      return <GeneralTab settings={settings} cluster={cluster} />;
  }
}
