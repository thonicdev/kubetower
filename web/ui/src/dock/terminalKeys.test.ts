import { describe, expect, it, vi } from 'vitest';

import { optionArrow, optionArrowBytes } from './terminalKeys';

function key(init: KeyboardEventInit & { key: string }, type = 'keydown'): KeyboardEvent {
  return new KeyboardEvent(type, { cancelable: true, ...init });
}

describe('⌥+arrow in the terminal', () => {
  it('moves by word on an Apple platform, as Terminal.app sends it', () => {
    expect(optionArrowBytes(key({ key: 'ArrowLeft', altKey: true }), true)).toBe('\x1bb');
    expect(optionArrowBytes(key({ key: 'ArrowRight', altKey: true }), true)).toBe('\x1bf');
  });

  it('leaves Alt+arrow to xterm on Linux and Windows', () => {
    expect(optionArrowBytes(key({ key: 'ArrowLeft', altKey: true }), false)).toBeNull();
    expect(optionArrowBytes(key({ key: 'ArrowRight', altKey: true }), false)).toBeNull();
  });

  it('leaves ⌥ with a character key alone, so ⌥+n and ⌥+( still type', () => {
    expect(optionArrowBytes(key({ key: '~', code: 'KeyN', altKey: true }), true)).toBeNull();
    expect(optionArrowBytes(key({ key: '{', code: 'Digit5', altKey: true }), true)).toBeNull();
    expect(optionArrowBytes(key({ key: 'Dead', code: 'KeyE', altKey: true }), true)).toBeNull();
  });

  it('leaves the other arrows and modifiers to xterm', () => {
    expect(optionArrowBytes(key({ key: 'ArrowLeft', altKey: true, shiftKey: true }), true)).toBeNull();
    expect(optionArrowBytes(key({ key: 'ArrowRight', altKey: true, metaKey: true }), true)).toBeNull();
    expect(optionArrowBytes(key({ key: 'ArrowLeft', altKey: true, ctrlKey: true }), true)).toBeNull();
    expect(optionArrowBytes(key({ key: 'ArrowLeft' }), true)).toBeNull();
    expect(optionArrowBytes(key({ key: 'ArrowUp', altKey: true }), true)).toBeNull();
  });

  it('translates the key press only, not its release', () => {
    expect(optionArrowBytes(key({ key: 'ArrowLeft', altKey: true }, 'keyup'), true)).toBeNull();
  });

  it('types the word move into the terminal and keeps the browser from the key', () => {
    const term = { input: vi.fn() };
    const event = key({ key: 'ArrowLeft', altKey: true });
    expect(optionArrow(term, event, true)).toBe(true);
    expect(term.input).toHaveBeenCalledWith('\x1bb', true);
    expect(event.defaultPrevented).toBe(true);

    const other = key({ key: 'ArrowLeft', altKey: true });
    expect(optionArrow(term, other, false)).toBe(false);
    expect(term.input).toHaveBeenCalledTimes(1);
    expect(other.defaultPrevented).toBe(false);
  });
});
