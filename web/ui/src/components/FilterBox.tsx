import type { ReactNode } from 'react';

import { focusRingInside } from '../focus';
import { Icon } from './Icon';
import { SettlingMark } from './SettlingMark';
import { toolbarControl } from './toolbar';
import { useMedia } from './useWindowFacts';

/**
 * The filter control.
 *
 * Presentational on purpose: it holds no state and does not touch the address
 * bar. `useUrlParameter` owns that, and owning it in one place is what keeps the
 * three decisions it carries from being re-derived per control.
 *
 * `name` is passed down to the element as well as being the parameter key, so
 * that the rule *the key is the control's own name* is visible in the DOM rather
 * than only in a closure, where a box filtering under another name would go
 * unnoticed.
 *
 * **One named exception to that rule, and it is named here so the DOM is not
 * read as lying.** The list's box is `filter` and writes two keys, `selector`
 * and `search`, from one string: two boxes would make the operator know which
 * layer they were typing at. The address keeps the two keys because every link made before carries
 * them apart; the box is their composition, and `pages/resources/filterText.ts`
 * is the grammar that decomposes it. So for that box `name` is the control's
 * name and the keys are the module's — one control, two parameters, and the
 * place the second is decided is one file rather than a closure.
 *
 * **What this control does next needs feedback of its own.** A React
 * re-render of the same component paints nothing the eye catches. That is why
 * the page draws a *pending* marker while a typed filter is settling rather than
 * leaving the previous answer on screen looking authoritative — and why the
 * check for it is by looking, not by reading a status code.
 *
 * **The previous answer does stay on screen while the next one is read**,
 * and the marker is what makes that honest rather than authoritative: a table
 * that dropped to its waiting state on every settled word would look like a
 * page reloading under the operator's typing. `useResourceList` says which
 * changes keep the rows and which do not.
 */
export interface FilterBoxProps {
  /** The query-string key, and the element's own name. Not defaulted to `q`.
   *  The one box that writes two keys is named `filter` — see above. */
  name: string;
  value: string;
  onChange: (value: string) => void;
  label: string;
  placeholder?: string;
  /** The placeholder on a phone, where the longer one would be cut. */
  short?: string;
  /** The field's tooltip: the syntaxes it reads, where there are several. */
  title?: string | undefined;
  /** True while the rows on screen are not yet the answer to what is typed:
   *  the value has not reached a request, or the request has not answered and
   *  the previous answer is standing in for it. Left out where nothing is
   *  asked: the marker takes no room then. */
  settling?: boolean | undefined;
  /** As wide as its place, rather than the width of a toolbar's field. */
  fill?: boolean;
  /** Paths and keys, in the font they are written in elsewhere. */
  mono?: boolean;
  /** Enter was pressed, for a filter that is sent rather than followed. */
  onEnter?: () => void;
  /** Where the box stands in its page. Its look is not the page's to change. */
  className?: string;
  /** Marks for the field itself, such as the one a dialog focuses first. */
  field?: Readonly<Record<`data-${string}`, string>>;
  /** The control joined to the field's right end, with no gap:
   *  the list's Filter button. The field squares its right corners to meet it. */
  children?: ReactNode;
}

export function FilterBox({
  name,
  value,
  onChange,
  label,
  placeholder,
  short,
  title,
  settling,
  fill = false,
  mono = false,
  onEnter,
  className = '',
  field,
  children,
}: FilterBoxProps): ReactNode {
  const phone = useMedia('(max-width: 639.98px)');
  const joined = children !== undefined;
  return (
    // `min-w-0` here and a floor on the field: in a toolbar narrower than its
    // controls the field is what gives way, down to 96px, rather than the
    // toolbar running on under whatever is beside it (at 1024px with a drawer
    // open, Columns and Compact rows would be drawn under it).
    <div className={`flex max-w-full min-w-0 items-center gap-2 ${fill ? 'w-full' : ''} ${className}`} data-filter-box="">
      {/* Before the field and not after it: the marker keeps its room (see
          `SettlingMark`), and placed beyond the funnel that room would sit
          between the box and the control joined to it. On a phone that room
          is the field's: the mark is read out, and the magnifier shows it. */}
      {settling === undefined ? null : (
        <span className="max-sm:sr-only">
          <SettlingMark settling={settling} />
        </span>
      )}
      <div className={`relative flex min-w-0 items-center ${fill ? 'w-full' : ''}`}>
        {/* The field is drawn 32px tall under a finger too, and its label takes
            the press 6px above and below it. Joined to a control, it is as
            tall as that control. */}
        <label htmlFor={`filter-${name}`} className={`absolute inset-0 ${joined ? '' : 'pointer-coarse:-inset-y-1.5'}`}>
          <span className="sr-only">{label}</span>
        </label>
        {/* The press goes through it to the field. */}
        <Icon name="search" className={`pointer-events-none absolute left-2 z-1 size-4 text-muted ${settling === true ? 'max-sm:animate-pulse max-sm:text-accent max-sm:motion-reduce:animate-none' : ''}`} />
        <input
          {...field}
          id={`filter-${name}`}
          name={name}
          type="search"
          autoComplete="off"
          spellCheck={false}
          value={value}
          placeholder={(phone ? short : undefined) ?? placeholder ?? label}
          title={title}
          onChange={(event) => {
            onChange(event.target.value);
          }}
          onKeyDown={(event) => {
            if (event.key === 'Enter') onEnter?.();
          }}
          // The ring is drawn one pixel INSIDE and the border goes transparent
          // under it, so the field gains a ring rather than a second outline
          // around the one it already has. On a text field `:focus` and
          // `:focus-visible` match together, including on a click.
          className={`${toolbarControl} ${fill ? 'w-full' : 'w-64'} min-w-24 justify-start bg-panel pl-8 placeholder:text-muted relative ${mono ? 'font-mono' : ''} ${
            joined ? 'rounded-r-none' : 'pointer-coarse:h-8!'
          } ${focusRingInside} focus-visible:border-transparent`}
        />
        {children}
      </div>
    </div>
  );
}
