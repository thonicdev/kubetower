import type { ReactNode } from 'react';
import { externalHref, focusRing, Icon, NEW_TAB } from '@kubetower/ui';

/** A link that leaves the console, as its arrow alone, for the corner of a tile. */
export function ExternalArrow({ href, label }: { href: string; label: string }): ReactNode {
  const to = externalHref(href);
  if (to === undefined) return null;
  return (
    <a
      href={to}
      target="_blank"
      rel="noopener noreferrer"
      aria-label={`${label} ${NEW_TAB}`}
      title={label}
      data-external=""
      className={`flex h-7 w-7 items-center justify-center rounded text-muted hover:bg-line hover:text-fg ${focusRing}`}
    >
      <Icon name="external" />
    </a>
  );
}
