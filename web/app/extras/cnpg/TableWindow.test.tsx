import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { ReactElement } from 'react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { CellDetail } from './cells';
import { TableBrowser } from './TableBrowser';
import { TablePage, TableWindow, ident } from './TableWindow';
import type { Rows, StatementAnswer, Tables } from './data';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  Reflect.deleteProperty(document, 'execCommand');
});

type Reply = { status?: number; body: unknown };
type Replies = Record<string, Reply | ((sent: { method: string; body: string }) => Reply)>;

/** What each request sent: its address, its method and its body. */
const sent: { url: string; method: string; body: string }[] = [];

function stub(replies: Replies): void {
  sent.length = 0;
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
      const one = { url, method: (init?.method ?? 'GET').toUpperCase(), body: typeof init?.body === 'string' ? init.body : '' };
      sent.push(one);
      const answer = replies[url];
      const reply = typeof answer === 'function' ? answer(one) : answer;
      if (reply === undefined) return Promise.resolve(new Response(`no stub for ${url}`, { status: 599 }));
      return Promise.resolve(new Response(JSON.stringify(reply.body), { status: reply.status ?? 200, headers: { 'Content-Type': 'application/json' } }));
    }),
  );
}

const client = (): QueryClient => new QueryClient({ defaultOptions: { queries: { retry: false } } });

function at(table: string, queries: QueryClient): ReactElement {
  return (
    <QueryClientProvider client={queries}>
      <TableWindow cluster="kind" namespace="db" name="pg" database="shop" schema="public" table={table} onClose={() => undefined} />
    </QueryClientProvider>
  );
}

/** The window on a table; the answer moves it to another in place. */
function mount(table = 'orders'): (other: string) => void {
  const queries = client();
  const { rerender } = render(at(table, queries));
  return (other) => rerender(at(other, queries));
}

const BASE = '/x/kind/cnpg/clusters/db/pg';
const STATEMENT = `${BASE}/statement`;
const CHECK = `${STATEMENT}?db=shop`;
const ROWS: Rows = {
  schema: 'public', table: 'orders', verified: false, columnsTotal: 2, more: false, key: 'primary', start: 0,
  columns: [{ name: 'id', type: 'integer', primary: true }, { name: 'note', type: 'text' }],
  rows: [[{ text: '1' }, { text: 'a' }], [{ text: '2' }, { null: true }]],
};
const ANSWER: StatementAnswer = {
  database: 'shop', role: 'app', verified: true, command: 'SELECT 3', more: false,
  columns: [{ name: 'status', type: 'text' }, { name: 'n', type: 'bigint' }],
  rows: [[{ text: 'paid' }, { text: '12' }], [{ text: 'shipped' }, { text: '3' }], [{ text: 'pending' }, { null: true }]],
};
const OK = { [CHECK]: { body: { available: true } }, [`${BASE}/tables/public/orders`]: { body: ROWS } };

const statements = (): string[] => sent.filter((s) => s.url === STATEMENT && s.method === 'POST').map((s) => (JSON.parse(s.body) as { statement: string }).statement);

/** A filter on note and a sort on id, in the rows view. */
function filterAndSort(): void {
  fireEvent.change(screen.getByRole('combobox', { name: 'Filter column' }), { target: { value: 'note' } });
  fireEvent.change(screen.getByRole('combobox', { name: 'Filter operator' }), { target: { value: 'starts' } });
  fireEvent.change(screen.getByRole('textbox', { name: 'Filter value' }), { target: { value: 'a' } });
  fireEvent.click(screen.getByRole('button', { name: '+ filter' }));
  fireEvent.click(document.querySelector('[data-sort="id"]') as Element);
}

async function openSql(): Promise<HTMLTextAreaElement> {
  fireEvent.click(document.querySelector('[data-table-view="sql"]') as Element);
  return waitFor(() => {
    const found = document.querySelector<HTMLTextAreaElement>('[data-statement]');
    expect(found).not.toBeNull();
    return found as HTMLTextAreaElement;
  });
}

