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
