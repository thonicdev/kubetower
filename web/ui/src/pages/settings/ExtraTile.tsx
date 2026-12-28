import { useId, type ReactNode } from 'react';

import { Icon, type IconName } from '../../components/Icon';
import { Emblem, type EmblemName } from '../../figures/Emblem';
import { focusRingTight } from '../../focus';

/**
 * One extra in Settings › Extra, the build's or a custom one: a low tile from
 * 640 px, a row of the list on a phone. The same elements in the same order at
 * both, so the keyboard meets them alike: the name, which opens About, what is
 * pressed, then the switch.
 *
 * **On a phone the whole row is the name's to press**, but for what is drawn
 * over it: a word alone is 16 px high there, and About has what the row has no
 * room for. **In a list under 16rem** (a window of 360 px and less) the state
 * goes under the buttons, and a name or a state that does not fit goes to the
 * next line, so the row grows instead of cutting them.
 */

/** The list: tiles from 640 px, rows of one frame under it. */
export function ExtraTiles({ label, children }: { label: string; children: ReactNode }): ReactNode {
  return (
    <ul
      aria-label={label}
      data-extra-tiles=""
      className="@container grid grid-cols-1 max-sm:divide-y max-sm:divide-line max-sm:overflow-hidden max-sm:rounded-lg max-sm:border max-sm:border-line max-sm:bg-panel sm:grid-cols-2 sm:gap-3 lg:grid-cols-3 xl:grid-cols-4"
    >
      {children}
    </ul>
  );
}

export interface ExtraTileProps {
  /** The `data-*` attributes its section names it by. */
  data: Readonly<Record<`data-${string}`, string>>;
  emblem: EmblemName | undefined;
  /** Its key, which makes the emblem of one that names none. */
  of: string;
  state: 'on' | 'off' | 'unusable';
  name: string;
  /** The name is a person's, of any length: cut on a row of a phone, whole in
   *  its tooltip and in About. */
  anyLength?: boolean;
  /** One line of purpose: the name's tooltip, and its description. */
  summary?: string | undefined;
  /** What it shows, in a few words under the name; no line where there are none. */
  keywords?: readonly string[] | undefined;
  onAbout: () => void;
  /** Asks for a look: suggested, or to review. */
  accent?: boolean;
  dim?: boolean;
  /** Its state, whole; what may be cut there says `GIVES_WAY`. */
  badges: ReactNode;
  /** The small buttons, `TILE_PRESS`. */
  presses: ReactNode;
  /** The switch, or what stands in its place. */
  control: ReactNode;
  /** A line of its own under the rest: a write that failed. */
  below?: ReactNode;
}