describe("a table window's cell", () => {
  it('is copied over plain HTTP, where the page is given no clipboard, and says so', async () => {
    vi.stubGlobal('isSecureContext', false);
    expect(navigator.clipboard).toBeUndefined();
    let written: string | undefined;
    Object.defineProperty(document, 'execCommand', { value: () => { written = document.querySelector<HTMLTextAreaElement>('body > textarea')?.value; return true; }, configurable: true });
    stub(OK);
    mount();
    fireEvent.click(await waitFor(() => {
      const found = document.querySelector('[data-cell="0:1"]');
      expect(found).not.toBeNull();
      return found as Element;
    }));
    const copy = document.querySelector('[data-cell-detail] [data-copy-state]') as HTMLElement;
    fireEvent.click(copy);
    expect(written).toBe('a');
    expect(copy.getAttribute('aria-label')).toBe('Copied.');
  });

  describe('says nothing of a copy', () => {
    const TWICE: Pick<Rows, 'rows'> = { rows: [[{ text: '1' }, { text: 'a' }], [{ text: '2' }, { text: 'a' }]] };
    const said = () => document.querySelector('[data-cell-detail] [data-copy-state]')?.getAttribute('aria-label');
    const copied = (): void => {
      fireEvent.click(document.querySelector('[data-cell-detail] [data-copy-state]') as Element);
      expect(said()).toBe('Copied.');
    };
    /** Copies a cell of the grid in this part of the page, then opens the one under it. */
    const copyThenOpenTheNext = async (inside: string): Promise<void> => {
      const cell = (at: string) => document.querySelector(`${inside} [data-cell="${at}"]`) as Element;
      await waitFor(() => expect(cell('1:1')).not.toBeNull());
      fireEvent.click(cell('0:1'));
      copied();
      fireEvent.click(cell('1:1'));
    };
    beforeEach(() => {
      vi.stubGlobal('isSecureContext', false);
      Object.defineProperty(document, 'execCommand', { value: () => true, configurable: true });
      stub({ ...OK, [`${BASE}/tables/public/orders`]: { body: { ...ROWS, ...TWICE } }, [STATEMENT]: { body: { ...ANSWER, ...TWICE } } });
    });

    it('once another cell of the rows is opened, the same text in it', async () => {
      mount();
      await copyThenOpenTheNext('[data-table-panel="rows"]');
      expect(said()).toBe('Copy');
    });

    it("once another cell of a statement's answer is opened, the same text in it", async () => {
      mount();
      await openSql();
      fireEvent.click(document.querySelector('[data-run]') as Element);
      await copyThenOpenTheNext('[data-table-panel="sql"]');
      expect(said()).toBe('Copy');
    });

    it("once another cell of the cluster page's table is opened, the same text in it", async () => {
      const tables: Tables = { database: 'shop', verified: true, schemas: ['public'], complete: true, tables: [{ schema: 'public', name: 'orders', kind: 'table', rows: 2, bytes: 8192 }] };
      render(
        <QueryClientProvider client={client()}>
          <TableBrowser cluster="kind" namespace="db" name="pg" tables={tables} />
        </QueryClientProvider>,
      );
      fireEvent.click(document.querySelector('[data-table="public.orders"]') as Element);
      await copyThenOpenTheNext('body');
      expect(said()).toBe('Copy');
    });

    it('once the cell holds another value', () => {
      const detail = (text: string) => <CellDetail column={{ name: 'note', type: 'text' }} value={{ text }} onClose={() => undefined} />;
      const { rerender } = render(detail('a'));
      copied();
      rerender(detail('b'));
      expect(said()).toBe('Copy');
    });
  });
});

