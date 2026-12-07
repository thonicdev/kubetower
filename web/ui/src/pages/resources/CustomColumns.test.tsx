import { QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { Column, FieldTree, ListPage } from '../../api';
import type { Extension } from '../../extension';
import { createQueryClient } from '../../query/client';
import { ShellProvider } from '../../shell/ShellContext';
import { resetViewMemory } from '../../shell/viewMemory';
import { resetColumnMemory } from './columnMemory';
import { resetExtraColumnMemory, setExtraColumnShown } from './extraColumnMemory';
import { ResourceList } from './ResourceList';

/**
 * #232 at page altitude, against a fake console that projects `?field=` the way
 * the server does: on Deployments, hide Image, add imagePullPolicy (value), the
 * environment's count and the readiness probe's presence, and see them at once
 * and after a reload - on the desktop, where the console keeps them, and where
 * it keeps none and this browser does.
 */

const CONTAINERS = '.spec.template.spec.containers';
const PULL = `value:${CONTAINERS}[*].imagePullPolicy`;
const ENV = `count:${CONTAINERS}[*].env`;
const PROBE = `present:${CONTAINERS}[*].readinessProbe`;

/** What each fictional Deployment's fields project to. */
const CELLS: Record<string, Record<string, { text: string; tone?: 'ok' | 'warn' }>> = {
  'ledger-api': { [PULL]: { text: 'IfNotPresent' }, [ENV]: { text: '4' }, [PROBE]: { text: '✓', tone: 'ok' } },
  cart: { [PULL]: { text: 'Always' }, [ENV]: { text: '—' }, [PROBE]: { text: '—' } },
  'storefront-web': { [PULL]: { text: 'Always, IfNotPresent' }, [ENV]: { text: '7' }, [PROBE]: { text: '1/2', tone: 'warn' } },
};

const BASE: Column[] = ['Name', 'Namespace', 'Ready', 'Image', 'Age'].map((label, order) => ({
  key: `${label.toLowerCase()}-${String(order)}`,
  label,
  visible: true,
  order,
  sortable: true,
  secondary: false,
  gauged: false,
  copyable: false,
  prose: false,
  filterable: false,
  role: order === 0 ? 'name' : order === 1 ? 'namespace' : 'other',
}));

const TREE: FieldTree = {
  kind: 'deployments',
  sampled: 3,
  of: 3,
  fields: [
    {
      name: 'spec',
      path: '.spec',
      type: 'object',
      seen: 3,
      children: [
        {
          name: 'containers',
          path: CONTAINERS,
          type: 'array',
          seen: 3,
          children: [
            { name: 'imagePullPolicy', path: `${CONTAINERS}[*].imagePullPolicy`, type: 'string', seen: 3 },
            { name: 'env', path: `${CONTAINERS}[*].env`, type: 'array', seen: 2 },
            { name: 'readinessProbe', path: `${CONTAINERS}[*].readinessProbe`, type: 'object', seen: 2 },
          ],
        },
      ],
    },
  ],
};

/** The console: what the desktop keeps, and the list read it answers. */
class Console {
  fields: string[] = [];
  hidden = new Set<string>();
  labels = new Map<string, string>();
  /** Rows whose custom cells the read did not reach in time. */
  unread = new Set<string>();
  reads: string[][] = [];
  posts: { url: string; body: unknown }[] = [];

  readonly keeps: boolean;

  constructor(keeps: boolean) {
    this.keeps = keeps;
  }

  page(asked: readonly string[], extras: readonly string[] = []): ListPage {
    const age = BASE.length - 1;
    // An extension's column, placed after Ready as a drag there would.
    const placed = extras.map((key, at): Column => ({
      key,
      label: this.labels.get(key) ?? '',
      visible: !this.hidden.has(key),
      order: 3 + at,
      sortable: false,
      secondary: false,
      gauged: false,
      copyable: false,
      prose: false,
      filterable: false,
      role: 'other',
    }));
    const custom = asked.map((spec, at): Column => {
      const path = spec.slice(spec.indexOf(':') + 1);
      const key = `f:${spec}`;
      const own = path.split('.').pop()?.replace('[*]', '') ?? path;
      const label = this.labels.get(key);
      return {
        key,
        label: label ?? own,
        ...(label === undefined ? {} : { original: own }),
        visible: !this.hidden.has(key),
        order: age + at,
        sortable: false,
        secondary: false,
        gauged: false,
        copyable: false,
        prose: false,
        filterable: false,
        role: 'other',
        field: { render: spec.slice(0, spec.indexOf(':')) as 'value', path },
      };
    });
    const columns = [
      ...BASE.map((column) => ({
        ...column,
        label: this.labels.get(column.key) ?? column.label,
        ...(this.labels.has(column.key) ? { original: column.label } : {}),
        visible: !this.hidden.has(column.key),
        order: (column.order >= age ? column.order + asked.length : column.order) + (column.order >= 3 ? extras.length : 0),
      })),
      ...custom.map((column) => ({ ...column, order: column.order + extras.length })),
      ...placed,
    ];
    return {
      kind: 'deployments',
      label: 'Deployments',
      namespaced: true,
      refreshSeconds: 60,
      count: 3,
      columns,
      rows: Object.entries(CELLS).map(([name, cells]) => ({
        id: `shop/${name}`,
        name,
        namespace: 'shop',
        cells: {
          'name-0': { text: name },
          'namespace-1': { text: 'shop' },
          'ready-2': { text: '1/1' },
          'image-3': { text: `registry.example/${name}:1.0` },
          'age-4': { text: '3d' },
          ...Object.fromEntries(
            asked.map((spec) => [
              `f:${spec}`,
              this.unread.has(name)
                ? { text: '—', state: 'unreadable', reason: { code: 'timeout', message: 'not read in time' } }
                : (cells[spec] ?? { text: '—' }),
            ]),
          ),
        },
      })),
    };
  }

  serve(): void {
    vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
      const raw = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
      const at = new URL(raw, 'http://console.example');
      const json = (body: unknown, status = 200) =>
        Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }));
      if (init?.method === 'POST') {
        const body = JSON.parse(String(init.body)) as { column?: string; field?: string; label?: string; visible?: boolean };
        this.posts.push({ url: at.pathname, body });
        if (at.pathname === '/api/preferences/columns/add' && body.field !== undefined) {
          this.fields.push(body.field);
          if (body.label !== undefined && body.label !== '') this.labels.set(`f:${body.field}`, body.label);
        }
        if (at.pathname === '/api/preferences/columns/label' && body.column !== undefined) {
          if (body.label === undefined || body.label === '') this.labels.delete(body.column);
          else this.labels.set(body.column, body.label);
        }
        if (at.pathname === '/api/preferences/columns/show' && body.column !== undefined) {
          if (body.visible === true) this.hidden.delete(body.column);
          else this.hidden.add(body.column);
        }
        return Promise.resolve(new Response(null, { status: 204 }));
      }
      switch (at.pathname) {
        case '/api/capabilities':
          return json({
            mode: this.keeps ? 'desktop' : 'shared',
            localShell: false,
            podExec: true,
            nodeShell: false,
            assistant: false,
            portForward: false,
            preferences: this.keeps,
            replicated: false,
            readOnly: { writesRefused: false, detailWritesRefused: false },
          });
        case '/api/preferences':
          return json({
            rail: { barCount: 1, activeBar: 1, bars: [[]], hidden: [] },
            columns: {
              kinds: this.keeps
                ? {
                    deployments: {
                      fields: this.fields.map((spec) => ({
                        render: spec.slice(0, spec.indexOf(':')),
                        path: spec.slice(spec.indexOf(':') + 1),
                      })),
                    },
                  }
                : {},
            },
          });
        case '/api/c/prod/namespaces':
          return json({ state: 'ok', items: [{ name: 'shop' }] });
        case '/api/c/prod/fields':
          return json({ state: 'ok', data: TREE });
        case '/api/c/prod/r/deployments': {
          const asked = at.searchParams.getAll('field');
          this.reads.push(asked);
          return json({ state: 'ok', data: this.page(asked, at.searchParams.getAll('extra')) });
        }
        case '/api/c/prod/nav':
          return json({
            state: 'ok',
            data: { groups: [{ key: 'extra', label: 'Extra', items: [{ text: 'events', href: '/c/prod/x/events' }], deferred: false }] },
          });
        default:
          return json({ status: 404, title: 'Not Found', code: 'not_found' }, 404);
      }
    });
  }
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  resetViewMemory();
  resetColumnMemory();
  resetExtraColumnMemory();
  localStorage.clear();
});

