import { cleanup, render } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { MemoryRouter } from 'react-router';

import { kafkaAnswers } from '../../../measure/kafka.fixture';
import type { Broker, State, Summary } from './data';
import { Brokers, brokerLevel, plates } from './figures';

const state = kafkaAnswers('demo')['/x/demo/kafka/clusters/shop/events/brokers'] as State;
const GIB = 2 ** 30;
const disk = (used: number) => ({ used: used * GIB, total: 100 * GIB, usable: (100 - used) * GIB });
const broker = (over: Partial<Broker>): Broker => ({ id: 1, ready: true, registered: true, leaders: 4, replicas: 12, disk: disk(10), ...over });

afterEach(cleanup);

describe("a broker's state", () => {
  it('draws what each broker said, and none in green where all are fine in a cluster that is not ready', () => {
    const of = (health: Summary['health']): Summary => ({ namespace: 'shop', name: 'events', health, warnings: [], listeners: [], pools: [], brokers: 2, controllers: 2 });
    const fine = [broker({ id: 0 }), broker({ id: 1 })];
    expect(plates(of('ready'), fine)).toEqual(['ok', 'ok']);
    expect(plates(of('notReady'), fine)).toEqual(['unknown', 'unknown']);
    expect(plates(of('notReady'), [broker({ id: 0 }), broker({ id: 1, registered: false })])).toEqual(['ok', 'bad']);
    expect(plates(of('ready'), [])).toEqual(['ok', 'ok']);
  });

  it('is not calm where it was not read, was not registered or is filling up', () => {
    expect(brokerLevel(broker({}))).toBe('ok');
    expect(brokerLevel(broker({ unread: { code: 'timeout', message: 'No answer.' } }))).toBe('unknown');
    expect(brokerLevel(broker({ registered: false }))).toBe('bad');
    expect(brokerLevel(broker({ pod: 'events-main-1', ready: false }))).toBe('bad');
    // No pod was read: whether it is ready was not said.
    expect(brokerLevel(broker({ ready: false }))).toBe('ok');
    expect(brokerLevel(broker({ disk: disk(80) }))).toBe('warn');
    expect(brokerLevel(broker({ disk: disk(95) }))).toBe('bad');
  });

  const card = (b: Broker) => {
    render(
      <MemoryRouter>
        <Brokers state={{ ...state, brokers: [b] }} old={false} href="/" />
      </MemoryRouter>,
    );
    return document.querySelector(`[data-broker="${String(b.id)}"]`);
  };

  it('says why a broker whose pod is not ready is red, and does not blame its disk', () => {
    const down = card(broker({ pod: 'events-main-1', ready: false }));
    expect(down?.getAttribute('data-level')).toBe('bad');
    expect(down?.textContent).toContain('Pod not ready');
    expect(down?.querySelector('[data-mark="bad"]')).not.toBeNull();
    // Ten percent of a disk is no trouble: its bar stays green.
    const bar = (li: Element | null) => li?.querySelector<HTMLElement>('[data-meter] .h-full')?.style.background;
    expect(bar(down)).toBe('var(--color-ok)');
    cleanup();
    const full = card(broker({ pod: 'events-main-1', disk: disk(80) }));
    expect(full?.querySelector('[data-mark="warn"]')).not.toBeNull();
    expect(bar(full)).toBe('var(--color-warn)');
    cleanup();
    const up = card(broker({ pod: 'events-main-1' }));
    expect(up?.textContent).not.toContain('Pod not ready');
    expect(up?.querySelector('[data-mark]')).toBeNull();
  });

  it('makes no more plates than a tower draws, however many brokers are declared', () => {
    const of = (health: Summary['health'], brokers: number): Summary => ({ namespace: 'shop', name: 'events', health, warnings: [], listeners: [], pools: [], brokers, controllers: 3 });
    expect(plates(of('ready', 3))).toHaveLength(3);
    expect(plates(of('ready', 5_000_000_000))).toEqual(['ok', 'ok', 'ok', 'ok', 'ok']);
    expect(plates({ ...of('notReady', 5_000_000_000), pools: [{ name: 'main', roles: ['broker'], replicas: 5_000_000_000 }], reason: 'Pod events-main-7 is not ready' })).toEqual(['bad', 'unknown', 'unknown', 'unknown', 'unknown']);
  });

  it('draws a disk it did not say as unknown, never as an empty one', () => {
    const draw = (b: Broker) => {
      const { container } = render(
        <MemoryRouter>
          <Brokers state={{ ...state, brokers: [b] }} old={false} href="/" />
        </MemoryRouter>,
      );
      const [meter, textContent] = [container.querySelector('[data-meter]')?.getAttribute('data-meter'), container.textContent];
      cleanup();
      return { meter, textContent };
    };
    const unknown = draw(broker({ disk: null }));
    expect(unknown.textContent).toContain('—');
    expect(unknown.textContent).not.toContain('0%');
    expect(unknown.meter).toBe('unknown');
    expect(draw(broker({ disk: disk(0) }))).toEqual({ meter: '0', textContent: expect.stringContaining('0%') as string });
  });
});
