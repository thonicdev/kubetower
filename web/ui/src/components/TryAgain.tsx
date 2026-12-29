import type { ReactNode } from 'react';
import { btnSecondary } from './buttons';
import { smallTouch } from './smallTouch';

/** The button that reads again what could not be read: small on a phone too.
 *  `className` places it and nothing else. */
export function TryAgain({
  onClick,
  disabled = false,
  label = 'Try again',
  className = '',
}: {
  onClick: () => void;
  disabled?: boolean;
  /** `Refresh` where nothing failed. */
  label?: string;
  className?: string;
}): ReactNode {
  return (
    <button type="button" onClick={onClick} disabled={disabled} className={`${btnSecondary} ${smallTouch} ${className}`}>
      {label}
    </button>
  );
}