/** Event Intelligence with a list column on Deployments: fictional counts. */
const EVENTS: Extension = {
  key: 'events',
  nav: { label: 'Event Intelligence', path: 'x/events' },
  routes: [],
  columns: [
    {
      key: 'warnings',
      label: 'Events',
      kinds: ['deployments'],
      cells: () =>
        Promise.resolve({
          'shop/ledger-api': { text: '3', tone: 'warn' as const },
          'shop/cart': { text: '0', tone: 'ok' as const },
        }),
    },
  ],
};

function mount(extensions: Extension[] = []): void {
  const router = createMemoryRouter([{ path: '/c/:cluster/:kind', element: <ResourceList /> }], {
    initialEntries: ['/c/prod/deployments'],
  });
  render(
    <QueryClientProvider client={createQueryClient()}>
      <ShellProvider extensions={extensions}>
        <RouterProvider router={router} />
      </ShellProvider>
    </QueryClientProvider>,
  );
}

function headings(): string[] {
  return [...document.querySelectorAll('#panel thead th')].map((th) => (th.textContent ?? '').replace(/[^\w -]/g, '').trim());
}

function cell(row: string, column: string): string {
  const index = headings().findIndex((heading) => heading.toLowerCase() === column.toLowerCase());
  const tr = [...document.querySelectorAll('#panel tbody tr')].find((one) => one.textContent?.includes(row) === true);
  return tr?.querySelectorAll('td')[index]?.textContent ?? '';
}

