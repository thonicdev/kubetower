import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { DRAWINGS, Emblem } from './Emblem';

type State = 'on' | 'off' | 'unusable';
const svg = (props: Parameters<typeof Emblem>[0]) => render(<Emblem {...props} />).container.innerHTML;

describe('Emblem', () => {
  it('draws each in a shape of its own, on, off and unusable three ways', () => {
    const states: readonly State[] = ['on', 'off', 'unusable'];
    const drawn = DRAWINGS.flatMap((name) => states.map((state) => svg({ name, of: 'x', state }).replaceAll(name, '')));
    expect(DRAWINGS.length).toBeGreaterThan(0);
    expect(new Set(drawn).size).toBe(DRAWINGS.length * states.length);
  });

  it('draws no broken number, whichever the drawing', () => {
    for (const name of DRAWINGS) expect(svg({ name, of: 'x' })).not.toMatch(/NaN|undefined/);
  });

  it('fills nothing in the color of what is on while it is off', () => {
    for (const name of DRAWINGS) expect(svg({ name, of: 'x', state: 'off' }), name).not.toContain('var(--color-plate-ink-light)');
  });

  it('grays the one that is on and cannot open, and no other', () => {
    expect(svg({ name: 'shield', of: 'x', state: 'unusable' })).toContain('grayscale');
    expect(svg({ name: 'shield', of: 'x' })).not.toContain('grayscale');
    expect(svg({ name: 'shield', of: 'x', state: 'off' })).not.toContain('grayscale');
  });

  it('bare, draws the object alone: no plinth, gray rather than an outline while off', () => {
    for (const name of [...DRAWINGS, undefined]) {
      const [on, off] = (['on', 'off'] as const).map((state) => svg({ name, of: 'x', state, bare: true }));
      expect(on).not.toContain('var(--color-muted)');
      expect(on).not.toContain('-51 -55 102 84');
      expect(on).not.toContain('grayscale');
      expect(off).toContain('grayscale');
      // The same filled shapes, whatever the state.
      expect(off?.slice(off.indexOf('>'))).toBe(on?.slice(on.indexOf('>')));
    }
  });

  it('draws no empty path', () => {
    for (const name of DRAWINGS) expect(svg({ name, of: 'x' }), name).not.toContain(' d=""');
  });

  it('makes one for an extra that names none: the same for a key, another for the next', () => {
    const keys = ['api-latency', 'dns-errors', 'queue-depth', 'cert-dates', 'team-board', 'team-boards'];
    expect(svg({ of: 'api-latency' })).toBe(svg({ of: 'api-latency' }));
    expect(new Set(keys.map((of) => svg({ of }))).size).toBe(keys.length);
  });

  it('says nothing to a screen reader: the name is beside it', () => {
    const drawn = render(<Emblem name="shield" of="security" />).container.querySelector('svg');
    expect(drawn?.getAttribute('aria-hidden')).toBe('true');
  });
});
