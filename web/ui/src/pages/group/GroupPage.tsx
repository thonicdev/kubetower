import { useEffect, type ReactNode } from 'react';
import { useParams } from 'react-router';

import { useNamespaces, useNav, useNavGroup, useNavOccupancy, type NavGroup, type Ref } from '../../api';
import { clusterPath } from '../../clusters/clusterPath';
import { BreakableName } from '../../components/BreakableName';
import { Icon } from '../../components/Icon';
import { NamespaceMenu, namespaceNote, namespacesOf } from '../../components/NamespaceMenu';
import { Pill } from '../../components/Pill';
import { useUrlList } from '../../components/useUrlList';
import { CUSTOM_HEADING, EXTRA_PAGE, FAVOURITES_PAGE, GROUP, isApiGroup } from '../../router/pages';
import { glyphForEntry, glyphForGroup } from '../../shell/kindGlyph';
import { useKindsChoice } from '../../shell/kindsMemory';
import { rememberNamespaces } from '../../shell/namespaceMemory';
import { rememberedGroup } from '../../shell/navMemory';
import { useDeclarePageFacts } from '../../shell/pageFacts';
import { kindSlugOf, unusedKind } from '../../shell/unusedKinds';
import { ValueView } from '../../state/Result';
import type { TroubleEntry } from '../overview/data';
import { Panel } from '../overview/Panel';
import { HeadState } from '../overview/Tiles';
import { TroubleList } from '../overview/TroubleList';
import { useGroupPage, type GroupAnswer } from './data';
import { ExtraPage } from './ExtraPage';
import { FavouritesPage } from './FavouritesPage';
import { KindTile, TILES } from './KindTile';

/** The page of one of the menu's headings: a tile per kind the menu lists under
 *  it, and what is not in the state it should be in. */
export function GroupPage(): ReactNode {
  const { cluster = '', group = '' } = useParams<{ cluster: string; group: string }>();
  if (group === EXTRA_PAGE) return <ExtraPage key={cluster} cluster={cluster} />;
  return group === FAVOURITES_PAGE ? <FavouritesPage key={cluster} cluster={cluster} /> : <HeadingPage cluster={cluster} group={group} />;
}

function HeadingPage({ cluster, group }: { cluster: string; group: string }): ReactNode {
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
      className={TILES}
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
