import { cleanup, render } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { MemoryRouter } from 'react-router';

import { kafkaAnswers } from '../../../measure/kafka.fixture';
import type { Broker, State } from './data';
import { Brokers, brokerLevel } from './figures';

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
