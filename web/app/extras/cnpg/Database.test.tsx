import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { Database } from './Database';
import type { Openable, Rows, Source, Stats, Tables } from './data';
import { GRANT } from './states';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

type Replies = Record<string, { status?: number; body: unknown } | ((sent: { method: string; body: string }) => { status?: number; body: unknown })>;

/** What each request sent: its method and its body. */
const sent: { url: string; method: string; body: string }[] = [];

function stub(replies: Replies): string[] {
  const asked: string[] = [];
  sent.length = 0;
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
      const one = { url, method: (init?.method ?? 'GET').toUpperCase(), body: typeof init?.body === 'string' ? init.body : '' };
      asked.push(url);
      sent.push(one);
      const answer = replies[url];
      const reply = typeof answer === 'function' ? answer(one) : answer;
      if (reply === undefined) return Promise.resolve(new Response(`no stub for ${url}`, { status: 599 }));
      return Promise.resolve(new Response(JSON.stringify(reply.body), { status: reply.status ?? 200, headers: { 'Content-Type': 'application/json' } }));
    }),
  );
  return asked;
}

/** Draws the section, and returns how the page draws it again with another list. */
function mount(databases?: readonly Openable[], sources?: readonly Source[]): (next: readonly Openable[]) => void {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const at = (list?: readonly Openable[]) => (
    <QueryClientProvider client={client}>
      <Database cluster="kind" namespace="db" name="pg" databases={list} sources={sources} />
    </QueryClientProvider>
  );
  const { rerender } = render(at(databases));
  return (next) => rerender(at(next));
}

const BASE = '/x/kind/cnpg/clusters/db/pg';
const STATS: Stats = {
  database: 'shop', verified: false, version: '17.2', connections: 12, maxConnections: 200, cacheHit: 0.99, commits: 5000, rollbacks: 7, deadlocks: 0,
  databases: [{ name: 'shop', bytes: 104857600 }, { name: 'postgres', bytes: 8000000 }],
  replicas: [{ name: 'pg-2', state: 'streaming' }, { name: 'pg-3', state: 'streaming', lagBytes: 2048 }],
};
const TABLES: Tables = {
  database: 'shop', verified: false, schemas: ['public'], complete: true,
  tables: [{ schema: 'public', name: 'orders', kind: 'table', rows: 1200, bytes: 245760 }, { schema: 'public', name: 'v_month', kind: 'view', rows: -1, bytes: 0 }],
};
const ROWS: Rows = {
  schema: 'public', table: 'orders', verified: false, columnsTotal: 5, more: true, key: 'primary', next: 'next-1', start: 0,
  columns: [{ name: 'id', type: 'integer', primary: true }, { name: 'note', type: 'text' }, { name: 'blob', type: 'bytea' }, { name: 'paid', type: 'boolean' }, { name: 'doc', type: 'jsonb' }],
  rows: [
    [{ text: '1' }, { text: 'a'.repeat(512), cut: true }, { bytes: 2048, hex: '00ff' }, { text: 't' }, { text: '{"a":{"b":1}}' }],
    [{ text: '2' }, { null: true }, { null: true }, { text: 'f' }, { null: true }],
  ],
};
const PAGE_2: Rows = { ...withoutNext(ROWS), more: false, start: 100, rows: [[{ text: '101' }, { text: 'z' }, { null: true }, { text: 't' }, { null: true }]] };

function withoutNext(rows: Rows): Rows {
  const copy = { ...rows };
  delete copy.next;
  return copy;
}

async function openOrders(): Promise<void> {
  fireEvent.click(screen.getByRole('button', { name: 'Connect' }));
  fireEvent.click(await waitFor(() => {
    const found = document.querySelector('[data-table="public.orders"]');
    expect(found).not.toBeNull();
    return found as Element;
  }));
  await waitFor(() => expect(document.querySelector('[data-rows="public.orders"] tbody')).not.toBeNull());
}

