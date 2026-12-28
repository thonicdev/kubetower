import { Fragment, type ReactNode } from 'react';
import { Link } from 'react-router';

import type { Ref, ValueResult } from '../../api';
import { Icon, type IconName } from '../../components/Icon';
import { Pill } from '../../components/Pill';
import { focusRingTight } from '../../focus';
import { withNamespaces } from '../../shell/namespaceMemory';
import { ToneDot } from '../overview/Bits';
import type { GroupKind } from './data';

/** The grid of a page's tiles, a tile, and the link that covers it. */
export const TILES = 'grid grid-cols-1 gap-3 max-sm:gap-2 sm:grid-cols-[repeat(auto-fill,minmax(calc(var(--spacing)*72),1fr))]';
export const TILE =
  'relative flex min-h-16 min-w-0 items-center gap-3 rounded-lg border border-line bg-panel px-3 py-2 hover:bg-panel-2 max-sm:min-h-14 max-[359px]:gap-2 max-[359px]:px-2'; /* style-allow: the narrowest phones, where the longest kind's name was cut */
export const NAME = `min-w-0 flex-1 truncate text-sm font-semibold after:absolute after:inset-0 max-[359px]:whitespace-normal ${focusRingTight}`; /* style-allow: the narrowest phone */

/** A name, whose line may end between two words: `HorizontalPodAutoscalers` is one word
 *  to a browser, and too long for a tile on the narrowest phone. */
export function Name({ of }: { of: string }): ReactNode {
  return of.split(/(?=[A-Z][a-z])|(?<=\.)/).map((word, index) => (
    <Fragment key={index}>
      {index === 0 ? null : <wbr />}
      {word}
    </Fragment>
  ));
}

/** A kind, how many there are, and what is wrong among them. */
export function KindTile({
  slug,
  item,
  glyph,
  kind,
  namespaces,
  ofKinds = false,
  end,
}: {
  slug: string | undefined;
  item: Ref;
  glyph: IconName;
  kind: ValueResult<GroupKind> | undefined;
  namespaces: readonly string[];
  /** The figure counts kinds, and not objects. */
  ofKinds?: boolean;
  /** What stands at the end of the tile, above its link. */
  end?: ReactNode;
}): ReactNode {
  const read = kind?.state === 'ok' ? kind.data : undefined;
  return (
    <li
      data-kind-tile={slug}
      className={TILE}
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
            className={NAME}
          >
            <Name of={item.text} />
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
        ) : read.note === undefined || read.unread !== undefined ? null : (
          <span className="text-xs text-muted">{read.note}</span>
        )}
        {/* Said beside what is wrong too: there may be more of it. */}
        {read?.unread === undefined ? null : (
          <span className="text-xs text-muted" data-unread="">
            {read.unread}
          </span>
        )}
      </span>
      {end}
    </li>
  );
}
