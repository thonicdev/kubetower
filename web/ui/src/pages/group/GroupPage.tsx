import { useEffect, type ReactNode } from 'react';
import { Link, useParams } from 'react-router';

import { useNamespaces, useNav, useNavGroup, useNavOccupancy, type NavGroup, type Ref, type ValueResult } from '../../api';
import { clusterPath } from '../../clusters/clusterPath';
import { BreakableName } from '../../components/BreakableName';
import { Icon, type IconName } from '../../components/Icon';
import { NamespaceMenu, namespaceNote, namespacesOf } from '../../components/NamespaceMenu';
import { Pill } from '../../components/Pill';
import { useUrlList } from '../../components/useUrlList';
import { focusRingTight } from '../../focus';
import { CUSTOM_HEADING, GROUP, isApiGroup } from '../../router/pages';
import { glyphForEntry, glyphForGroup } from '../../shell/kindGlyph';
import { useKindsChoice } from '../../shell/kindsMemory';
import { rememberNamespaces, withNamespaces } from '../../shell/namespaceMemory';
import { rememberedGroup } from '../../shell/navMemory';
import { useDeclarePageFacts } from '../../shell/pageFacts';
import { kindSlugOf, unusedKind } from '../../shell/unusedKinds';
import { ValueView } from '../../state/Result';
import { ToneDot } from '../overview/Bits';
import type { TroubleEntry } from '../overview/data';
import { Panel } from '../overview/Panel';
import { HeadState } from '../overview/Tiles';
import { TroubleList } from '../overview/TroubleList';
import { useGroupPage, type GroupAnswer, type GroupKind } from './data';

/** The page of one of the menu's headings: a tile per kind the menu lists under
 *  it, and what is not in the state it should be in. */
export function GroupPage(): ReactNode {
  const { cluster = '', group = '' } = useParams<{ cluster: string; group: string }>();
  const [picked, setNamespaces] = useUrlList('namespace');
  // Custom Resources and its API groups are about definitions, which are in no
  // namespace, and their kinds are the ones the menu fetches apart.
  const custom = group === CUSTOM_HEADING || isApiGroup(group);
  const namespaces = custom ? NOWHERE : picked;
  const nav = useNav(cluster);
  const deferred = useNavGroup(cluster, CUSTOM_HEADING, custom, rememberedGroup(cluster, CUSTOM_HEADING));
  const available = useNamespaces(cluster);
  const page = useGroupPage(cluster, group, namespaces);
  const filed = deferred.data?.state === 'ok' ? deferred.data.data : undefined;
  const listed = nav.data?.state === 'ok' ? nav.data.data.groups.find((one) => one.key === group) : undefined;
  const heading = !custom ? listed : isApiGroup(group) ? filed?.groups?.find((one) => one.key === group) : filed;
  const title = heading?.label ?? group;
  // While the kinds served are not all known, one of them may be missing here.
  const known = custom ? filed !== undefined && filed.accessNote === undefined : nav.data?.state === 'ok' && nav.data.data.discovery === undefined;
  useDeclarePageFacts({ title });

  // The choice is the cluster's, as on a list: the kind only says that lists
  // of this cluster have namespaces.
  const chosen = namespaces.join(',');
  useEffect(() => {
    if (chosen !== '') rememberNamespaces(cluster, 'pods', chosen.split(','));
  }, [cluster, chosen]);

  const tiles = (kinds: GroupAnswer['kinds']) =>
    heading === undefined ? null : <Tiles cluster={cluster} heading={heading} kinds={kinds} namespaces={namespaces} />;
  return (
    <div className="flex w-full min-w-0 flex-col gap-4 p-4" data-group-page={group}>
      <header className="flex flex-wrap items-center gap-3">
        <span className="flex min-w-0 items-center gap-3">
          <span className="text-muted [--icon:calc(var(--spacing)*5)]">
            <Icon name={glyphForGroup(group)} />
          </span>
          <h1 className="min-w-0 text-xl font-medium wrap-anywhere">
            <BreakableName name={title} />
          </h1>
        </span>
        {known && page.data?.state === 'ok' && nothingWrong(page.data.data) ? (
          <span data-group-fine="">
            <HeadState tone="ok">{custom ? 'No definition in trouble' : group === 'workloads' ? 'No workload in trouble' : 'Nothing in trouble'}</HeadState>
          </span>
        ) : null}
        {page.data?.state === 'ok' && page.data.data.accessNote !== undefined ? (
          <Pill neutral="muted" title={page.data.data.accessNote}>
            Your namespaces
          </Pill>
        ) : null}
        {custom ? null : (
          <span className="ml-auto">
            <NamespaceMenu
              available={namespacesOf(available.data)}
              note={namespaceNote(available.data)}
              selected={namespaces}
              onChange={(next) => {
                setNamespaces(next);
                rememberNamespaces(cluster, 'pods', next);
              }}
            />
          </span>
        )}
      </header>
      <ValueView query={page} what="this page">
        {(answer) => (
          <>
            {custom && filed?.note !== undefined ? <p className="text-sm text-muted">{filed.note}</p> : null}
            {custom ? (
              <ValueView query={deferred} what="the kinds">
                {() => tiles(answer.kinds)}
              </ValueView>
            ) : (
              <ValueView query={nav} what="the kinds">
                {() => tiles(answer.kinds)}
              </ValueView>
            )}
            <Trouble answer={answer} group={group} />
          </>
        )}
      </ValueView>
    </div>
  );
}

const NOWHERE: readonly string[] = [];

/** Said only of a page read whole: a kind that did not answer may be the one in
 *  trouble. */
