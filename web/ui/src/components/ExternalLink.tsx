import type { MouseEventHandler, ReactNode, Ref } from 'react';

import { externalHref } from '../externalHref';
import { focusRing } from '../focus';
import { btnSecondary } from './buttons';
import { Icon } from './Icon';

/** What a screen reader hears after the link's own words. */
export const NEW_TAB = '(opens a new tab)';

/**
 * A link that leaves the console: the accent color, underlined under the
 * pointer, with the arrow of a new tab after its last word.
 *
 * - **The address is checked here** (`externalHref`). One that is not http or
 *   https is drawn as the same words with no link: hiding it would be another
 *   answer.
 * - **The new tab cannot reach back**: `noopener`, and no referrer, which is
 *   the console's own address.
 * - **The arrow stays with the last word.** It is in one piece with the word's
 *   last three letters, which nothing parts from it unless the word is itself
 *   too long for the line. A space that does not break would not do: a browser
 *   may always break a line before an image.
 * - **No words, no link**: an arrow alone would say nothing.
 * - `look="button"` is the same link in the box of the console's buttons, for
 *   one that stands among them.
 */
export function ExternalLink({
  href,
  children,
  label,
  title = label,
  look = 'text',
  className = '',
  ref,
  onClick,
  ...data
}: {
  href: string | undefined;
  /** The words, a string: they are the link's name too. */
  children: string;
  /** Its name for a screen reader, where the words alone do not say enough. */
  label?: string;
  title?: string;
  look?: 'text' | 'button';
  className?: string;
  ref?: Ref<HTMLAnchorElement>;
  onClick?: MouseEventHandler<HTMLAnchorElement>;
  [data: `data-${string}`]: string | undefined;
}): ReactNode {
  if (children.trim() === '') return null;
  const to = externalHref(href);
  if (to === undefined) {
    return (
      <span title={title} className={`wrap-anywhere ${className}`} {...data}>
        {children}
      </span>
    );
  }
  const button = look === 'button';
  const end = /\S{1,3}\s*$/u.exec(children)?.index ?? 0;
  return (
    <a
      ref={ref}
      href={to}
      target="_blank"
      rel="noopener noreferrer"
      aria-label={`${label ?? children} ${NEW_TAB}`}
      title={title}
      onClick={onClick}
      data-external=""
      className={`${button ? btnSecondary : `wrap-anywhere text-accent hover:underline ${focusRing}`} ${className}`}
      {...data}
    >
      {button ? (
        <>
          {children}
          <Icon name="external" className="size-3!" />
        </>
      ) : (
        <>
          {children.slice(0, end)}
          <span className="whitespace-nowrap" data-external-end="">
            {children.slice(end)}
            <Icon name="external" className="ml-1 inline size-3!" />
          </span>
        </>
      )}
    </a>
  );
}