describe("a table window's SQL tab", () => {
  it('asks nothing of the statement route until the SQL tab opens, then checks with a GET', async () => {
    stub(OK);
    mount();
    await waitFor(() => expect(document.querySelector('[data-window-rows] tbody')).not.toBeNull());
    expect(sent.some((s) => s.url.startsWith(STATEMENT))).toBe(false);
    await openSql();
    const check = sent.filter((s) => s.url.startsWith(STATEMENT));
    expect(check).toEqual([{ url: CHECK, method: 'GET', body: '' }]);
  });

  it('runs the statement on Run, as a POST naming the database, and draws the grid with its row count', async () => {
    stub({ ...OK, [STATEMENT]: { body: ANSWER } });
    mount();
    const box = await openSql();
    expect(box.value).toBe('SELECT * FROM public.orders');
    fireEvent.click(document.querySelector('[data-run]') as Element);
    await waitFor(() => expect(document.querySelector('[data-window-sql] tbody')).not.toBeNull());
    expect(JSON.parse(sent.find((s) => s.url === STATEMENT)?.body ?? '{}')).toEqual({ database: 'shop', statement: 'SELECT * FROM public.orders' });
    const first = [...document.querySelectorAll('[data-window-sql] tbody tr:first-child td')].map((td) => td.textContent);
    expect(first).toEqual(['paid', '12']);
    expect(document.querySelectorAll('[data-window-sql] tbody tr')).toHaveLength(3);
    expect(document.querySelector('[data-sql-result]')?.textContent).toContain('3 rows');
  });

  it('says 1,000+ rows when the statement had rows past the cap', async () => {
    const many = { ...ANSWER, more: true, rows: Array.from({ length: 1000 }, (_, i) => [{ text: String(i) }, { text: '1' }]) };
    stub({ ...OK, [STATEMENT]: { body: many } });
    mount();
    await openSql();
    fireEvent.click(document.querySelector('[data-run]') as Element);
    await waitFor(() => expect(document.querySelector('[data-sql-result]')).not.toBeNull());
    expect(document.querySelector('[data-sql-result]')?.textContent).toContain('1,000+ rows');
  });

  it('runs on Ctrl+Enter and on Cmd+Enter, never on Enter alone', async () => {
    stub({ ...OK, [STATEMENT]: { body: ANSWER } });
    mount();
    const box = await openSql();
    fireEvent.change(box, { target: { value: 'SELECT 1' } });
    fireEvent.keyDown(box, { key: 'Enter' });
    await new Promise((r) => setTimeout(r, 0));
    expect(statements()).toEqual([]);
    fireEvent.keyDown(box, { key: 'Enter', ctrlKey: true });
    await waitFor(() => expect(statements()).toEqual(['SELECT 1']));
    await waitFor(() => expect(document.querySelector('[data-sql-result]')).not.toBeNull());
    fireEvent.change(box, { target: { value: 'SELECT 2' } });
    fireEvent.keyDown(box, { key: 'Enter', metaKey: true });
    await waitFor(() => expect(statements()).toEqual(['SELECT 1', 'SELECT 2']));
  });

  it("names the platform's key in the Run button's tooltip", async () => {
    for (const [platform, key] of [['MacIntel', '⌘Enter'], ['iPad', '⌘Enter'], ['Win32', 'Ctrl+Enter'], ['Linux x86_64', 'Ctrl+Enter']] as const) {
      vi.spyOn(navigator, 'platform', 'get').mockReturnValue(platform);
      stub(OK);
      mount();
      await openSql();
      expect(document.querySelector('[data-run]')?.getAttribute('title'), platform).toBe(key);
      cleanup();
      vi.restoreAllMocks();
    }
  });

  it('starts another table fresh, with its own prefill and no filter, sort or statement of the previous one', async () => {
    const items = { ...ROWS, table: 'items' };
    stub({ ...OK, [STATEMENT]: { body: ANSWER }, [`${BASE}/tables/public/items`]: { body: items } });
    const moveTo = mount();
    await waitFor(() => expect(document.querySelector('[data-window-rows] tbody')).not.toBeNull());
    filterAndSort();
    await waitFor(() => expect(document.querySelector('[data-filter]')).not.toBeNull());
    const box = await openSql();
    fireEvent.change(box, { target: { value: 'SELECT status, n FROM public.orders' } });
    fireEvent.click(document.querySelector('[data-run]') as Element);
    await waitFor(() => expect(document.querySelector('[data-sql-result]')).not.toBeNull());
    moveTo('items');
    await waitFor(() => expect(document.querySelector('[data-window-rows] tbody')).not.toBeNull());
    expect(document.querySelector('[data-filter]')).toBeNull();
    expect(document.querySelector('[data-sort="id"]')?.closest('th')?.getAttribute('aria-sort')).toBeNull();
    const last = sent.filter((r) => r.url.endsWith('/tables/public/items')).at(-1);
    expect(last?.body).not.toContain('filters');
    expect(last?.body).not.toContain('sort');
    expect((await openSql()).value).toBe('SELECT * FROM public.items');
    expect(document.querySelector('[data-sql-result]')).toBeNull();
  });

  it('never runs on Ctrl+Enter while an input method is composing', async () => {
    stub({ ...OK, [STATEMENT]: { body: ANSWER } });
    mount();
    const box = await openSql();
    fireEvent.keyDown(box, { key: 'Enter', ctrlKey: true, isComposing: true });
    await new Promise((r) => setTimeout(r, 0));
    expect(statements()).toEqual([]);
  });

  it('keeps a typed statement and its answer across a look at Rows, and the rows view, with its filters and sort, mounted', async () => {
    stub({ ...OK, [STATEMENT]: { body: ANSWER } });
    mount();
    await waitFor(() => expect(document.querySelector('[data-window-rows] tbody')).not.toBeNull());
    const rowsPanel = document.querySelector('[data-window-rows]');
    filterAndSort();
    await waitFor(() => expect(sent.some((r) => r.body.includes('"sort":{"column":"id"}') && r.body.includes('"filters":[{"column":"note"'))).toBe(true));
    const box = await openSql();
    fireEvent.change(box, { target: { value: 'SELECT status, n FROM public.orders' } });
    fireEvent.click(document.querySelector('[data-run]') as Element);
    await waitFor(() => expect(document.querySelector('[data-sql-result]')).not.toBeNull());
    fireEvent.click(document.querySelector('[data-table-view="rows"]') as Element);
    expect(document.querySelector('[data-window-rows]')).toBe(rowsPanel);
    expect(document.querySelector('[data-filter]')?.getAttribute('data-filter')).toBe('note starts');
    expect(document.querySelector('[data-sort="id"]')?.closest('th')?.getAttribute('aria-sort')).toBe('ascending');
    expect(document.querySelector('[data-table-panel="sql"]')?.className).toContain('hidden');
    fireEvent.click(document.querySelector('[data-table-view="sql"]') as Element);
    expect(document.querySelector<HTMLTextAreaElement>('[data-statement]')?.value).toBe('SELECT status, n FROM public.orders');
    expect(document.querySelectorAll('[data-window-sql] tbody tr')).toHaveLength(3);
    expect(document.querySelector('[data-table-panel="rows"]')?.className).toContain('hidden');
    expect(document.querySelectorAll(`[data-statement]`)).toHaveLength(1);
    expect(statements()).toEqual(['SELECT status, n FROM public.orders']);
  });

  it("marks Postgres' error under its line and column in a statement of several lines", async () => {
    const failed = { status: 422, body: { code: 'statement_failed', message: 'column "totl" does not exist', detail: 'SQLSTATE 42703 · Perhaps you meant "total".', position: 22 } };
    stub({ ...OK, [STATEMENT]: failed });
    mount();
    const box = await openSql();
    // "totl" starts at character 22: line 2, column 7.
    fireEvent.change(box, { target: { value: 'SELECT status,\n  sum(totl) AS revenue\nFROM public.orders' } });
    fireEvent.click(document.querySelector('[data-run]') as Element);
    const error = await waitFor(() => {
      const found = document.querySelector('[data-sql-error="statement_failed"]');
      expect(found).not.toBeNull();
      return found as Element;
    });
    expect(error.querySelector('p')?.textContent).toBe('column "totl" does not exist');
    expect(error.querySelector('p')?.getAttribute('title')).toBe('SQLSTATE 42703 · Perhaps you meant "total".');
    const pre = error.querySelector('[data-sql-position="22"]');
    expect(pre?.textContent).toBe('  sum(totl) AS revenue\n      ^');
    expect(pre?.getAttribute('title')).toBe('Line 2, column 7');
  });

  it('keeps the caret under its column after a tab on the line', async () => {
    const failed = { status: 422, body: { code: 'statement_failed', message: 'column "totl" does not exist', position: 21 } };
    stub({ ...OK, [STATEMENT]: failed });
    mount();
    const box = await openSql();
    // "totl" starts at character 21: line 2, after a tab and "sum(".
    fireEvent.change(box, { target: { value: 'SELECT status,\n\tsum(totl)\nFROM public.orders' } });
    fireEvent.click(document.querySelector('[data-run]') as Element);
    const pre = await waitFor(() => {
      const found = document.querySelector('[data-sql-position="21"]');
      expect(found).not.toBeNull();
      return found as Element;
    });
    expect(pre.textContent).toBe('\tsum(totl)\n\t    ^');
  });

  it("draws the guard's refusal as the statement's error, with no caret", async () => {
    const refused = { status: 400, body: { code: 'not_a_read', message: 'The function lpad is not one this route runs.' } };
    stub({ ...OK, [STATEMENT]: refused });
    mount();
    await openSql();
    fireEvent.click(document.querySelector('[data-run]') as Element);
    const error = await waitFor(() => {
      const found = document.querySelector('[data-sql-error="not_a_read"]');
      expect(found).not.toBeNull();
      return found as Element;
    });
    expect(error.textContent).toBe('The function lpad is not one this route runs.');
    expect(error.querySelector('[data-sql-position]')).toBeNull();
    expect(document.querySelector('[data-statement]')).not.toBeNull();
  });

  it.each([
    ['409 sql_unavailable', 409, 'sql_unavailable', 'SQL needs PostgreSQL 16 or later.'],
    ['403 foreign_code', 403, 'foreign_code', "public.orders runs another role's code when read: not read."],
  ])('draws SQL off in one line on %s, and the rows still read', async (_, status, code, message) => {
    stub({ ...OK, [CHECK]: { status, body: { code, message } } });
    mount();
    fireEvent.click(document.querySelector('[data-table-view="sql"]') as Element);
    const off = await waitFor(() => {
      const found = document.querySelector(`[data-sql-off="${code}"]`);
      expect(found).not.toBeNull();
      return found as Element;
    });
    expect(off.tagName).toBe('P');
    expect(off.textContent).toBe(message);
    expect(document.querySelector('[data-statement]')).toBeNull();
    expect(document.querySelector('[data-table-panel="sql"] [data-state]')).toBeNull();
    fireEvent.click(document.querySelector('[data-table-view="rows"]') as Element);
    await waitFor(() => expect(document.querySelectorAll('[data-window-rows] tbody tr')).toHaveLength(2));
  });
});