function nothingWrong(answer: GroupAnswer): boolean {
  return whole(answer) && (answer.trouble.state === 'empty' || (answer.trouble.state === 'ok' && faults(answer.trouble.items).length === 0));
}

/** What was stopped on purpose is in the list, in gray, and is no fault. */
function faults(rows: readonly TroubleEntry[]): readonly TroubleEntry[] {
  return rows.filter((row) => row.tone !== 'muted');
}

function whole(answer: GroupAnswer): boolean {
  return !answer.partial && answer.accessNote === undefined && Object.values(answer.kinds).every((kind) => kind.state === 'ok');
}

function Tiles({
  cluster,
  heading,
  kinds,
  namespaces,
}: {
  cluster: string;
  heading: NavGroup;
  kinds: GroupAnswer['kinds'];
  namespaces: readonly string[];
}): ReactNode {
  const occupancy = useNavOccupancy(cluster);
  const choice = useKindsChoice(cluster);
  const held = occupancy.data?.state === 'ok' && choice.ready && !choice.showUnused ? occupancy.data.data.kinds : undefined;
  const drawn = (items: readonly Ref[]) =>
    items.filter((item) => {
      const slug = kindSlugOf(item.href);
      return slug !== undefined && (held === undefined || !unusedKind(slug, held, choice.isFavourite));
    });
  return (
    <ul
      aria-label="Kinds"
      className="grid grid-cols-1 gap-3 max-sm:gap-2 sm:grid-cols-[repeat(auto-fill,minmax(calc(var(--spacing)*72),1fr))]"
    >
      {(heading.groups ?? [])
        .filter((sub) => drawn(sub.items).length > 0)
        .map((sub) => (
          <KindTile
            key={sub.key}
            slug={sub.key}
            item={{ text: sub.label, href: `${clusterPath(cluster)}/${GROUP}/${sub.key}` }}
            glyph={glyphForGroup(heading.key)}
            kind={kinds[sub.key]}
            namespaces={[]}
            ofKinds
          />
        ))}
      {drawn(heading.items).map((item) => (
        <KindTile
          key={item.href}
          slug={kindSlugOf(item.href)}
          item={item}
          glyph={glyphForEntry(item.href, heading.key)}
          kind={kinds[kindSlugOf(item.href) ?? '']}
          namespaces={item.namespaced === true ? namespaces : []}
        />
      ))}
    </ul>
  );
}

function KindTile({
  slug,
  item,
  glyph,
  kind,
  namespaces,
  ofKinds = false,
}: {
  slug: string | undefined;
  item: Ref;
  glyph: IconName;
  kind: ValueResult<GroupKind> | undefined;
  namespaces: readonly string[];
  /** The figure counts kinds, and not objects. */
  ofKinds?: boolean;
}): ReactNode {
  const read = kind?.state === 'ok' ? kind.data : undefined;
  return (
    <li
      data-kind-tile={slug}
      className="relative flex min-h-16 min-w-0 items-center gap-3 rounded-lg border border-line bg-panel px-3 py-2 hover:bg-panel-2 max-sm:min-h-14 max-[359px]:gap-2 max-[359px]:px-2" /* style-allow: the narrowest phones, where the longest kind's name was cut */
    >
      <span
        className={`grid size-9 shrink-0 place-items-center rounded-lg bg-deck/15 text-deck [--icon:calc(var(--spacing)*5)] ${read === undefined ? 'opacity-70' : ''}`}
      >
        <Icon name={glyph} />
      </span>
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="flex min-w-0 items-baseline gap-2">
          <Link
            to={withNamespaces(item.href ?? '', namespaces)}
            title={item.hint}
            className={`min-w-0 flex-1 text-sm font-semibold after:absolute after:inset-0 ${focusRingTight}`}
          >
            <BreakableName name={item.text} />
          </Link>
          {read === undefined ? null : (
            <span className="shrink-0 text-sm font-semibold tabular-nums">
              {read.more ? '≥ ' : ''}
              {read.total.toLocaleString('en-US')}
              {ofKinds ? ` ${read.total === 1 ? 'kind' : 'kinds'}` : null}
            </span>
          )}
        </span>
        {read === undefined ? (
          <span className="relative z-10 flex">
            <Pill
              neutral="muted"
              title={kind !== undefined && kind.state !== 'ok' ? kind.reason.message : 'This kind was not read.'}
            >
              {kind?.state === 'forbidden' ? 'Refused' : 'Not read'}
            </Pill>
          </span>
        ) : read.wrong.length > 0 ? (
          <span className="flex min-w-0 flex-wrap gap-x-3 text-xs">
            {read.wrong.map((one) => (
              <span key={one.word} className="flex min-w-0 items-center gap-1.5">
                <ToneDot tone={one.tone} small />
                <span className="wrap-anywhere">
                  {one.count.toLocaleString('en-US')} {one.word}
                </span>
              </span>
            ))}
          </span>
        ) : read.note === undefined ? null : (
          <span className="text-xs wrap-anywhere text-muted">{read.note}</span>
        )}
      </span>
    </li>
  );
}

function Trouble({ answer, group }: { answer: GroupAnswer; group: string }): ReactNode {
  if (answer.trouble.state !== 'ok' || answer.trouble.items.length === 0) return null;
  const rows = answer.trouble.items;
  const wrong = faults(rows).length;
  return (
    <Panel
      title={wrong === 0 ? 'Stopped' : 'Not in the state it should be in'}
      note={wrong === 0 ? String(rows.length) : `${answer.partial ? '≥ ' : ''}${String(wrong)}`}
      flush
    >
      <TroubleList rows={rows} columns {...(group === 'workloads' ? {} : { label: wrong === 0 ? 'What is stopped' : 'What is not in the state it should be in' })} />
    </Panel>
  );
}
