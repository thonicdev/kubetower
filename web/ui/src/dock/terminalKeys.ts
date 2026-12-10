import { applePlatform } from './terminalClipboard';

/** What `optionArrow` needs of the terminal: the way in that a typed key takes. */
export interface Typing {
  input(data: string, wasUserInput?: boolean): void;
}

/**
 * The bytes ⌥+← and ⌥+→ send on an Apple platform: `ESC b` and `ESC f`, the
 * backward-word and forward-word of readline and of zle's emacs keymap, as
 * Terminal.app and iTerm2 send them.
 *
 * xterm sends `ESC [1;3D` and `ESC [1;3C` instead, which a shell with no
 * binding for them half-reads and prints as `;3D` and `;3C`. Only these two
 * keys are translated: turning ⌥ into Meta for every key (xterm's
 * `macOptionIsMeta`) would stop ⌥ from typing characters, `~` and `{` on a
 * French layout among them. Elsewhere Alt+arrow is left as xterm sends it.
 */
export function optionArrowBytes(event: KeyboardEvent, apple: boolean = applePlatform()): string | null {
  if (!apple || event.type !== 'keydown') return null;
  if (!event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return null;
  if (event.key === 'ArrowLeft') return '\x1bb';
  if (event.key === 'ArrowRight') return '\x1bf';
  return null;
}

/**
 * Sends ⌥+← or ⌥+→ as a word move, and answers whether it did - then xterm
 * must not send its own bytes for the key.
 */
export function optionArrow(term: Typing, event: KeyboardEvent, apple: boolean = applePlatform()): boolean {
  const bytes = optionArrowBytes(event, apple);
  if (bytes === null) return false;
  event.preventDefault();
  term.input(bytes, true);
  return true;
}
