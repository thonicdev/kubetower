import type { ReactNode } from 'react';
import { focusRing } from '@kubetower/ui';

/** A link that leaves the console, for a tool's own UI. */
export function ExternalLink({ href, label, children }: { href: string; label: string; children: ReactNode }): ReactNode {
  return (
    <a
      href={href}
      target="_blank"
      rel="noreferrer"
      aria-label={label}
      title={label}
      data-external=""
      className={`text-xs text-accent hover:underline ${focusRing}`}
    >
      {children}
    </a>
  );
}

/** The same link as an arrow, for the corner of a tile. */
export function ExternalArrow({ href, label }: { href: string; label: string }): ReactNode {
  return (
    <a href={href} target="_blank" rel="noreferrer" aria-label={label} title={label} data-external="" className={`flex h-7 w-7 items-center justify-center rounded text-muted hover:bg-line hover:text-fg ${focusRing}`}>
      <svg aria-hidden="true" viewBox="0 0 16 16" width={14} height={14} fill="none" stroke="currentColor" strokeWidth={1.5} strokeLinecap="round" strokeLinejoin="round">
        <path d="M6.5 3.5H3.5v9h9V9.5M9.5 3h3.5v3.5M13 3 7.5 8.5" />
      </svg>
    </a>
  );
}
