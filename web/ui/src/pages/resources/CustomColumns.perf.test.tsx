import { act, cleanup, render } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, describe, expect, it } from 'vitest';

import type { Column, ListPage } from '../../api';
import { withinCeiling } from '../../testing/ceiling';
import { Grid } from './ResourceGrid';

/**
 * #232's acceptance: a list of 2,000 objects with three custom columns stays as
 * responsive as without. In the browser a custom column is three more cells a
 * row - the server projected them - so the cost is the grid's: the width walk
 * over every row of three more columns, and the cells of the rows in the
 * window. Timed against the same list without them, best of three each, so the
 * ratio is the measure and the machine's speed cancels out.
 */

const ROWS = 2000;

function column(key: string, label: string, order: number, extra: Partial<Column> = {}): Column {
  return {
    key,
    label,
    visible: true,
    order,
    sortable: true,
    secondary: false,
    gauged: false,
    copyable: false,
    prose: false,
    filterable: false,
    role: 'other',
    ...extra,
  };
}

const CONTAINERS = '.spec.template.spec.containers';
const CUSTOM = [
  `f:value:${CONTAINERS}[*].imagePullPolicy`,
  `f:count:${CONTAINERS}[*].env`,
  `f:present:${CONTAINERS}[*].readinessProbe`,
];

function deployments(custom: boolean): ListPage {
  const base = [
    column('name-0', 'Name', 0, { role: 'name' }),
    column('namespace-1', 'Namespace', 1, { role: 'namespace' }),
    column('ready-2', 'Ready', 2),
    column('up-to-date-3', 'Up-to-date', 3, { align: 'end' }),
    column('available-4', 'Available', 4, { align: 'end' }),
    column('image-5', 'Image', 5),
    column('age-6', 'Age', 9, { align: 'end' }),
  ];
  const added = custom
    ? [
        column(CUSTOM[0] ?? '', 'Pull policy', 6, { sortable: false }),
        column(CUSTOM[1] ?? '', 'Env', 7, { sortable: false, align: 'end' }),
        column(CUSTOM[2] ?? '', 'Readiness', 8, { sortable: false }),
      ]
    : [];
  return {
    kind: 'deployments',
    label: 'Deployments',
    namespaced: true,
    count: ROWS,
    columns: [...base, ...added],
    rows: Array.from({ length: ROWS }, (_, at) => {
      const name = `service-${String(at).padStart(4, '0')}`;
      return {
        id: `team-${String(at % 20)}/${name}`,
        name,
        namespace: `team-${String(at % 20)}`,
        cells: {
          'name-0': { text: name },
          'namespace-1': { text: `team-${String(at % 20)}` },
          'ready-2': { text: '2/2', tone: 'ok' },
          'up-to-date-3': { text: '2' },
          'available-4': { text: '2' },
          'image-5': { text: `registry.example/${name}:1.4.${String(at % 9)}` },
          'age-6': { text: `${String(1 + (at % 60))}d` },
          ...(custom
            ? {
                [CUSTOM[0] ?? '']: { text: at % 4 === 0 ? 'Always, IfNotPresent' : 'IfNotPresent' },
                [CUSTOM[1] ?? '']: at % 5 === 0 ? { text: '—' } : { text: String(at % 9) },
                [CUSTOM[2] ?? '']:
                  at % 3 === 0 ? { text: '—' } : at % 7 === 0 ? { text: '1/2', tone: 'warn' as const } : { text: '✓', tone: 'ok' as const },
              }
            : {}),
        },
      };
    }),
  };
}

afterEach(cleanup);

/** One mount of the grid, in milliseconds, and the rows it drew. */
async function mount(page: ListPage): Promise<{ took: number; drawn: number }> {
  const started = performance.now();
  render(
    <MemoryRouter>
      <Grid
        page={page}
        compact={false}
        sort={undefined}
        onSort={() => undefined}
        selected={[]}
        onPickNamespace={() => undefined}
        rowAction={() => undefined}
        rowMenu={() => undefined}
        rowMenuOpen={undefined}
        empty={null}
      />
    </MemoryRouter>,
  );
  await act(async () => {
    await new Promise((done) => requestAnimationFrame(() => done(null)));
  });
  const took = performance.now() - started;
  const drawn = document.querySelectorAll('tbody tr:not([data-spacer])').length;
  cleanup();
  return { took, drawn };
}

async function best(page: ListPage): Promise<{ took: number; drawn: number }> {
  let fastest = { took: Number.POSITIVE_INFINITY, drawn: 0 };
  for (let run = 0; run < 3; run++) {
    const one = await mount(page);
    if (one.took < fastest.took) fastest = one;
  }
  return fastest;
}

describe('2,000 Deployments with three custom columns', () => {
  it('draws as fast as without them, within a time ceiling', async () => {
    const plain = deployments(false);
    const custom = deployments(true);
    // A first mount of each warms the modules and the JIT for both.
    await mount(plain);
    await mount(custom);
    const without = await best(plain);
    const withThree = await best(custom);
    console.log(
      `2000 rows: ${without.took.toFixed(0)} ms without, ${withThree.took.toFixed(0)} ms with 3 custom columns (${(withThree.took / without.took).toFixed(2)}x)`,
    );
    // The window still draws a bounded number of rows either way.
    expect(withThree.drawn).toBeLessThan(100);
    expect(withThree.drawn).toBe(without.drawn);
    // Ten columns where there were seven: the ratio of the cells, plus room
    // for a loaded machine, and never past the window's own ceiling.
    withinCeiling(withThree.took, 3000);
    withinCeiling(withThree.took, without.took * 1.8 + 100);
  });
});
