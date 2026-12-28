import { Fragment, useEffect, type ReactNode } from 'react';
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
  const [namespaces, setNamespaces] = useUrlList('namespace');
  const nav = useNav(cluster);
  const available = useNamespaces(cluster);
  const page = useGroupPage(cluster, group, namespaces);
  const heading = nav.data?.state === 'ok' ? nav.data.data.groups.find((one) => one.key === group) : undefined;
  const title = heading?.label ?? group;
  // While the kinds served are not all known, one of them may be missing here.
  const known = nav.data?.state === 'ok' && nav.data.data.discovery === undefined;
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
        {known && page.data?.state === 'ok' && nothingWrong(page.data.data) ? (
          <span data-group-fine="">
            <HeadState tone="ok">{group === 'workloads' ? 'No workload in trouble' : 'Nothing in trouble'}</HeadState>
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
            <ValueView query={nav} what="the kinds">
              {() =>
                heading === undefined ? null : (
                  <Tiles cluster={cluster} heading={heading} kinds={answer.kinds} namespaces={namespaces} />
                )
              }
            </ValueView>
            <Trouble answer={answer} group={group} />
          </>
        )}
      </ValueView>
    </div>
  );
}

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

/** A name's words, where a line may end: `HorizontalPodAutoscalers` is one word
 *  to a browser, and too long for a tile on the narrowest phone. */
function wordsOf(name: string): string[] {
  return name.split(/(?=[A-Z][a-z])|(?<=\.)/);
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
      className="relative flex min-h-16 min-w-0 items-center gap-3 rounded-lg border border-line bg-panel px-3 py-2 hover:bg-panel-2 max-sm:min-h-14 max-[359px]:gap-2 max-[359px]:px-2" /* style-allow: the narrowest phones, where the longest kind's name was cut */
    >
      <span
        className={`grid size-9 shrink-0 place-items-center rounded-lg bg-deck/15 text-deck [--icon:calc(var(--spacing)*5)] ${read === undefined ? 'opacity-70' : ''}`}
      >
        <Icon name={glyphForEntry(item.href, heading)} />
      </span>
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="flex min-w-0 items-baseline gap-2">
          <Link
            to={withNamespaces(item.href ?? '', namespaces)}
            title={item.hint}
            className={`min-w-0 flex-1 truncate text-sm font-semibold after:absolute after:inset-0 max-[359px]:whitespace-normal ${focusRingTight}`} /* style-allow: the narrowest phone */
          >
            {wordsOf(item.text).map((word, index) => (
              <Fragment key={index}>
                {index === 0 ? null : <wbr />}
                {word}
              </Fragment>
            ))}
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
                <ToneDot tone={one.tone} small />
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
