import type { KeyboardEvent } from 'react';

/** The controls Tab stops on, in order: what is enabled and in the tab order. */
const TABBABLE =
  'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), ' +
  '[contenteditable="true"], [tabindex]:not([tabindex="-1"])';

/** Tab from the last control goes to the first, and Shift+Tab from the first to
 *  the last, so the keyboard never leaves for the page behind a veil. A Tab a
 *  control inside already took (an editor indenting, a dialog inside this one)
 *  is left to it. */
export function keepTabInside(event: KeyboardEvent<HTMLElement>): void {
  if (event.key !== 'Tab' || event.defaultPrevented) return;
  const stops = [...event.currentTarget.querySelectorAll<HTMLElement>(TABBABLE)].filter((each) => each.tabIndex >= 0);
  const first = stops[0];
  const last = stops[stops.length - 1];
  if (first === undefined || last === undefined) {
    event.preventDefault();
    return;
  }
  const here = document.activeElement;
  if (event.shiftKey && (here === first || !event.currentTarget.contains(here))) {
    event.preventDefault();
    last.focus();
  } else if (!event.shiftKey && (here === last || !event.currentTarget.contains(here))) {
    event.preventDefault();
    first.focus();
  }
}
