import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import type { ToolboxPlan } from './data';
import { ToolsPlan } from './ToolsPlan';

const plan: ToolboxPlan = {
  image: 'ghcr.io/thonicdev/kubetower-tools@sha256:' + 'ab'.repeat(32),
  target: 'app',
  purpose: 'jvm',
  reused: false,
  planned: true,
  user: 1000,
  group: 3000,
  capabilities: [],
  until: '2026-12-08T12:05:00Z',
  headroomMiB: 300,
  budgetMiB: 32,
  stays: true,
};

function warned(p: ToolboxPlan): (string | null)[] {
  const { container } = render(<ToolsPlan plan={p} onAdd={() => undefined} onCancel={() => undefined} />);
  return [...container.querySelectorAll('[data-jvm-tools-plan] [data-tone="warn"]')].map((pill) => pill.textContent);
}

describe('the plan of a tool container', () => {
  it('marks root, and only root', () => {
    expect(warned({ ...plan, user: 0, group: 0 })).toContain('root');
    expect(warned(plan)).not.toContain('root');
    expect(warned({ ...plan, user: null, group: null })).not.toContain('root');
  });
});
