import { useEffect, type ReactNode } from 'react';
import { Link, useParams } from 'react-router';

import { useNamespaces, useNav, useNavOccupancy, type NavGroup, type Ref, type ValueResult } from '../../api';
import { Icon } from '../../components/Icon';
import { NamespaceMenu, namespaceNote, namespacesOf } from '../../components/NamespaceMenu';
import { Pill } from '../../components/Pill';
import { useUrlList } from '../../components/useUrlList';
import { focusRingTight } from '../../focus';
import { glyphForEntry, glyphForGroup } from '../../shell/kindGlyph';
import { useKindsChoice } from '../../shell/kindsMemory';
import { rememberNamespaces, withNamespaces } from '../../shell/namespaceMemory';
import { useDeclarePageFacts } from '../../shell/pageFacts';
import { kindSlugOf, unusedKind } from '../../shell/unusedKinds';
import { ValueView } from '../../state/Result';
import { Paged } from '../overview/Paged';
import { RefLink } from '../overview/RefLink';
import { useGroupPage, type GroupAnswer, type GroupKind, type TroubleEntry } from './data';

const ROWS = 10;
const DOT: Readonly<Record<string, string>> = { bad: 'bg-bad', warn: 'bg-warn' };
const dot = (tone: string | undefined): string => DOT[tone ?? ''] ?? 'bg-muted';

/** The page of one of the menu's headings: a tile per kind the menu lists under
 *  it, and what is not in the state it should be in. */
export function GroupPage(): ReactNode {
  const { cluster = '', group = '' } = useParams<{ cluster: string; group: string }>();
  const [namespaces, setNamespaces] = useUrlList('namespace');
  const nav = useNav(cluster);
  const available = useNamespaces(cluster);
  const page = useGroupPage(cluster, group, namespaces);
  const heading = nav.data?.state === 'ok' ? nav.data.data.groups.find((one) => one.key === group) : undefined;
  const title = heading?.label ?? group;
  useDeclarePageFacts({ title });

  // The choice is the cluster's, as on a list: the kind only says that lists
  // of this cluster have namespaces.
  const chosen = namespaces.join(',');
  useEffect(() => {
    if (chosen !== '') rememberNamespaces(cluster, 'pods', chosen.split(','));
  }, [cluster, chosen]);

  return (
    <div className="flex w-full min-w-0 flex-col gap-4 p-4" data-group-page={group}>
      <header className="flex flex-wrap items-center gap-3">
        <span className="text-muted [--icon:calc(var(--spacing)*5)]">
          <Icon name={glyphForGroup(group)} />
        </span>
        <h1 className="text-xl font-medium">{title}</h1>
        {page.data?.state === 'ok' && nothingWrong(page.data.data) ? (
          <span className="flex items-center gap-1.5 text-xs text-muted" data-group-fine="">
            <span className="size-1.5 rounded-full bg-ok" />
            Nothing in trouble
          </span>
        ) : null}
        {page.data?.state === 'ok' && page.data.data.accessNote !== undefined ? (
          <Pill neutral="muted" title={page.data.data.accessNote}>
            Your namespaces
          </Pill>
        ) : null}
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
      </header>
      <ValueView query={page} what="this page">
        {(answer) => (
          <>
            {heading === undefined ? null : (
              <Tiles cluster={cluster} heading={heading} kinds={answer.kinds} namespaces={namespaces} />
            )}
            <Trouble answer={answer} />
          </>
        )}
      </ValueView>
    </div>
  );
}

/** Said only of a page read whole: a kind that did not answer may be the one in
 *  trouble. */
function nothingWrong(answer: GroupAnswer): boolean {
  return whole(answer) && (answer.trouble.state === 'empty' || (answer.trouble.state === 'ok' && answer.trouble.items.length === 0));
}

function whole(answer: GroupAnswer): boolean {
  return answer.accessNote === undefined && Object.values(answer.kinds).every((kind) => kind.state === 'ok');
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
  const drawn = heading.items.filter((item) => {
    const slug = kindSlugOf(item.href);
    return slug !== undefined && (held === undefined || !unusedKind(slug, held, choice.isFavourite));
  });
  return (
    <ul
      aria-label="Kinds"
      className="grid grid-cols-1 gap-3 max-sm:gap-2 sm:grid-cols-[repeat(auto-fill,minmax(calc(var(--spacing)*72),1fr))]"
    >
      {drawn.map((item) => (
        <KindTile
          key={item.href}
          item={item}
          heading={heading.key}
          kind={kinds[kindSlugOf(item.href) ?? '']}
          namespaces={item.namespaced === true ? namespaces : []}
        />
      ))}
    </ul>
  );
}