describe("a CNPG cluster's database", () => {
  it('reads nothing until Connect, then the statistics and the tables, once', async () => {
    const asked = stub({ [`${BASE}/stats`]: { body: STATS }, [`${BASE}/tables`]: { body: TABLES } });
    mount();
    expect(document.querySelector('[data-database="off"]')).not.toBeNull();
    expect(asked).toHaveLength(0);
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }));
    await waitFor(() => expect(document.querySelector('[data-figure="Connections"]')?.textContent).toBe('Connections12 / 200'));
    expect(document.querySelector('[data-figure="Cache hit"]')?.textContent).toBe('Cache hit99.0%');
    expect(document.querySelector('[data-db="shop"]')?.textContent).toContain('100 MiB');
    expect(document.querySelector('[data-replica="pg-2"]')?.textContent).toContain('—');
    expect(document.querySelector('[data-replica="pg-3"]')?.textContent).toContain('2.0 KiB');
    expect(screen.getByText('TLS unverified')).toBeTruthy();
    await waitFor(() => expect(document.querySelector('[data-table="public.orders"]')).not.toBeNull());
    expect(document.querySelector('[data-table="public.v_month"]')?.textContent).toContain('view');
    expect(asked.filter((u) => u.startsWith(BASE))).toEqual([`${BASE}/stats`, `${BASE}/tables`]);
  });

  it("draws a table's rows for their types: cut values, nulls, bytes, booleans, its key", async () => {
    stub({ [`${BASE}/stats`]: { body: STATS }, [`${BASE}/tables`]: { body: TABLES }, [`${BASE}/tables/public/orders`]: { body: ROWS } });
    mount();
    await openOrders();
    const cells = [...document.querySelectorAll('[data-rows] tbody tr:first-child td')].map((td) => td.textContent);
    expect(cells).toEqual(['1', `${'a'.repeat(512)}…`, '2.0 KiB 00ff', 'true', '{"a":{"b":1}}']);
    expect(document.querySelectorAll('[data-rows] tbody tr:nth-child(2) td')[1]?.textContent).toBe('null');
    expect(document.querySelectorAll('[data-rows] tbody tr:nth-child(2) td')[3]?.textContent).toBe('false');
    expect(document.querySelector('[data-rows] thead th')?.textContent).toContain('key');
    expect(screen.getByText('by key')).toBeTruthy();
    expect(screen.getByText('1–2')).toBeTruthy();
  });

  it('asks the next page with its cursor in a POST body, never in the address, and goes back', async () => {
    stub({
      [`${BASE}/stats`]: { body: STATS },
      [`${BASE}/tables`]: { body: TABLES },
      [`${BASE}/tables/public/orders`]: ({ body }) => ({ body: (JSON.parse(body) as { cursor: string }).cursor === 'next-1' ? PAGE_2 : ROWS }),
    });
    mount();
    await openOrders();
    const first = sent.find((s) => s.url === `${BASE}/tables/public/orders`);
    expect(first?.method).toBe('POST');
    expect(JSON.parse(first?.body ?? '{}')).toEqual({ database: 'shop', cursor: '' });
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }));
    await waitFor(() => expect(screen.getByText('101–101')).toBeTruthy());
    const pages = sent.filter((s) => s.url.startsWith(`${BASE}/tables/public/orders`));
    expect(pages.map((s) => s.url)).toEqual([`${BASE}/tables/public/orders`, `${BASE}/tables/public/orders`]);
    expect(JSON.parse(pages[1]?.body ?? '{}')).toEqual({ database: 'shop', cursor: 'next-1' });
    expect((screen.getByRole('button', { name: 'Next page' }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: 'Previous page' }));
    await waitFor(() => expect(screen.getByText('1–2')).toBeTruthy());
  });

  it('marks where the pages stop short: 4 MiB, the offset ceiling, a key too long', async () => {
    for (const [rows, mark] of [
      [{ ...ROWS, bounded: true }, '4 MiB'],
      [{ ...withoutNext(ROWS), key: 'offset' as const }, '10,000 max'],
      [withoutNext(ROWS), 'last page'],
    ] as const) {
      stub({ [`${BASE}/stats`]: { body: STATS }, [`${BASE}/tables`]: { body: TABLES }, [`${BASE}/tables/public/orders`]: { body: rows } });
      mount();
      await openOrders();
      expect(screen.getByText(mark)).toBeTruthy();
      cleanup();
    }
    stub({ [`${BASE}/stats`]: { body: STATS }, [`${BASE}/tables`]: { body: TABLES }, [`${BASE}/tables/public/orders`]: { body: ROWS } });
    mount();
    await openOrders();
    for (const mark of ['4 MiB', '10,000 max', 'last page']) expect(screen.queryByText(mark)).toBeNull();
  });

  it('opens a cell in full, JSON laid out', async () => {
    stub({ [`${BASE}/stats`]: { body: STATS }, [`${BASE}/tables`]: { body: TABLES }, [`${BASE}/tables/public/orders`]: { body: ROWS } });
    mount();
    await openOrders();
    fireEvent.click(document.querySelector('[data-cell="0:4"]') as Element);
    expect(document.querySelector('[data-cell-detail] pre')?.textContent).toBe('{\n  "a": {\n    "b": 1\n  }\n}');
    fireEvent.click(document.querySelector('[data-cell="0:1"]') as Element);
    expect(document.querySelector('[data-cell-detail]')?.textContent).toContain('cut');
    fireEvent.click(screen.getByRole('button', { name: 'Close the value' }));
    expect(document.querySelector('[data-cell-detail]')).toBeNull();
  });

  describe('over plain HTTP, where the page is given no clipboard', () => {
    const detail = () => document.querySelector('[data-cell-detail]') as Element;
    const copy = () => detail().querySelector('[data-copy-state]') as HTMLElement;

    async function openCell(at: string): Promise<void> {
      vi.stubGlobal('isSecureContext', false);
      expect(navigator.clipboard).toBeUndefined();
      stub({ [`${BASE}/stats`]: { body: STATS }, [`${BASE}/tables`]: { body: TABLES }, [`${BASE}/tables/public/orders`]: { body: ROWS } });
      mount();
      await openOrders();
      fireEvent.click(document.querySelector(`[data-cell="${at}"]`) as Element);
    }

    afterEach(() => {
      Reflect.deleteProperty(document, 'execCommand');
    });

    it('copies the value as it was read the other way, and says so', async () => {
      let written: string | undefined;
      Object.defineProperty(document, 'execCommand', { value: () => { written = document.querySelector<HTMLTextAreaElement>('body > textarea')?.value; return true; }, configurable: true });
      await openCell('0:4');
      fireEvent.click(copy());
      // As read, not as laid out.
      expect(written).toBe('{"a":{"b":1}}');
      expect(copy().getAttribute('aria-label')).toBe('Copied.');
      // Another value has not been copied.
      fireEvent.click(document.querySelector('[data-cell="0:0"]') as Element);
      expect(copy().getAttribute('aria-label')).toBe('Copy');
    });

    it('selects the value where the browser refuses that too, and says so', async () => {
      Object.defineProperty(document, 'execCommand', { value: () => false, configurable: true });
      await openCell('0:1');
      fireEvent.click(copy());
      // The value alone, without the mark that says it is cut.
      expect(window.getSelection()?.toString()).toBe('a'.repeat(512));
      expect(copy().getAttribute('aria-label')).toMatch(/The text is selected/);
    });
  });

  it('reads another database the user may open from its own list', async () => {
    const other: Tables = { ...TABLES, database: 'reporting', tables: [{ schema: 'public', name: 'daily', kind: 'table', rows: 10, bytes: 8192 }] };
    stub({ [`${BASE}/stats`]: { body: STATS }, [`${BASE}/tables`]: { body: { ...TABLES, databases: ['shop', 'reporting'] } }, [`${BASE}/tables?db=reporting`]: { body: other } });
    mount();
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }));
    const pick = await waitFor(() => screen.getByRole('combobox', { name: 'Database' }));
    fireEvent.change(pick, { target: { value: 'reporting' } });
    await waitFor(() => expect(document.querySelector('[data-table="public.daily"]')).not.toBeNull());
    expect(document.querySelector('[data-table="public.orders"]')).toBeNull();
  });

  it('tells tables the role may not read from an empty database', async () => {
    stub({ [`${BASE}/stats`]: { body: STATS }, [`${BASE}/tables`]: { body: { ...TABLES, tables: [], role: 'app', unreadable: 7 } } });
    mount();
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }));
    await waitFor(() => expect(document.querySelector('[data-table-empty]')?.textContent).toBe('7 not readable as app'));
    // The count is said once, by the pill.
    expect(screen.getAllByText(/^0 tables$/)).toHaveLength(1);
  });

  it('counts the unreadable tables beside the readable ones', async () => {
    stub({ [`${BASE}/stats`]: { body: STATS }, [`${BASE}/tables`]: { body: { ...TABLES, role: 'app', unreadable: 3 } } });
    mount();
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }));
    await waitFor(() => expect(document.querySelector('[data-unreadable]')?.textContent).toBe('3 not readable as app'));
    expect(document.querySelector('[data-table-empty]')).toBeNull();
  });

  it('says an empty database is empty', async () => {
    stub({ [`${BASE}/stats`]: { body: STATS }, [`${BASE}/tables`]: { body: { ...TABLES, tables: [], role: 'app', unreadable: 0 } } });
    mount();
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }));
    await waitFor(() => expect(document.querySelector('[data-table-empty]')?.textContent).toBe('No table'));
    expect(document.querySelector('[data-unreadable]')).toBeNull();
  });

  it('opens the table in a window, where filters and a sort reach the read', async () => {
    stub({ [`${BASE}/stats`]: { body: STATS }, [`${BASE}/tables`]: { body: TABLES }, [`${BASE}/tables/public/orders`]: { body: ROWS } });
    mount();
    await openOrders();
    fireEvent.click(document.querySelector('[data-open-window]') as Element);
    const win = await waitFor(() => {
      const found = document.querySelector('[data-table-window="public.orders"]');
      expect(found?.querySelector('tbody')).not.toBeNull();
      return found as Element;
    });
    expect(win.querySelector('[data-pill][title="Beta: tell us what you think"]')?.textContent).toBe('Beta');
    fireEvent.change(screen.getByRole('combobox', { name: 'Filter column' }), { target: { value: 'note' } });
    fireEvent.change(screen.getByRole('combobox', { name: 'Filter operator' }), { target: { value: 'starts' } });
    fireEvent.change(screen.getByRole('textbox', { name: 'Filter value' }), { target: { value: 'ab' } });
    fireEvent.click(screen.getByRole('button', { name: '+ filter' }));
    await waitFor(() => expect(sent.some((r) => r.body.includes('"filters":[{"column":"note","op":"starts","value":"ab"}]'))).toBe(true));
    fireEvent.click(win.querySelector('[data-sort="paid"]') as Element);
    await waitFor(() => expect(sent.some((r) => r.body.includes('"sort":{"column":"paid"}'))).toBe(true));
    fireEvent.click(win.querySelector('[data-sort="paid"]') as Element);
    await waitFor(() => expect(sent.some((r) => r.body.includes('"sort":{"column":"paid","desc":true}'))).toBe(true));
    fireEvent.click(screen.getByRole('button', { name: 'Remove the filter on note' }));
    await waitFor(() => expect(win.querySelector('[data-filter]')).toBeNull());
  });

  it('offers the table in a page of its own, its address naming the database, schema and table', async () => {
    stub({
      '/api/capabilities': { body: { nativeWindow: false } },
      [`${BASE}/stats`]: { body: STATS },
      [`${BASE}/tables`]: { body: TABLES },
      [`${BASE}/tables/public/orders`]: { body: ROWS },
    });
    mount();
    await openOrders();
    fireEvent.click(document.querySelector('[data-open-window]') as Element);
    const link = await waitFor(() => {
      const found = document.querySelector('[data-new-window]');
      expect(found).not.toBeNull();
      return found as HTMLAnchorElement;
    });
    expect(link.getAttribute('href')).toBe('/w/c/kind/x/cnpg/clusters/db/pg/table?db=shop&schema=public&table=orders');
    expect(link.getAttribute('target')).toBe('_blank');
  });

  it('offers no ⧉ in the desktop window, and asks for no window', async () => {
    stub({
      '/api/capabilities': { body: { nativeWindow: true } },
      [`${BASE}/stats`]: { body: STATS },
      [`${BASE}/tables`]: { body: TABLES },
      [`${BASE}/tables/public/orders`]: { body: ROWS },
    });
    mount();
    await openOrders();
    fireEvent.click(document.querySelector('[data-open-window]') as Element);
    await waitFor(() => expect(document.querySelector('[data-table-window]')).not.toBeNull());
    await waitFor(() => expect(sent.some((r) => r.url === '/api/capabilities')).toBe(true));
    await waitFor(() => expect(document.querySelector('[data-new-window]')).toBeNull());
    expect(sent.some((r) => r.url === '/api/window')).toBe(false);
  });

  it('offers no ⧉ while the capabilities are not known yet, nor when they could not be read', async () => {
    stub({ [`${BASE}/stats`]: { body: STATS }, [`${BASE}/tables`]: { body: TABLES }, [`${BASE}/tables/public/orders`]: { body: ROWS } });
    const answered = vi.mocked(fetch);
    let release: (r: Response) => void = () => undefined;
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
        if (url === '/api/capabilities') {
          sent.push({ url, method: 'GET', body: '' });
          return new Promise<Response>((resolve) => {
            release = resolve;
          });
        }
        return answered(input, init);
      }),
    );
    mount();
    await openOrders();
    fireEvent.click(document.querySelector('[data-open-window]') as Element);
    await waitFor(() => expect(document.querySelector('[data-table-window="public.orders"] tbody')).not.toBeNull());
    await waitFor(() => expect(sent.some((r) => r.url === '/api/capabilities')).toBe(true));
    expect(document.querySelector('[data-new-window]')).toBeNull();
    release(new Response('down', { status: 503 }));
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(document.querySelector('[data-new-window]')).toBeNull();
  });

  it("refuses another role's table in the window with the server's line", async () => {
    const foreign = { status: 403, body: { code: 'foreign_code', message: "public.orders runs another role's code when read: not read." } };
    stub({ [`${BASE}/stats`]: { body: STATS }, [`${BASE}/tables`]: { body: TABLES }, [`${BASE}/tables/public/orders`]: foreign });
    mount();
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }));
    fireEvent.click(await waitFor(() => {
      const found = document.querySelector('[data-table="public.orders"]');
      expect(found).not.toBeNull();
      return found as Element;
    }));
    await waitFor(() => expect(document.querySelector('[data-code="foreign_code"]')?.textContent).toContain("another role's code"));
    expect(screen.queryByRole('button', { name: 'SQL' })).toBeNull();
  });

  it('refuses a superuser credential before any table', async () => {
    const refused = { status: 403, body: { code: 'superuser_refused', message: 'postgres is a superuser: not read as one.' } };
    stub({ [`${BASE}/stats`]: { body: STATS }, [`${BASE}/tables`]: refused });
    mount();
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }));
    await waitFor(() => expect(document.querySelector('[data-code="superuser_refused"]')?.textContent).toContain('superuser'));
    expect(document.querySelector('[data-table-window]')).toBeNull();
  });

  it("says a Secret the person may not read as a refusal, not a failure", async () => {
    const refused = { status: 403, body: { code: 'secret_denied', message: 'You may not read the Secret db/pg-app that holds the cluster’s password.' } };
    stub({ [`${BASE}/stats`]: refused, [`${BASE}/tables`]: refused });
    mount();
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }));
    await waitFor(() => expect(document.querySelectorAll('[data-state="refused"][data-code="secret_denied"]')).toHaveLength(2));
  });

  describe('on a cluster several applications share', () => {
    const SHARED: readonly Openable[] = [{ name: 'crm', owner: 'crm' }, { name: 'web_shop', owner: 'web_shop' }, { name: 'app', bootstrap: true }];
    const pick = () => screen.getByRole<HTMLSelectElement>('combobox', { name: 'Database' });
    const options = () => [...pick().options].map((o) => o.value);
    const reads = () => sent.map((r) => r.url.replace(BASE, ''));
    const denied = { status: 403, body: { code: 'not_owner', message: 'app does not own crm (crm does): not read.' } };

    it('lists the databases before Connect, a declared one first, and opens it for both reads', async () => {
      stub({ [`${BASE}/stats?db=crm`]: { body: { ...STATS, database: 'crm' } }, [`${BASE}/tables?db=crm`]: { body: { ...TABLES, database: 'crm' } } });
      mount(SHARED);
      expect(options()).toEqual(['crm', 'web_shop', 'app']);
      expect(pick().value).toBe('crm');
      expect(sent).toHaveLength(0);
      fireEvent.click(screen.getByRole('button', { name: 'Connect' }));
      await waitFor(() => expect(document.querySelector('[data-table="public.orders"]')).not.toBeNull());
      expect(reads()).toEqual(['/stats?db=crm', '/tables?db=crm']);
    });

    it('opens the one picked before Connect, and the bootstrap one without a name', async () => {
      stub({ [`${BASE}/stats`]: { body: { ...STATS, database: 'app' } }, [`${BASE}/tables`]: { body: { ...TABLES, database: 'app' } } });
      mount(SHARED);
      fireEvent.change(pick(), { target: { value: 'app' } });
      expect(sent).toHaveLength(0);
      fireEvent.click(screen.getByRole('button', { name: 'Connect' }));
      await waitFor(() => expect(document.querySelector('[data-table="public.orders"]')).not.toBeNull());
      expect(reads()).toEqual(['/stats', '/tables']);
      expect(pick().value).toBe('app');
    });

    it('keeps the choice where a database cannot be read, and opens the next', async () => {
      stub({
        [`${BASE}/stats?db=crm`]: denied, [`${BASE}/tables?db=crm`]: denied,
        [`${BASE}/stats?db=web_shop`]: { body: { ...STATS, database: 'web_shop' } }, [`${BASE}/tables?db=web_shop`]: { body: { ...TABLES, database: 'web_shop' } },
      });
      mount(SHARED);
      fireEvent.click(screen.getByRole('button', { name: 'Connect' }));
      await waitFor(() => expect(document.querySelectorAll('[data-code="not_owner"]')).toHaveLength(2));
      expect(options()).toEqual(['crm', 'web_shop', 'app']);
      fireEvent.change(pick(), { target: { value: 'web_shop' } });
      await waitFor(() => expect(document.querySelector('[data-table="public.orders"]')).not.toBeNull());
      expect(document.querySelector('[data-figure="Connections"]')).not.toBeNull();
      expect(document.querySelector('[data-code="not_owner"]')).toBeNull();
    });

    it('keeps the databases one read listed when the next one fails', async () => {
      stub({
        [`${BASE}/stats`]: { body: STATS }, [`${BASE}/tables`]: { body: { ...TABLES, databases: ['shop', 'reporting', 'stock'] } },
        [`${BASE}/stats?db=reporting`]: denied, [`${BASE}/tables?db=reporting`]: denied,
      });
      mount([{ name: 'shop', bootstrap: true }]);
      expect(screen.queryByRole('combobox', { name: 'Database' })).toBeNull();
      fireEvent.click(screen.getByRole('button', { name: 'Connect' }));
      fireEvent.change(await screen.findByRole('combobox', { name: 'Database' }), { target: { value: 'reporting' } });
      await waitFor(() => expect(document.querySelectorAll('[data-code="not_owner"]')).toHaveLength(2));
      expect(options()).toEqual(['shop', 'reporting', 'stock']);
      fireEvent.change(pick(), { target: { value: 'shop' } });
      await waitFor(() => expect(document.querySelector('[data-table="public.orders"]')).not.toBeNull());
      expect(reads().filter((u) => u === '/tables')).toHaveLength(1);
    });

    it('keeps naming the database picked when the page no longer lists it, before Connect', async () => {
      stub({ [`${BASE}/stats?db=web_shop`]: { body: { ...STATS, database: 'web_shop' } }, [`${BASE}/tables?db=web_shop`]: { body: { ...TABLES, database: 'web_shop' } } });
      const again = mount(SHARED);
      fireEvent.change(pick(), { target: { value: 'web_shop' } });
      again(SHARED.filter((d) => d.name !== 'web_shop'));
      expect(pick().value).toBe('web_shop');
      fireEvent.click(screen.getByRole('button', { name: 'Connect' }));
      await waitFor(() => expect(document.querySelector('[data-table="public.orders"]')).not.toBeNull());
      expect(reads()).toEqual(['/stats?db=web_shop', '/tables?db=web_shop']);
    });

    it('keeps naming a refused database the page no longer lists, and still offers the one left', async () => {
      stub({
        [`${BASE}/stats?db=crm`]: denied, [`${BASE}/tables?db=crm`]: denied,
        [`${BASE}/stats`]: { body: { ...STATS, database: 'app' } }, [`${BASE}/tables`]: { body: { ...TABLES, database: 'app' } },
      });
      const again = mount(SHARED);
      fireEvent.click(screen.getByRole('button', { name: 'Connect' }));
      await waitFor(() => expect(document.querySelectorAll('[data-code="not_owner"]')).toHaveLength(2));
      again([{ name: 'app', bootstrap: true }]);
      expect(pick().value).toBe('crm');
      fireEvent.change(pick(), { target: { value: 'app' } });
      await waitFor(() => expect(document.querySelector('[data-table="public.orders"]')).not.toBeNull());
      // The only one left: its name, and no menu.
      expect(screen.queryByRole('combobox', { name: 'Database' })).toBeNull();
      expect(document.querySelector('[data-database] [title="app"]')).not.toBeNull();
      expect(reads().slice(2)).toEqual(['/stats', '/tables']);
    });

    it('says a refused list of the declarations, and nothing of the kinds not served', () => {
      const kind = (k: string) => `${k}.postgresql.cnpg.io`;
      mount(SHARED, [
        { kind: kind('databaseroles'), state: 'refused', note: 'You may not list databaseroles.', complete: false },
        { kind: kind('databases'), state: 'absent', complete: false },
        { kind: kind('poolers'), state: 'refused', note: 'You may not list poolers.', complete: false },
      ]);
      expect([...document.querySelectorAll('[data-notes] li')].map((li) => li.textContent)).toEqual(['Database roles: You may not list databaseroles.']);
      expect(GRANT).toContain('databases, databaseroles,');
    });
  });
});
