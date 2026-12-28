import { render } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { describe, expect, it } from 'vitest';

import type { Level } from './level';
import { TowerTile, Tower, type Trouble } from './TowerTile';

const plates = (list: readonly Level[]) => [...render(<Tower plates={list} />).container.querySelectorAll('[data-plate]')].map((e) => e.getAttribute('data-plate')).reverse();
const troubles = (list: readonly Trouble[]) =>
  render(
    <MemoryRouter>
      <TowerTile to="/x" name="orders" sub="shop" drawing={null} troubles={list} facts={[]} title="" />
    </MemoryRouter>,
  ).container.querySelector('[data-troubles]')?.textContent;

describe('Tower', () => {
  it('draws a plate for each, the first at the top', () => {
    expect(plates(['ok', 'bad', 'busy'])).toEqual(['ok', 'bad', 'busy']);
  });
  it('keeps the first and those in the worst state where it cannot hold them all', () => {
    expect(plates(['ok', 'ok', 'ok', 'ok', 'warn', 'ok', 'bad'])).toEqual(['ok', 'bad', 'warn', 'ok', 'ok']);
  });
  it('draws an outline where there is none', () => {
    expect(plates([])).toEqual(['off']);
  });
});

describe('TowerTile', () => {
  it('names every trouble, the worst first and with its message', () => {
    expect(troubles([{ level: 'warn', word: 'Certs in 5 d' }, { level: 'bad', word: 'Degraded', more: 'orders-3 failed' }])).toBe('Degraded · orders-3 failed · Certs in 5 d');
  });
  it('cuts a long message and no name of a trouble', () => {
    expect(troubles([{ level: 'bad', word: 'Backup failed', more: 'x'.repeat(200) }, { level: 'warn', word: 'Certs in 5 d' }])).toBe(`Backup failed · ${'x'.repeat(90)}… · Certs in 5 d`);
  });
  it('draws nothing where nothing is wrong', () => {
    expect(troubles([])).toBeUndefined();
  });
});

describe('a tile with nothing to open', () => {
  it('is no link, and says the same', () => {
    render(
      <MemoryRouter>
        <TowerTile name="orders" sub="shop" drawing={null} troubles={[{ level: 'bad', word: 'Down' }]} facts={[]} title="shop/orders" />
      </MemoryRouter>,
    );
    expect(document.querySelector('a')).toBeNull();
    expect(document.querySelector('[title="shop/orders"]')?.textContent).toBe('ordersshopDown');
  });
});
