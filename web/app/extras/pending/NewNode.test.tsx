import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { NewNode } from './NewNode';
import type { Scaler } from './data';

const READ = '2026-11-11T14:30:00Z';
const AT = '2026-11-11T14:27:00Z';

const said = (scaler: Scaler): string => {
  const { unmount } = render(<NewNode scaler={scaler} read={READ} />);
  const text = screen.getByRole('region', { name: 'New node' }).textContent;
  unmount();
  return text;
};

describe('whether a node is coming for a pending pod', () => {
  it('says each state in its own words', () => {
    expect(said({ state: 'coming', by: 'cluster-autoscaler', at: AT, targets: [{ name: 'pool-b', from: 0, to: 1, max: 10 }] })).toBe(
      'Node comingpool-b · 0 → 1, max 10cluster-autoscaler · 3m ago',
    );
    expect(said({ state: 'chosen', by: 'Karpenter', at: AT, targets: [{ name: 'worker-12' }] })).toBe('Node chosenworker-12Karpenter · 3m ago');
    expect(said({ state: 'no', by: 'cluster-autoscaler', at: AT, reasons: [{ groups: 1, text: 'max node group size reached' }, { groups: 2, text: 'not ready for scale-up' }] })).toBe(
      'No new nodecluster-autoscaler · 3m ago1 node groupmax node group size reached2 node groupsnot ready for scale-up',
    );
    expect(said({ state: 'silent', by: 'Karpenter' })).toBe('New node not decidedKarpenter');
  });

  it('tells a cluster without an autoscaler from one that could not be read, and both from a refusal', () => {
    expect(said({ state: 'absent' })).toBe('No autoscaler');
    expect(said({ state: 'unread' })).toBe('Autoscaler not read');
  });

  it('draws four reasons, and the others when asked', () => {
    render(<NewNode scaler={{ state: 'no', by: 'Karpenter', at: AT, reasons: ['a', 'b', 'c', 'd', 'e', 'f'].map((pool) => ({ pool, text: 'no instance type has enough resources' })) }} read={READ} />);
    expect(screen.getAllByRole('listitem')).toHaveLength(4);
    fireEvent.click(screen.getByRole('button', { name: '2 more' }));
    expect(screen.getAllByRole('listitem')).toHaveLength(6);
    expect(screen.queryByRole('button')).toBeNull();
  });
});