export function ExtraTile({ data, emblem, of, state, name, anyLength = false, summary, keywords = [], onAbout, accent = false, dim = false, badges, presses, control, below }: ExtraTileProps): ReactNode {
  const summaryId = useId();
  const worded = keywords.length > 0;
  return (
    <li
      {...data}
      className={`grid min-h-11 min-w-0 max-sm:relative max-sm:@max-3xs:px-2 grid-cols-[auto_minmax(0,1fr)_auto_auto] content-center items-center gap-x-2 px-3 sm:min-h-16 sm:grid-cols-[auto_minmax(0,1fr)_auto] sm:gap-x-3 sm:gap-y-0.5 sm:rounded-lg sm:border sm:bg-panel sm:py-1.5 ${worded ? 'max-sm:py-1.25' : 'max-sm:@max-3xs:py-1'} ${
        accent ? 'sm:border-accent max-sm:before:absolute max-sm:before:inset-y-0 max-sm:before:left-0 max-sm:before:w-0.5 max-sm:before:bg-accent' : 'sm:border-line'
      } ${dim ? 'opacity-70' : ''}`}
    >
      <span className={`size-7 sm:size-9 ${worded ? 'row-span-3' : 'row-span-2'}`}>
        <Emblem bare name={emblem} of={of} state={state} />
      </span>
      <h3 className="flex min-w-0 text-sm font-semibold text-fg max-sm:leading-tight">
        <button
          type="button"
          onClick={onAbout}
          title={summary ?? name}
          aria-haspopup="dialog"
          {...(summary === undefined ? {} : { 'aria-describedby': summaryId })}
          data-extra-about=""
          className={`min-w-0 truncate rounded-sm text-left hover:underline max-sm:after:absolute max-sm:after:inset-0 ${anyLength ? 'max-sm:@max-3xs:wrap-break-word max-sm:@max-3xs:whitespace-normal' : 'max-sm:wrap-break-word max-sm:whitespace-normal'} ${focusRingTight}`}
        >
          {name}
        </button>
        {summary === undefined ? null : (
          <span id={summaryId} hidden data-extra-summary="">
            {summary}
          </span>
        )}
      </h3>
      {/* On a phone the words run under the buttons, which keep to the name's line: beside them, half of the extras took two lines. */}
      {worded ? (
        <p data-extra-keywords="" className="col-start-2 row-start-2 text-xs leading-4 text-muted sm:whitespace-nowrap max-sm:col-end-5 sm:col-end-4">
          {keywords.join(' · ')}
        </p>
      ) : null}
      <div className={`col-start-2 ${worded ? 'row-start-3' : 'row-start-2'} flex min-w-0 items-center gap-1.5 text-xs text-muted *:flex *:shrink-0 max-sm:pointer-events-none max-sm:relative max-sm:flex-wrap max-sm:*:pointer-events-auto max-sm:@max-3xs:col-end-5`} data-extra-badges="">
        {badges}
      </div>
      <div className={`row-span-2 flex items-center gap-1 max-sm:relative max-sm:col-start-3 max-sm:row-start-1 sm:col-start-3 sm:row-span-1 ${worded ? 'max-sm:row-end-2 sm:row-start-3' : 'max-sm:@max-3xs:row-end-2 sm:row-start-2'} sm:justify-self-end`}>{presses}</div>
      <div className={`flex items-center justify-self-end max-sm:relative max-sm:col-start-4 max-sm:row-span-2 max-sm:row-start-1 ${worded ? 'max-sm:row-end-2' : 'max-sm:@max-3xs:row-end-2'} sm:col-start-3 sm:row-start-1`}>{control}</div>
      {below === undefined || below === null ? null : <div className="col-span-full pb-1 max-sm:relative">{below}</div>}
    </li>
  );
}

/** A badge that is cut before the state beside it is. */
export const GIVES_WAY = 'min-w-0 shrink!';

/** One of the tile's small buttons, 24 px, its word in the tooltip. */
export const TILE_PRESS = `grid size-6 shrink-0 place-items-center rounded-md hover:bg-panel-2 hover:text-fg disabled:opacity-50 ${focusRingTight}`;

export function TilePress({ icon, title, label, onClick, disabled = false, className = '', data }: { icon: IconName; title: string; label: string; onClick: () => void; disabled?: boolean; className?: string; data: Readonly<Record<`data-${string}`, string>> }): ReactNode {
  return (
    <button type="button" {...data} title={title} aria-label={label} onClick={onClick} disabled={disabled} className={`${TILE_PRESS} text-muted ${className}`}>
      <Icon name={icon} />
    </button>
  );
}

/** On or Off in plain words, which a phone leaves to the switch. */
export const SWITCH_SAYS_IT = 'max-sm:hidden!';

/** The star that marks an extra as a favorite of the cluster. */
export function FavouriteStar({ of, name, on, onToggle, className = '' }: { of: string; name: string; on: boolean; onToggle: (() => void) | undefined; className?: string }): ReactNode {
  return (
    <button
      type="button"
      aria-pressed={on}
      aria-label={`Favorite: ${name}`}
      title={on ? 'A favorite. Press to unmark it.' : 'Mark as a favorite'}
      data-extra-favourite={of}
      disabled={onToggle === undefined}
      onClick={onToggle}
      className={`${TILE_PRESS} ${on ? 'text-accent' : 'text-muted'} ${className}`}
    >
      <Icon name={on ? 'starred' : 'star'} />
    </button>
  );
}