async function addThroughThePicker(path: string, heading: string): Promise<void> {
  fireEvent.click(await screen.findByRole('button', { name: 'Columns' }));
  fireEvent.click(screen.getByRole('button', { name: /Add column/ }));
  const picker = await waitFor(() => {
    const found = document.querySelector('[data-field-picker]');
    if (!(found instanceof HTMLElement)) throw new Error('no picker');
    return found;
  });
  fireEvent.change(within(picker).getByRole('searchbox', { name: 'Search fields' }), {
    target: { value: path.split('.').pop()?.replace('[*]', '') },
  });
  const field = await waitFor(() => {
    const found = picker.querySelector(`[data-field="${path}"]`);
    if (!(found instanceof HTMLElement)) throw new Error(`no field ${path}`);
    return found;
  });
  fireEvent.click(field);
  fireEvent.change(within(picker).getByRole('textbox', { name: 'Heading' }), { target: { value: heading } });
  // The buttons are the dialog's, under its scrolling body.
  const dialog = picker.closest('[role="dialog"]');
  if (!(dialog instanceof HTMLElement)) throw new Error('the picker is not in a dialog');
  fireEvent.click(within(dialog).getByRole('button', { name: 'Add column' }));
  fireEvent.click(within(dialog).getByRole('button', { name: 'Done' }));
}

async function theAcceptanceOnDeployments(console: Console): Promise<void> {
  console.serve();
  mount();
  await waitFor(() => {
    expect(headings()).toContain('Image');
  });

  // Hide Image.
  fireEvent.click(screen.getByRole('button', { name: 'Columns' }));
  fireEvent.click(screen.getByRole('checkbox', { name: 'Image' }));
  fireEvent.click(screen.getByRole('button', { name: 'Columns' }));

  await addThroughThePicker(`${CONTAINERS}[*].imagePullPolicy`, 'Pull policy');
  await addThroughThePicker(`${CONTAINERS}[*].env`, 'Env');
  await addThroughThePicker(`${CONTAINERS}[*].readinessProbe`, 'Readiness');

  await waitFor(() => {
    expect(headings()).toEqual(['Name', 'Namespace', 'Ready', 'Pull policy', 'Env', 'Readiness', 'Age']);
  });
  expect(cell('ledger-api', 'Pull policy')).toBe('IfNotPresent');
  expect(cell('cart', 'Env')).toBe('—');
  expect(cell('cart', 'Readiness')).toBe('—');
  expect(cell('storefront-web', 'Readiness')).toBe('1/2');
}