function KindTile({
  item,
  heading,
  kind,
  namespaces,
}: {
  item: Ref;
  heading: string;
  kind: ValueResult<GroupKind> | undefined;
  namespaces: readonly string[];
}): ReactNode {
  const read = kind?.state === 'ok' ? kind.data : undefined;
  return (
    <li
      data-kind-tile={kindSlugOf(item.href)}
      className={`relative flex min-h-16 min-w-0 items-center gap-3 rounded-lg border border-line bg-panel px-3 py-2 hover:bg-panel-2 max-sm:min-h-14 ${read === undefined ? 'opacity-70' : ''}`}
    >
      <span className="grid size-9 shrink-0 place-items-center rounded-lg bg-deck/15 text-deck [--icon:calc(var(--spacing)*5)]">
        <Icon name={glyphForEntry(item.href, heading)} />
      </span>
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="flex min-w-0 items-baseline gap-2">
          <Link
            to={withNamespaces(item.href ?? '', namespaces)}
            title={item.hint}
            className={`min-w-0 flex-1 truncate text-sm font-semibold after:absolute after:inset-0 ${focusRingTight}`}
          >
            {item.text}
          </Link>
          {read === undefined ? null : (
            <span className="shrink-0 text-sm font-semibold tabular-nums">
              {read.more ? '≥ ' : ''}
              {read.total.toLocaleString('en-US')}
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
                <span className={`size-1.5 shrink-0 rounded-full ${dot(one.tone)}`} />
                <span className="wrap-anywhere">
                  {one.count.toLocaleString('en-US')} {one.word}
                </span>
              </span>
            ))}
          </span>
        ) : read.note === undefined ? null : (
          <span className="text-xs text-muted">{read.note}</span>
        )}
      </span>
    </li>
  );
}

function Trouble({ answer }: { answer: GroupAnswer }): ReactNode {
  if (answer.trouble.state !== 'ok' || answer.trouble.items.length === 0) return null;
  const rows = answer.trouble.items;
  return (
    <section className="rounded-lg border border-line bg-panel" data-group-trouble="">
      <h2 className="flex items-center gap-2 border-b border-line px-3 py-2 text-sm font-semibold">
        Not in the state it should be in
        <span className="font-normal text-muted tabular-nums">
          {whole(answer) ? '' : '≥ '}
          {rows.length}
        </span>
      </h2>
      <div className="[&>nav]:mt-0 [&>nav]:border-t [&>nav]:border-line [&>nav]:px-3 [&>nav]:py-1.5">
        <Paged items={rows} size={ROWS} what="What is not in the state it should be in">
          {(shown) => (
            <ul className="divide-y divide-line">
              {shown.map((row) => (
                <TroubleRow key={`${row.kind?.text ?? ''}/${row.scope?.text ?? ''}/${row.object.text}`} row={row} />
              ))}
            </ul>
          )}
        </Paged>
      </div>
    </section>
  );
}

/** One line; on a phone two, with what is wrong whole under the name. */
function TroubleRow({ row }: { row: TroubleEntry }): ReactNode {
  return (
    <li className="grid min-h-9 grid-cols-[calc(var(--spacing)*2)_minmax(0,5fr)_calc(var(--spacing)*46)_minmax(0,2fr)_minmax(0,6fr)_calc(var(--spacing)*10)] items-center gap-3 px-3 py-1.5 text-xs hover:bg-panel-2 max-sm:min-h-12 max-sm:grid-cols-[calc(var(--spacing)*2)_minmax(0,1fr)_calc(var(--spacing)*10)] max-sm:gap-x-2.5">
      <span role="img" aria-label={row.tone === 'bad' ? 'Failing' : 'Degraded'} className={`size-2 rounded-full ${dot(row.tone)}`} />
      <span className="min-w-0 text-sm font-medium">
        <RefLink reference={row.object} fill />
        <span className="block text-xs font-normal wrap-anywhere text-muted sm:hidden">{row.detail}</span>
      </span>
      <span className="truncate text-muted max-sm:hidden">{row.kind?.text}</span>
      <span className="truncate text-muted max-sm:hidden" title={row.scope?.text}>
        {row.scope?.text}
      </span>
      <span className="truncate max-sm:hidden" title={row.detail}>
        {row.detail}
      </span>
      <span className="text-right text-muted tabular-nums" title={row.since}>
        {row.age}
      </span>
    </li>
  );
}
