/** A row itself where it is a tabstop, else the first control inside it. */
export function focusableIn(row: Element): HTMLElement | null {
  if (row instanceof HTMLElement && row.tabIndex >= 0) return row;
  return row.querySelector<HTMLElement>('a[href], button:not([disabled]), input:not([disabled]), [tabindex="0"]');
}
