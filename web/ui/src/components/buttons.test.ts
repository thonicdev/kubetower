import { describe, expect, it } from 'vitest';

import { btn, btnDanger, btnGhost, btnPrimary, btnSecondary, btnToggle, disabledLook } from './buttons';

/** The utilities of a class string, as a set. */
function classes(text: string): Set<string> {
  return new Set(text.split(/\s+/).filter((one) => one !== ''));
}

describe('a button that cannot be pressed', () => {
  it('is drawn in dashes whatever its kind, by `disabled` and by `aria-disabled`', () => {
    for (const one of [btn, btnSecondary, btnPrimary, btnDanger, btnGhost, btnToggle(false), btnToggle(true)]) {
      for (const how of ['disabled', 'aria-disabled']) {
        for (const look of ['cursor-not-allowed', 'border-dashed', 'bg-transparent', 'text-muted/90']) {
          expect([...classes(one)], one).toContain(`${how}:${look}`);
        }
      }
      // One color of frame, or the stylesheet's order would choose.
      expect([...classes(one)].filter((c) => /^disabled:border-(?!dashed)/.test(c))).toHaveLength(1);
    }
  });

  it('keeps the blue frame of the one that is chosen', () => {
    expect(classes(btnToggle(true)).has('disabled:border-accent')).toBe(true);
    for (const one of classes(disabledLook)) expect(one).not.toContain('accent');
  });
});

describe('the primary and a pressed toggle', () => {
  it('do not look alike: the primary is filled, a pressed toggle is not', () => {
    const primary = classes(btnPrimary);
    const pressed = classes(btnToggle(true));
    expect(btnToggle(true)).not.toBe(btnPrimary);
    expect(primary.has('bg-accent')).toBe(true);
    expect([...pressed].some((one) => one.startsWith('bg-'))).toBe(false);
    // Both carry the accent border; the fill is the whole difference, so it
    // is the thing pinned.
    expect(pressed.has('border-accent')).toBe(true);
  });

  it('draws a toggle that is not pressed as the usual button', () => {
    const off = classes(btnToggle(false));
    expect(off.has('border-line')).toBe(true);
    expect(off.has('border-accent')).toBe(false);
  });
});
