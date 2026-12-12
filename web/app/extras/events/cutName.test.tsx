import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { CutName, headOf, tailOf } from './parts';

describe('a name cut in the middle', () => {
  it('leaves a short name whole', () => {
    expect(tailOf('checkout-api-6f9c-q0z')).toBe('');
    const { container } = render(<CutName name="checkout-api" />);
    const name = container.querySelector('[data-cut-name]');
    expect(name?.textContent).toBe('checkout-api');
    expect(name?.children).toHaveLength(0);
  });

  it('cuts from the twenty-fifth character, never before', () => {
    expect(tailOf('a'.repeat(24))).toBe('');
    expect(tailOf(`${'a'.repeat(20)}-bcd`)).toBe('');
    expect(tailOf('a'.repeat(25))).toBe('aaaaaaaaaa');
    expect(tailOf(`${'a'.repeat(16)}-7f9c6d8b5`)).not.toBe('');
  });

  it('keeps its end out of reach of the parent: no min-w-0 and no clip on the box', () => {
    const { container } = render(<CutName name="checkout-api-settlement-reconciliation-orchestrator-7f9c6d8b5-x2k9q" />);
    const box = container.querySelector('[data-cut-name]');
    expect(box?.className).toContain('grid-cols-[minmax(0,1fr)_auto]');
    expect(box?.className).not.toContain('min-w-0');
    expect(box?.className).not.toContain('overflow-hidden');
    expect(box?.querySelector('[data-cut-name-end]')?.className).toContain('whitespace-nowrap');
  });

  it("keeps a pod's ReplicaSet and pod hashes as its end", () => {
    expect(tailOf('checkout-api-settlement-reconciliation-orchestrator-7f9c6d8b5-x2k9q')).toBe('-7f9c6d8b5-x2k9q');
  });

  it('keeps the last ten characters where the last segments are long', () => {
    expect(tailOf('a-name-whose-last-segments-are-both-unusually-longsegment-anotherlongone')).toBe('herlongone');
    expect(tailOf('averyveryverylongnamewithnohyphensatallreally')).toBe('tallreally');
  });

  it("keeps an EKS node's first DNS label whole, so two nodes cut stay apart (#183)", () => {
    const one = 'ip-10-0-12-34.eu-west-1.compute.internal';
    const other = 'ip-10-0-77-201.eu-west-1.compute.internal';
    expect([headOf(one), headOf(other)]).toEqual(['ip-10-0-12-34', 'ip-10-0-77-201']);
    expect([tailOf(one), tailOf(other)]).toEqual(['', '']);
    const kept = [one, other].map((name) => {
      const { container } = render(<CutName name={name} />);
      const cut = container.querySelector('[data-cut-name]');
      expect(cut?.getAttribute('title')).toBe(name);
      expect(cut?.textContent).toBe(name);
      expect(cut?.className).toContain('grid-cols-[auto_minmax(0,1fr)]');
      expect(cut?.children[0]?.className).toContain('whitespace-nowrap');
      // The domain the nodes share is what gives way, at its end.
      expect(cut?.children[1]?.className).toContain('truncate');
      expect(cut?.children[1]?.textContent).toBe('.eu-west-1.compute.internal');
      return cut?.querySelector('[data-cut-name-start]')?.textContent;
    });
    expect(kept).toEqual(['ip-10-0-12-34', 'ip-10-0-77-201']);
  });

  it('keeps the next label of a short first one, so two API services of one version cut apart (#210)', () => {
    const custom = 'v1beta1.custom.metrics.k8s.io';
    const external = 'v1beta1.external.metrics.k8s.io';
    expect([headOf(custom), headOf(external)]).toEqual(['v1beta1.custom', 'v1beta1.external']);
    const kept = [custom, external].map((name) => {
      const { container } = render(<CutName name={name} />);
      const cut = container.querySelector('[data-cut-name]');
      expect(cut?.getAttribute('title')).toBe(name);
      expect(cut?.textContent).toBe(name);
      // Only the first label is never cut, so the row is held open no wider
      // than before; the next label gives way after the rest of the name.
      expect(cut?.className).toContain('grid-cols-[auto_minmax(0,auto)_minmax(0,1fr)]');
      expect(cut?.children[1]?.className).toContain('truncate');
      expect(cut?.children[2]?.textContent).toBe('.metrics.k8s.io');
      return [cut?.querySelector('[data-cut-name-start]')?.textContent, cut?.querySelector('[data-cut-name-next]')?.textContent];
    });
    expect(kept).toEqual([
      ['v1beta1', '.custom'],
      ['v1beta1', '.external'],
    ]);
    // Whole labels only, and never past HEAD_MAX: an EKS node keeps its first.
    expect(headOf('ip-10-0-77-201.eu-west-1.compute.internal')).toBe('ip-10-0-77-201');
    expect(headOf('a.b..c-long-enough-to-be-cut.example')).toBe('a.b');
  });

  it('keeps the end of a dotted name whose first label is too long to hold, or that needs no cut', () => {
    const name = `${'a'.repeat(21)}.example.internal`;
    expect(headOf(name)).toBe('');
    expect(tailOf(name)).toBe('e.internal');
    expect(headOf('ip-10-0-12-34.internal')).toBe('');
    expect(headOf(`.${'a'.repeat(30)}`)).toBe('');
  });

  it('draws the start and the end apart, the whole name as its text and tooltip', () => {
    const name = 'checkout-api-settlement-reconciliation-orchestrator-7f9c6d8b5-x2k9q';
    const { container } = render(<CutName name={name} />);
    const cut = container.querySelector('[data-cut-name]');
    expect(cut?.getAttribute('title')).toBe(name);
    expect(cut?.textContent).toBe(name);
    expect(cut?.children[0]?.className).toContain('truncate');
    expect(cut?.children[1]?.textContent).toBe('-7f9c6d8b5-x2k9q');
    expect(cut?.children[1]?.className).toContain('whitespace-nowrap');
  });
});