describe('custom columns on Deployments', () => {
  it('are drawn at once and survive a reload, where the console keeps them', async () => {
    const console = new Console(true);
    await theAcceptanceOnDeployments(console);
    expect(console.posts.map((one) => one.url)).toEqual([
      '/api/preferences/columns/show',
      '/api/preferences/columns/add',
      '/api/preferences/columns/add',
      '/api/preferences/columns/add',
    ]);
    expect(console.posts[1]?.body).toEqual({ kind: 'deployments', field: PULL, label: 'Pull policy' });

    // A reload: a fresh tree and a fresh cache. The first read already asks
    // for the three, because the list waits for the preferences.
    cleanup();
    console.reads = [];
    mount();
    await waitFor(() => {
      expect(headings()).toEqual(['Name', 'Namespace', 'Ready', 'Pull policy', 'Env', 'Readiness', 'Age']);
    });
    expect(console.reads[0]).toEqual([PULL, ENV, PROBE]);
  });

  it('are drawn at once and survive a reload, in this browser where the console keeps none', async () => {
    const console = new Console(false);
    await theAcceptanceOnDeployments(console);
    expect(console.posts).toEqual([]);

    cleanup();
    resetColumnMemory();
    console.reads = [];
    mount();
    await waitFor(() => {
      expect(headings()).toEqual(['Name', 'Namespace', 'Ready', 'Pull policy', 'Env', 'Readiness', 'Age']);
    });
    expect(console.reads[0]).toEqual([PULL, ENV, PROBE]);
  });

  it('removes a custom column from the Columns menu', async () => {
    const console = new Console(false);
    console.serve();
    mount();
    await waitFor(() => {
      expect(headings()).toContain('Image');
    });
    await addThroughThePicker(`${CONTAINERS}[*].env`, 'Env');
    await waitFor(() => {
      expect(headings()).toContain('Env');
    });
    fireEvent.click(screen.getByRole('button', { name: 'Columns' }));
    fireEvent.click(screen.getByRole('button', { name: 'Remove Env' }));
    await waitFor(() => {
      expect(headings()).not.toContain('Env');
    });
    const kept = JSON.parse(localStorage.getItem('kubetower.columns') ?? '{}') as { kinds?: Record<string, unknown> };
    expect(kept.kinds?.deployments).toBeUndefined();
  });
});

