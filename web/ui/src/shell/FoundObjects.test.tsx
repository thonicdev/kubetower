import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, render } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import type { Found } from '../api';
import { FoundObjects } from './FoundObjects';

const pod = (name: string, namespace = 'payments') => ({
  kind: 'pods',
  label: 'Pods',
  namespace,
  ref: { text: name, href: `/c/prod/pods?namespace=${namespace}&search=${name}&open=${name}` },
});

let asked: string[];
let answer: (name: string) => unknown;

const whole = (items: Found['items'], rest: Partial<Found> = {}): unknown => ({
  state: 'ok',
  data: { items, more: false, notRead: [], ...rest },
});

beforeEach(() => {
  vi.useFakeTimers();
  asked = [];
  answer = () => whole([]);
  vi.stubGlobal('fetch', (input: string) => {
    const name = new URL(input, 'http://console').searchParams.get('name') ?? '';
    asked.push(name);
    return Promise.resolve(
      new Response(JSON.stringify(answer(name)), { status: 200, headers: { 'Content-Type': 'application/json' } }),
    );
  });
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

/** The section, and a hand that types: each letter 100 ms after the last. */
function box(): { type: (term: string) => Promise<void>; settle: () => Promise<void>; text: () => string; rows: () => string[] } {
  const client = new QueryClient();
  const at = (term: string) => (
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <FoundObjects cluster="prod" term={term} />
      </MemoryRouter>
    </QueryClientProvider>
  );
  const view = render(at(''));
  const pass = (ms: number): Promise<void> => act(async () => { await vi.advanceTimersByTimeAsync(ms); });
  let typed = '';
  return {
    type: async (more) => {
      for (const letter of more) {
        typed += letter;
        view.rerender(at(typed));
        await pass(100);
      }
    },
    settle: async () => {
      await pass(1000);
      // The answer lands a turn after the clock.
      await pass(0);
      await pass(0);
    },
    text: () => view.container.textContent,
    rows: () => [...view.container.querySelectorAll('[data-object]')].map((row) => row.getAttribute('data-object') ?? ''),
  };
}

describe('objects found by name', () => {
  it('asks once for a word, not once a letter, and links each match', async () => {
    answer = () => whole([pod('ledger-api-0')]);
    const { type, settle, rows } = box();
    await type('ledger');
    expect(asked).toEqual([]);
    await settle();
    expect(asked).toEqual(['ledger']);
    expect(rows()).toEqual(['ledger-api-0']);
    const row = document.querySelector('[data-object]');
    expect(row?.getAttribute('href')).toBe('/c/prod/pods?namespace=payments&search=ledger-api-0&open=ledger-api-0');
    // The box's keyboard walks `data-kind`.
    expect(row?.hasAttribute('data-kind')).toBe(true);
    expect(row?.textContent).toContain('payments');
  });

  it('asks nothing for one letter', async () => {
    const { type, settle, text } = box();
    await type('l');
    await settle();
    expect(asked).toEqual([]);
    expect(text()).toBe('');
  });

  it('narrows a whole answer in hand instead of asking again', async () => {
    answer = () => whole([pod('ledger-api-0'), pod('ledger-web-0')]);
    const { type, settle, rows } = box();
    await type('led');
    await settle();
    await type('ger-w');
    await settle();
    expect(asked).toEqual(['led']);
    expect(rows()).toEqual(['ledger-web-0']);
  });

  it.each([
    ['cut', { more: true }],
    ['short of a kind', { notRead: [{ kind: 'nodes', label: 'Nodes', state: 'forbidden', reason: { code: 'verb_denied', message: 'no' } }] }],
    [
      'short of a namespace',
      { notRead: [{ kind: 'pods', label: 'Pods', partial: true, state: 'unreadable', reason: { code: 'access_unreviewable', message: 'no' } }] },
    ],
  ] as const)('asks again where the answer in hand is %s', async (_, rest) => {
    answer = () => whole([pod('ledger-api-0')], rest as Partial<Found>);
    const { type, settle } = box();
    await type('led');
    await settle();
    await type('ger');
    await settle();
    expect(asked).toEqual(['led', 'ledger']);
  });

  it('asks again where the answer in hand is old', async () => {
    answer = () => whole([pod('ledger-api-0')]);
    const { type, settle } = box();
    await type('led');
    await settle();
    await act(async () => { await vi.advanceTimersByTimeAsync(31_000); });
    await type('ger');
    await settle();
    expect(asked).toEqual(['led', 'ledger']);
  });

  it('says a kind read in part apart from one not read, and keeps its matches', async () => {
    answer = () =>
      whole([pod('ledger-api-0')], {
        notRead: [
          { kind: 'pods', label: 'Pods', partial: true, state: 'unreadable', reason: { code: 'access_unreviewable', message: 'A namespace is left out.' } },
          { kind: 'nodes', label: 'Nodes', state: 'forbidden', reason: { code: 'verb_denied', message: 'no' } },
        ],
      } as Partial<Found>);
    const { type, settle, rows, text } = box();
    await type('ledger');
    await settle();
    expect(rows()).toEqual(['ledger-api-0']);
    expect(text()).toContain('Not searched: NodesNot fully searched: Pods');
    expect(document.querySelector('[title="Pods: A namespace is left out."]')).not.toBeNull();
  });

  it('never shows a row the term on screen does not match', async () => {
    answer = () => whole([pod('ledger-api-0')], { more: true });
    const { type, settle, rows, text } = box();
    await type('led');
    await settle();
    await type('x');
    expect(rows()).toEqual([]);
    expect(text()).toContain('Searching');
  });

  it('says what it left out, and tells a failure from no match', async () => {
    answer = () =>
      whole([pod('ledger-api-0')], {
        more: true,
        notRead: [{ kind: 'nodes', label: 'Nodes', state: 'forbidden', reason: { code: 'verb_denied', message: 'no' } }],
      } as Partial<Found>);
    const cut = box();
    await cut.type('ledger');
    await cut.settle();
    expect(cut.text()).toContain('More match than are shown');
    expect(cut.text()).toContain('Not searched: Nodes');
    cleanup();

    answer = () => ({ state: 'unreachable', reason: { code: 'cluster_unreachable', message: 'no route' } });
    const down = box();
    await down.type('ledger');
    await down.settle();
    expect(down.text()).toContain('The search failed');
    expect(down.text()).not.toContain('No object matches');
    cleanup();

    answer = () => whole([]);
    const none = box();
    await none.type('ledger');
    await none.settle();
    expect(none.text()).toContain('No object matches');
  });
});