describe('ident', () => {
  it('leaves a name Postgres folds to itself bare and quotes any other', () => {
    expect(ident('orders')).toBe('orders');
    expect(ident('order_lines2')).toBe('order_lines2');
    expect(ident('Orders')).toBe('"Orders"');
    expect(ident('a"b')).toBe('"a""b"');
    expect(ident('2024')).toBe('"2024"');
  });

  it('quotes a keyword Postgres or the statement route would read as one', () => {
    for (const word of ['user', 'order', 'group', 'with', 'case', 'end', 'between', 'from', 'select', 'rows']) {
      expect(ident(word)).toBe(`"${word}"`);
    }
    expect(ident('users')).toBe('users');
  });

  it('prefills the statement with the schema and the table, each quoted when needed', async () => {
    stub({ [`${STATEMENT}?db=shop`]: { body: { available: true } }, [`${BASE}/tables/public/Orders`]: { body: ROWS } });
    mount('Orders');
    const box = await openSql();
    expect(box.value).toBe('SELECT * FROM public."Orders"');
  });
});

describe('the table in a page of its own', () => {
  type Place = { cluster: string; namespace: string; name: string; database: string; schema: string; table: string };
  const HOME: Place = { cluster: 'kind', namespace: 'db', name: 'pg', database: 'shop', schema: 'public', table: 'orders' };
  const address = (p: Place): string => `/${p.cluster}/${p.namespace}/${p.name}?db=${p.database}&schema=${p.schema}&table=${p.table}`;
  /** Every stub a place needs: its rows and its statement check. */
  const replies = (p: Place): Replies => {
    const base = `/x/${p.cluster}/cnpg/clusters/${p.namespace}/${p.name}`;
    return {
      [`${base}/statement?db=${p.database}`]: { body: { available: true } },
      [`${base}/tables/${p.schema}/${p.table}`]: { body: { ...ROWS, schema: p.schema, table: p.table } },
    };
  };

  // Each part of the address, changed alone and in place, is another table:
  // the statement typed on the previous one is not kept (#592).
  for (const part of ['cluster', 'namespace', 'name', 'database', 'schema', 'table'] as const) {
    it(`starts fresh when only its ${part} changes in the address`, async () => {
      const there: Place = { ...HOME, [part]: `${HOME[part]}2` };
      stub({ ...replies(HOME), ...replies(there) });
      const router = createMemoryRouter([{ path: ':cluster/:namespace/:name', element: <TablePage /> }], { initialEntries: [address(HOME)] });
      render(
        <QueryClientProvider client={client()}>
          <RouterProvider router={router} />
        </QueryClientProvider>,
      );
      const typed = 'SELECT status, n FROM public.orders';
      fireEvent.change(await openSql(), { target: { value: typed } });
      await act(() => router.navigate(address(there)));
      await waitFor(() => expect(document.querySelector('[data-table-page]')?.getAttribute('data-table-page')).toBe(`${there.schema}.${there.table}`));
      const box = await openSql();
      expect(box.value).not.toBe(typed);
      expect(box.value).toContain(`${there.schema}.${there.table}`);
    });
  }
});
