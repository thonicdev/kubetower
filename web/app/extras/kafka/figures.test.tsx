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
    expect(down?.querySelector('svg')?.getAttribute('aria-label')).toBe('Broker 1: Pod not ready');
    expect(down?.querySelector('[data-deck]')?.getAttribute('data-deck')).toBe('bad');
    // Ten percent of a disk is no trouble: no mark beside it.
    expect(down?.querySelector('.text-3xl svg')).toBeNull();
    cleanup();
    expect(card(broker({ pod: 'events-main-1', disk: disk(80) }))?.querySelector('.text-3xl [data-mark="warn"]')).not.toBeNull();
    cleanup();
    const up = card(broker({ pod: 'events-main-1' }));
    expect(up?.textContent).not.toContain('Pod not ready');
    expect(up?.querySelector('[data-deck]')?.getAttribute('data-deck')).toBe('ok');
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
      const { innerHTML, textContent } = container;
      cleanup();
      return { innerHTML, textContent };
    };
    const unknown = draw(broker({ disk: null }));
    expect(unknown.textContent).toContain('—');
    expect(unknown.textContent).not.toContain('0%');
    const picture = (html: string) => /<svg.*?<\/svg>/s.exec(html)?.[0].replace(/aria-label="[^"]*"/, '');
    expect(picture(unknown.innerHTML)).not.toBe(picture(draw(broker({ disk: disk(0) })).innerHTML));
  });
});
