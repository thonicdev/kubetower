/**
 * What the person last acted on, and which keys are still down.
 *
 * A dialog needs both and can read neither when it opens or closes:
 *
 * - a verb's button goes disabled while its preview is read, and the browser
 *   then drops the focus to `<body>`: by the time the confirmation opens,
 *   `document.activeElement` no longer says which button asked for it;
 * - Enter closes a dialog on its press, so the focus has moved on before the
 *   key comes up. A list row opens on that release, and a held key repeats its
 *   press on whatever holds the focus.
 */

/** The last control that took the focus or a click. */
let last: Element | null = null;

/** Enter and Space, while they are down. */
const down = new Set<string>();

/** The keys that closed a dialog and have not come up since: nothing hears
 *  them until they do. */
const spent = new Set<string>();

const CONTROL = 'a[href], button, input, select, textarea, [contenteditable="true"], [tabindex]';

function focused(event: FocusEvent): void {
  if (event.target instanceof Element) last = event.target;
}

/** A click too: Safari gives a clicked button no focus, and a click on nothing
 *  means the person has left the control they were on. */
function clicked(event: MouseEvent): void {
  last = event.target instanceof Element ? event.target.closest(CONTROL) : null;
}

function key(event: KeyboardEvent): void {
  if (event.key !== 'Enter' && event.key !== ' ') return;
  // A press of its own, and not the repeat of one: the release was missed.
  if (event.type === 'keydown' && !event.repeat) spent.delete(event.key);
  if (spent.has(event.key)) {
    event.preventDefault();
    event.stopImmediatePropagation();
  }
  if (event.type === 'keydown') down.add(event.key);
  if (event.type === 'keyup') {
    down.delete(event.key);
    spent.delete(event.key);
  }
}

/** The window lost the keyboard: a key released elsewhere is never heard. */
function forget(): void {
  down.clear();
  spent.clear();
}

/** Start listening, ahead of the page: installed with the keyboard stack. */
export function watchPresses(): () => void {
  window.addEventListener('focusin', focused, true);
  window.addEventListener('click', clicked, true);
  for (const type of ['keydown', 'keypress', 'keyup'] as const) window.addEventListener(type, key, true);
  window.addEventListener('blur', forget);
  return () => {
    window.removeEventListener('focusin', focused, true);
    window.removeEventListener('click', clicked, true);
    for (const type of ['keydown', 'keypress', 'keyup'] as const) window.removeEventListener(type, key, true);
    window.removeEventListener('blur', forget);
    forget();
    last = null;
  };
}

/** The control last acted on, while it is still in the document. */
export function lastControl(): HTMLElement | null {
  return last instanceof HTMLElement && last !== document.body && last.isConnected ? last : null;
}

/** Say which control the focus is owed to, where something else holds it. */
export function oweFocusTo(control: HTMLElement): void {
  last = control;
}

/** Whatever takes the focus next does not hear the keys that are down now. */
export function spendKeysDown(): void {
  for (const one of down) spent.add(one);
}
