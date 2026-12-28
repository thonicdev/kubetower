import type { ReactNode } from 'react';
import { Link } from 'react-router';

import { useExtensions, useNav, type ExtensionInfo } from '../../api';
import { BreakableName } from '../../components/BreakableName';
import { Icon } from '../../components/Icon';
import { Emblem } from '../../figures/Emblem';
import { rank } from '../../figures/level';
import { withoutContextual } from '../../shell/contextualExtras';
import { extraKeyOfHref } from '../../shell/favouriteExtras';
import { glyphForGroup } from '../../shell/kindGlyph';
import { useDeclarePageFacts } from '../../shell/pageFacts';
import { useShell } from '../../shell/ShellContext';
import { ValueView } from '../../state/Result';
import { HeadState } from '../overview/Tiles';
import { CLUSTER_PARAM, EXTRA_PARAM } from '../settings/data';
import { ExtraTile } from './ExtraTile';
import { levelOfExtra, useExtraStates, type ExtraAnswers } from './extraStates';
import { NAME, TILE, TILES } from './KindTile';

/** The extras of the menu, the worst first, then those that are off. */
export function ExtraPage({ cluster }: { cluster: string }): ReactNode {
  const { extensions } = useShell();
  const nav = useNav(cluster);
  const { data: listing, isSuccess: answered } = useExtensions(cluster);
  const groups = nav.data?.state === 'ok' ? nav.data.data.groups : [];
  const heading = withoutContextual(groups, extensions).find((group) => group.key === 'extra');
  const items = (heading?.items ?? []).map((item) => ({ item, key: extraKeyOfHref(item.href) ?? '' }));
  const { states, before } = useExtraStates(
    cluster,
    items.map((one) => one.key),
  );
  const title = heading?.label ?? 'Extra';
  useDeclarePageFacts({ title });

  const answers = [...states.values()];
  const ready = answers.every((one) => one.state !== undefined || one.error !== undefined);
  // The order waits for every answer, so that no tile moves under the pointer.
  const place = (key: string): number => {
    const level = levelOfExtra((before ?? states).get(key));
    return level === undefined ? rank('ok') : level === 'off' ? rank('ok') + 1 : rank(level);
  };
  const ordered = ready ? [...items].sort((a, b) => place(a.key) - place(b.key)) : items;
  // One that is not in the menu when it is on has no tile when it is off.
  const known = new Set([...items.map((one) => one.key), ...extensions.filter((one) => one.nav.menu === false).map((one) => one.key)]);
  const off = (listing?.state === 'ok' ? listing.items : [])
    .filter((one) => !known.has(one.key) && (!one.enabled || one.unavailable !== undefined))
    .sort((a, b) => a.label.localeCompare(b.label));
  // Whether the person may use it could not be told, so nothing of it was: a refusal is an answer, and this is none.
  // Before the list of the extras was read, whether there is one is not known either.
  const listed = answered && (listing.state === 'ok' || listing.state === 'empty');
  const untold = !listed || off.some((one) => one.enabled && one.unavailable?.code === 'unreviewable');
  // Gone with the first answer that is not fine, and back only once a whole round is.
  const fine = ready && !untold && nothingWrong(states) && (before === undefined || nothingWrong(before));
  return (
    <div className="flex w-full min-w-0 flex-col gap-4 p-4" data-group-page="extra">
      <header className="flex flex-wrap items-center gap-3">
        <span className="text-muted [--icon:calc(var(--spacing)*5)]">
          <Icon name={glyphForGroup('extra')} />
        </span>
        <h1 className="text-xl font-medium">{title}</h1>
        {fine ? (
          <span data-group-fine="">
            <HeadState tone="ok">Nothing in trouble</HeadState>
          </span>
        ) : null}
      </header>
      <ValueView query={nav} what="the extras">
        {() => (
          <ul aria-label="Extras" aria-busy={!ready} className={TILES}>
            {ordered.map(({ item, key }) => (
              <ExtraTile key={item.href} item={item} answer={states.get(key)} />
            ))}
            {off.map((one) => (
              <OffTile key={one.key} cluster={cluster} extra={one} />
            ))}
          </ul>
        )}
      </ValueView>
    </div>
  );
}

function nothingWrong(states: ExtraAnswers): boolean {
  const levels = [...states.values()].map(levelOfExtra);
  return levels.includes('ok') && levels.every((level) => level === undefined || level === 'ok' || level === 'off');
}

/** One that is off, or cannot open here: it leads to its switch. */
function OffTile({ cluster, extra }: { cluster: string; extra: ExtensionInfo }): ReactNode {
  const { extensions } = useShell();
  return (
    <li data-extra-tile={extra.key} data-extra-off="" className={TILE}>
      <span className="grid size-9 shrink-0 place-items-center">
        <Emblem bare state={extra.enabled ? 'unusable' : 'off'} name={extensions.find((one) => one.key === extra.key)?.emblem} of={extra.key} />
      </span>
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <Link
          to={`/settings/extra?${new URLSearchParams({ [CLUSTER_PARAM]: cluster, [EXTRA_PARAM]: extra.key }).toString()}`}
          title={extra.enabled ? extra.unavailable?.reason : undefined}
          className={`${NAME} text-muted`}
        >
          <BreakableName name={extra.label} />
        </Link>
        <span className="text-xs text-muted">{extra.enabled ? 'Unavailable' : 'Off'}</span>
      </span>
    </li>
  );
}