describe('an unread custom cell on Deployments', () => {
  function td(row: string, column: string): HTMLElement {
    const index = headings().findIndex((heading) => heading.toLowerCase() === column.toLowerCase());
    const tr = [...document.querySelectorAll('#panel tbody tr')].find((one) => one.textContent?.includes(row) === true);
    const found = tr?.querySelectorAll('td')[index];
    if (!(found instanceof HTMLElement)) throw new Error(`no cell ${row} / ${column}`);
    return found;
  }

  it('is drawn apart from an absent field, and the list says it is partial', async () => {
    const console = new Console(true);
    console.fields = [ENV];
    console.unread.add('storefront-web');
    console.serve();
    mount();
    await waitFor(() => {
      expect(headings()).toContain('env');
    });

    // Absent: the em dash, no state.
    const absent = td('cart', 'env');
    expect(absent.textContent).toBe('—');
    expect(absent.querySelector('[data-cell-state]')).toBeNull();

    // Unread: a marker of its own, never the em dash, the reason on hover.
    const unread = td('storefront-web', 'env');
    const marker = unread.querySelector('[data-unread]');
    expect(marker?.getAttribute('title')).toBe('not read in time');
    expect(marker?.querySelector('use')?.getAttribute('href')).toBe('#i-hourglass');
    expect(unread.textContent).not.toContain('—');

    const partial = document.querySelector('[data-note="unread"]');
    expect(partial?.getAttribute('title')).toBe('1 / 3: not read in time');
  });

  it('says nothing partial when the only unread column is hidden', async () => {
    const console = new Console(true);
    console.fields = [ENV];
    console.unread.add('storefront-web');
    console.hidden.add(`f:${ENV}`);
    console.serve();
    mount();
    await waitFor(() => {
      expect(headings()).toContain('Image');
    });
    expect(headings()).not.toContain('env');
    expect(document.querySelector('[data-unread]')).toBeNull();
    expect(document.querySelector('[data-note="unread"]')).toBeNull();
  });

  it('says nothing partial when the only unread column is hidden in this browser, under the server profile', async () => {
    // The console keeps no arrangement: the field and its hiding are in this
    // browser's memory, so the server still reads it and sends it visible.
    const console = new Console(false);
    console.unread.add('storefront-web');
    console.serve();
    mount();
    await waitFor(() => {
      expect(headings()).toContain('Image');
    });
    await addThroughThePicker(`${CONTAINERS}[*].env`, 'Env');
    await waitFor(() => {
      expect(document.querySelector('[data-note="unread"]')).not.toBeNull();
    });
    fireEvent.click(screen.getByRole('button', { name: 'Columns' }));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Env' }));
    await waitFor(() => {
      expect(headings()).not.toContain('Env');
    });
    expect(console.reads.at(-1)).toEqual([ENV]);
    expect(document.querySelector('[data-unread]')).toBeNull();
    expect(document.querySelector('[data-note="unread"]')).toBeNull();
  });

  it('says nothing partial over a list read whole', async () => {
    const console = new Console(true);
    console.fields = [ENV];
    console.serve();
    mount();
    await waitFor(() => {
      expect(headings()).toContain('env');
    });
    expect(document.querySelector('[data-note="unread"]')).toBeNull();
    expect(document.querySelector('[data-unread]')).toBeNull();
  });
});

describe('an extension’s column on Deployments', () => {
  it('is placed, listed under Extra and renamed like the others', async () => {
    setExtraColumnShown('events', 'warnings', true);
    const console = new Console(true);
    console.serve();
    mount([EVENTS]);
    await waitFor(() => {
      expect(headings()).toEqual(['Name', 'Namespace', 'Ready', 'Events', 'Image', 'Age']);
    });
    expect(cell('ledger-api', 'Events')).toBe('3');

    fireEvent.click(screen.getByRole('button', { name: 'Columns' }));
    const group = document.querySelector('[data-extra-columns]') as HTMLElement;
    expect(within(group).getByText('Event Intelligence')).toBeTruthy();
    fireEvent.click(within(group).getByRole('button', { name: 'Rename Events' }));
    const field = within(group).getByRole('textbox', { name: 'Rename Events' });
    fireEvent.change(field, { target: { value: 'Warnings' } });
    fireEvent.keyDown(field, { key: 'Enter' });
    await waitFor(() => {
      expect(console.posts.at(-1)).toEqual({
        url: '/api/preferences/columns/label',
        body: { kind: 'deployments', column: 'x.events.warnings', label: 'Warnings' },
      });
    });
    await waitFor(() => {
      expect(headings()).toContain('Warnings');
    });
    const back = await within(document.querySelector('[data-extra-columns]') as HTMLElement).findByRole('button', {
      name: 'Back to Events',
    });
    fireEvent.click(back);
    await waitFor(() => {
      expect(console.posts.at(-1)?.body).toEqual({ kind: 'deployments', column: 'x.events.warnings', label: '' });
    });
    await waitFor(() => {
      expect(headings()).toContain('Events');
    });

    // Hidden from the menu like any other column.
    fireEvent.click(within(document.querySelector('[data-extra-columns]') as HTMLElement).getByRole('checkbox', { name: 'Events' }));
    await waitFor(() => {
      expect(headings()).not.toContain('Events');
    });
  });
});
