import { useEffect, type KeyboardEvent, type RefObject } from 'react';

/** The controls Tab stops on, in order: what is enabled and in the tab order. */
const TABBABLE =
  'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), ' +
  '[contenteditable="true"], [tabindex]:not([tabindex="-1"])';

/** Whether Tab can reach a control: drawn (not under `hidden`, not `display:
 *  none` nor `visibility: hidden`), not `inert` nor under it, and not disabled,
 *  which covers one in a disabled `<fieldset>`. The browser's Tab skips any
 *  other, so the trap must not count it as the last stop. */
function drawn(control: HTMLElement): boolean {
  if (control.closest('[hidden], [inert]') !== null || control.matches(':disabled')) return false;
  if (typeof control.checkVisibility !== 'function') return true;
  return control.checkVisibility({ visibilityProperty: true });
}

/** The controls of `box` Tab stops on, drawn and in order. */
export function tabStops(box: HTMLElement): HTMLElement[] {
  return [...box.querySelectorAll<HTMLElement>(TABBABLE)].filter((each) => each.tabIndex >= 0 && drawn(each));
}

/** Tab from the last control goes to the first, and Shift+Tab from the first to
 *  the last, so the keyboard never leaves for the page behind a veil. A Tab a
 *  control inside already took (an editor indenting, a dialog inside this one)
 *  is left to it. */
export function keepTabInside(event: KeyboardEvent<HTMLElement>): void {
  if (event.key !== 'Tab' || event.defaultPrevented) return;
  const stops = tabStops(event.currentTarget);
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

/** The boxes that keep Tab, the one drawn last on top. */
const open: HTMLElement[] = [];

/** The box on top of the ones still open, `closing` left out. */
export function topBox(closing: HTMLElement | null): HTMLElement | null {
  return open.filter((each) => each !== closing && each.isConnected).pop() ?? null;
}

/**
 * Tab when the focus has fallen out of the box: to the page, as a focused
 * button that disables itself while its request runs drops it, or onto a
 * control inside that can no longer take it. `keepTabInside` listens on the
 * box and never hears that Tab, so the page's listener takes it back to the
 * box's first control, or its last with Shift. Only the top box does, so a
 * dialog over a dialog keeps its own.
 */
export function useTabStaysInside(box: RefObject<HTMLElement | null>): void {
  useEffect(() => {
    const mine = box.current;
    if (mine === null) return;
    open.push(mine);
    const fallen = (event: globalThis.KeyboardEvent): void => {
      if (event.key !== 'Tab' || event.defaultPrevented || open[open.length - 1] !== mine) return;
      const here = document.activeElement;
      const out = here === null || here === document.body || (mine.contains(here) && here.matches(':disabled'));
      if (!out) return;
      const stops = tabStops(mine);
      const to = event.shiftKey ? stops[stops.length - 1] : stops[0];
      event.preventDefault();
      if (to !== undefined) {
        to.focus();
        return;
      }
      // Nothing inside takes Tab: the box itself holds the focus, off the page.
      if (!mine.hasAttribute('tabindex')) mine.tabIndex = -1;
      mine.focus();
    };
    document.addEventListener('keydown', fallen);
    return () => {
      document.removeEventListener('keydown', fallen);
      open.splice(open.indexOf(mine), 1);
    };
  }, [box]);
}
