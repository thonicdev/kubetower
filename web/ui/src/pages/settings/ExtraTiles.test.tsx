import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { useExtensions, type ExtensionInfo } from '../../api';
import type { Extension } from '../../extension';
import { KeyboardStack } from '../../keyboard/KeyboardStack';
import { resetKeyboardStack } from '../../keyboard/stack';
import { createQueryClient } from '../../query/client';
import { ShellProvider } from '../../shell/ShellContext';
import { extraColumnShown } from '../resources/extraColumnMemory';
import { ExtraTab } from './ExtraTab';

afterEach(() => {
  vi.unstubAllGlobals();
  resetKeyboardStack();
});

const row = (key: string, label: string, over: Partial<ExtensionInfo> = {}): ExtensionInfo => ({
  key,
  label,
  enabled: false,
  pinned: false,
  writable: true,
  settings: [],
  ...over,
});

const items: ExtensionInfo[] = [
  // Keys sort one way, labels another; one label starts in lower case.
  row('a', 'Zeta'),
  row('b', 'beta'),
  row('kubecron', 'KubeCron', {
    enabled: true,
    settings: [{ key: 'checks', label: 'Run the checks', value: true, default: true, kind: 'bool', perCluster: false }],
  }),
  row('c', 'Alpha'),
];

function draw(list: readonly ExtensionInfo[] = items) {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter>
        <KeyboardStack>
          <ExtraTab cluster="prod" clusters={[]} items={list} />
        </KeyboardStack>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}
const tile = (key: string): HTMLElement => document.querySelector<HTMLElement>(`[data-extra="${key}"]`) as HTMLElement;

const edit = (key: string): HTMLElement => tile(key).querySelector('[data-extra-edit]') as HTMLElement;
const about = (key: string): HTMLElement => tile(key).querySelector('[data-extra-about]') as HTMLElement;
const modal = (): HTMLElement => document.querySelector('[role="dialog"]') as HTMLElement;

describe('the cards stay low', () => {
  it('draws the emblem, the name, the state, the star, Edit and the switch, and nothing else', () => {
    draw();
    const cron = tile('kubecron');
    expect(cron.textContent).toContain('KubeCron');
    expect(cron.querySelector('[data-extra-state]')?.textContent).toBe('On');
    expect(tile('a').querySelector('[data-extra-state]')?.textContent).toBe('Off');
    expect(cron.querySelector('[role="switch"]')?.getAttribute('aria-checked')).toBe('true');
    expect(edit('kubecron').getAttribute('aria-label')).toBe('Edit KubeCron');
    expect(edit('kubecron').querySelector('svg')).not.toBeNull();
    expect([...cron.querySelectorAll('button')]).toEqual([about('kubecron'), cron.querySelector('[data-extra-favourite]'), edit('kubecron'), cron.querySelector('[role="switch"]')]);
    expect(cron.querySelector('[data-extra-setting]')).toBeNull();
    expect(cron.querySelector('[aria-expanded]')).toBeNull();
  });

  it('opens the window of the extra whose Edit was pressed, and leaves the grid as it was', () => {
    draw();
    const before = [...document.querySelectorAll('[data-extra]')].map((one) => one.outerHTML);
    fireEvent.click(edit('kubecron'));
    expect(modal().querySelector('h2')?.textContent).toBe('KubeCron');
    expect(modal().querySelector('[data-extra-setting="checks"]')).not.toBeNull();
    expect([...document.querySelectorAll('[data-extra]')].map((one) => one.outerHTML)).toEqual(before);
    expect(document.querySelectorAll('[data-extra-modal]')).toHaveLength(1);
    // Edit holds no About: About is on the card.
    expect(modal().querySelector('[data-extra-about]')).toBeNull();
  });

  it('opens About from the name, a button of its own described by the summary', () => {
    draw([row('kubecron', 'KubeCron', { summary: 'Whether each CronJob runs when it should' }), row('c', 'Alpha')]);
    const name = screen.getByRole('button', { name: 'KubeCron' });
    expect(name).toBe(about('kubecron'));
    expect(name.closest('h3')).not.toBeNull();
    expect(name.getAttribute('aria-haspopup')).toBe('dialog');
    expect(name.title).toBe('Whether each CronJob runs when it should');
    expect(document.getElementById(name.getAttribute('aria-describedby') ?? '')?.textContent).toBe(name.title);
    // No summary, no description that leads nowhere.
    expect(about('c').hasAttribute('aria-describedby')).toBe(false);
    fireEvent.click(name);
    expect(modal().querySelector('[data-extra-preview-description]')?.textContent).toBe('Whether each CronJob runs when it should');
    // Said once.
    expect(modal().querySelector('[data-extra-preview-summary]')).toBeNull();
  });

  it('says On or Off beside another state where it draws no switch', () => {
    const unavailable = { code: 'not_served', reason: 'kafka.strimzi.io is not served' } as NonNullable<ExtensionInfo['unavailable']>;
    draw([row('a', 'Zeta', { enabled: true, writable: false, unavailable }), row('b', 'beta', { enabled: true, unavailable })]);
    expect(tile('a').querySelector('[role="switch"]')).toBeNull();
    expect(tile('a').querySelector('[data-extra-state]')?.textContent).toBe('On');
    expect(tile('b').querySelector('[role="switch"]')).not.toBeNull();
    expect(tile('b').querySelector('[data-extra-state]')).toBeNull();
  });

  it("says the summary in About too, over the extra's own words", () => {
    const own = { key: 'c', nav: { label: 'Alpha', path: 'x/c' }, routes: [], about: { description: 'Longer words.', reads: [], permissions: [], requires: [] } } as Extension;
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <ShellProvider extensions={[own]}>
            <ExtraTab cluster="prod" clusters={[]} items={[row('c', 'Alpha', { summary: 'Short words' })]} />
          </ShellProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );
    fireEvent.click(about('c'));
    expect(modal().querySelector('[data-extra-preview-summary]')?.textContent).toBe('Short words');
    expect(modal().querySelector('[data-extra-preview-description]')?.textContent).toBe('Longer words.');
  });

  it('opens About from the card, with Close as its only button beside the star of a phone', () => {
    draw();
    fireEvent.click(about('c'));
    expect(modal().querySelector('h2')?.textContent).toBe('Alpha');
    expect(modal().querySelector('[data-extra-preview="c"]')).not.toBeNull();
    expect([...modal().querySelectorAll('button:not([data-extra-favourite])')].map((one) => one.textContent)).toEqual(['Close']);
  });

  it("draws the extra's own glyph in About where it names one", () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <ShellProvider extensions={[{ key: 'kubecron', icon: 'clock', nav: { label: 'KubeCron', path: 'x/kubecron' }, routes: [] }]}>
            <ExtraTab cluster="prod" clusters={[]} items={items} />
          </ShellProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );
    fireEvent.click(about('kubecron'));
    expect(modal().querySelector('[data-extra-icon] use')?.getAttribute('href')).toBe('#i-clock');
    fireEvent.click(modal().querySelector('[data-extra-preview-close]') as HTMLElement);
    fireEvent.click(about('a'));
    expect(modal().querySelector('[data-extra-icon] use')?.getAttribute('href')).toBe('#i-extra');
  });

  it("draws the extra's own emblem where it says one, and the one made from its key where it does not", () => {
    const drawing = (key: string) => tile(key).querySelector('[data-emblem-name]')?.getAttribute('data-emblem-name');
    draw();
    expect(drawing('kubecron')).toBe('made');
    cleanup();
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <ShellProvider extensions={[{ key: 'kubecron', emblem: 'calendar', nav: { label: 'KubeCron', path: 'x/kubecron' }, routes: [] }]}>
            <ExtraTab cluster="prod" clusters={[]} items={items} />
          </ShellProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );
    expect(drawing('kubecron')).toBe('calendar');
    expect(drawing('a')).toBe('made');
  });

  it('turns an extra on from the tile, without opening anything', async () => {
    const sent: string[] = [];
    vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === 'PUT') sent.push(String(typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url));
      return Promise.resolve(new Response(null, { status: 204 }));
    });
    draw();
    fireEvent.click(tile('c').querySelector('[role="switch"]') as Element);
    await waitFor(() => {
      expect(sent).toEqual(['/api/c/prod/extensions/c']);
    });
    expect(document.querySelector('[role="dialog"]')).toBeNull();
  });
});

describe('one press that turns on more than one extra', () => {
  it('draws every tile the listing read again says is on, with no reload', async () => {
    // The console took the choices of a file it can read again: the press on
    // `c` answers for `a` too.
    let pressed = false;
    vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url);
      if (init?.method === 'PUT') {
        pressed = true;
        return Promise.resolve(new Response(null, { status: 204 }));
      }
      const rows = path.endsWith('/extensions')
        ? items.map((one) => (pressed && (one.key === 'a' || one.key === 'c') ? { ...one, enabled: true } : one))
        : [];
      return Promise.resolve(
        new Response(JSON.stringify({ state: 'ok', items: rows, truncated: false }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      );
    });
    function Listed() {
      const listing = useExtensions('prod').data;
      return listing?.state === 'ok' ? <ExtraTab cluster="prod" clusters={[]} items={listing.items} /> : null;
    }
    render(
      <QueryClientProvider client={createQueryClient()}>
        <MemoryRouter>
          <KeyboardStack>
            <Listed />
          </KeyboardStack>
        </MemoryRouter>
      </QueryClientProvider>,
    );
    const on = (): string[] =>
      [...document.querySelectorAll('[data-extra][data-on="true"]')].map((one) => one.getAttribute('data-extra') ?? '').sort();
    await waitFor(() => {
      expect(on()).toEqual(['kubecron']);
    });

    fireEvent.click(tile('c').querySelector('[role="switch"]') as Element);
    await waitFor(() => {
      expect(on()).toEqual(['a', 'c', 'kubecron']);
    });
    expect(tile('a').querySelector('[role="switch"]')?.getAttribute('aria-checked')).toBe('true');
    expect(tile('a').querySelector('[data-extra-state]')?.textContent).toBe('On');
  });
});

describe("an extra's settings window", () => {
  type Sent = { path: string; body: unknown };
  const stubWrites = (status = 204, detail = ''): Sent[] => {
    const sent: Sent[] = [];
    vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url);
      if ((init?.method ?? 'GET') === 'PUT') {
        sent.push({ path, body: JSON.parse(String(init?.body ?? 'null')) });
        if (status !== 204) {
          const problem = { type: 'about:blank', title: 'Refused', status, detail, code: 'invalid' };
          return Promise.resolve(new Response(JSON.stringify(problem), { status, headers: { 'Content-Type': 'application/problem+json' } }));
        }
        return Promise.resolve(new Response(null, { status: 204 }));
      }
      return Promise.resolve(new Response('{}', { status: 200, headers: { 'Content-Type': 'application/json' } }));
    });
    return sent;
  };
  const text = { key: 'argocd-url', label: 'Argo CD URL', kind: 'text', perCluster: false, value: false, default: false, text: 'https://a.example', placeholder: 'https://argocd' } satisfies ExtensionInfo['settings'][number];
  const choice = {
    key: 'tool', label: 'Tool', kind: 'choice', perCluster: false, value: false, default: false, text: 'argocd', placeholder: 'Auto-detect',
    options: [{ value: 'auto', label: 'Auto-detect' }, { value: 'argocd', label: 'Argo CD' }],
  } satisfies ExtensionInfo['settings'][number];
  const delivery = row('argocd', 'Delivery Center', { enabled: true, settings: [choice, text, { key: 'checks', label: 'Run the checks', value: true, default: true, kind: 'bool', perCluster: false }] });
  const save = (): HTMLButtonElement => modal().querySelector('button[type="submit"]') as HTMLButtonElement;
  const url = (): HTMLInputElement => modal().querySelector('[data-extra-setting="argocd-url"] input') as HTMLInputElement;

  it('draws the switch, the tool choice, the URL and the checkbox, and writes nothing until Save', async () => {
    const sent = stubWrites();
    draw([delivery]);
    fireEvent.click(edit('argocd'));
    expect(modal().querySelector<HTMLSelectElement>('[data-extra-setting="tool"] select')?.value).toBe('argocd');
    expect(url().value).toBe('https://a.example');
    expect(modal().querySelector('[role="switch"]')?.getAttribute('aria-checked')).toBe('true');
    fireEvent.change(url(), { target: { value: ' https://b.example ' } });
    fireEvent.click(modal().querySelector('[data-extra-setting="checks"] input') as Element);
    fireEvent.click(modal().querySelector('[role="switch"]') as Element);
    expect(sent).toEqual([]);

    fireEvent.click(save());
    await waitFor(() => {
      expect(document.querySelector('[role="dialog"]')).toBeNull();
    });
    expect(sent).toEqual([
      { path: '/api/c/prod/extensions/argocd/settings/checks', body: { value: false } },
      { path: '/api/c/prod/extensions/argocd/settings/argocd-url', body: { text: 'https://b.example' } },
      { path: '/api/c/prod/extensions/argocd', body: { enabled: false } },
    ]);
  });

  it('turns an extra on from the window', async () => {
    const sent = stubWrites();
    draw([row('c', 'Alpha')]);
    fireEvent.click(edit('c'));
    fireEvent.click(modal().querySelector('[role="switch"]') as Element);
    fireEvent.click(save());
    await waitFor(() => {
      expect(sent).toEqual([{ path: '/api/c/prod/extensions/c', body: { enabled: true } }]);
    });
  });

  it('keeps the focus on Save while it saves, and saves once', async () => {
    const sent: string[] = [];
    vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
      if ((init?.method ?? 'GET') === 'PUT') {
        sent.push(String(typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url));
        return new Promise<Response>(() => undefined);
      }
      return Promise.resolve(new Response('{}', { status: 200, headers: { 'Content-Type': 'application/json' } }));
    });
    draw([delivery]);
    fireEvent.click(edit('argocd'));
    fireEvent.change(url(), { target: { value: 'https://b.example' } });
    save().focus();
    fireEvent.click(save());
    await waitFor(() => {
      expect(save().getAttribute('aria-disabled')).toBe('true');
    });
    expect(save().disabled).toBe(false);
    expect(document.activeElement).toBe(save());
    expect(url().disabled).toBe(false);
    expect(url().readOnly).toBe(true);
    const toggle = modal().querySelector<HTMLButtonElement>('[role="switch"]');
    expect(toggle?.disabled).toBe(false);
    expect(toggle?.getAttribute('aria-disabled')).toBe('true');
    fireEvent.click(save());
    expect(sent).toHaveLength(1);
  });

  it("keeps the window open with the console's refusal on a 400", async () => {
    stubWrites(400, '"x" is not an http(s) URL');
    draw([delivery]);
    fireEvent.click(edit('argocd'));
    fireEvent.change(url(), { target: { value: 'x' } });
    fireEvent.click(save());
    await waitFor(() => {
      expect(modal().querySelector('[role="alert"]')?.textContent).toContain('is not an http(s) URL');
    });
    expect(url().value).toBe('x');
    expect(save().disabled).toBe(false);
  });

  it('discards on Cancel, on Escape and on a click on the backdrop', async () => {
    const sent = stubWrites();
    draw([delivery]);
    const closers: [string, () => void][] = [
      ['Cancel', () => fireEvent.click([...modal().querySelectorAll('button')].find((b) => b.textContent === 'Cancel') as Element)],
      ['Escape', () => fireEvent.keyDown(window, { key: 'Escape' })],
      ['backdrop', () => {
        const veil = modal().parentElement as HTMLElement;
        fireEvent.mouseDown(veil);
        fireEvent.click(veil);
      }],
    ];
    for (const [, close] of closers) {
      fireEvent.click(edit('argocd'));
      fireEvent.change(url(), { target: { value: 'https://changed.example' } });
      close();
      await waitFor(() => {
        expect(document.querySelector('[role="dialog"]')).toBeNull();
      });
      fireEvent.click(edit('argocd'));
      expect(url().value).toBe('https://a.example');
      close();
      await waitFor(() => {
        expect(document.querySelector('[role="dialog"]')).toBeNull();
      });
    }
    expect(sent).toEqual([]);
  });

  it('keeps Tab inside, and gives the focus back to the Edit button on close', async () => {
    draw([delivery]);
    edit('argocd').focus();
    fireEvent.click(edit('argocd'));
    const stops = [...modal().querySelectorAll<HTMLElement>('button:not([disabled]), input:not([disabled]), select:not([disabled]), a[href]')];
    const last = stops[stops.length - 1] as HTMLElement;
    const first = stops[0] as HTMLElement;
    last.focus();
    fireEvent.keyDown(last, { key: 'Tab' });
    expect(document.activeElement).toBe(first);
    first.focus();
    fireEvent.keyDown(first, { key: 'Tab', shiftKey: true });
    expect(document.activeElement).toBe(last);

    fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => {
      expect(document.querySelector('[role="dialog"]')).toBeNull();
    });
    expect(document.activeElement).toBe(edit('argocd'));
  });

  it('is the whole screen below 640 px, a box above', () => {
    draw([delivery]);
    fireEvent.click(edit('argocd'));
    expect(modal().className).toContain('max-sm:h-full');
    expect(modal().parentElement?.className).toContain('max-sm:p-0');
  });

  it('draws a pinned line at its variable, with nothing to type in', () => {
    draw([row('argocd', 'Delivery Center', { enabled: true, settings: [{ ...text, pinned: true, env: 'KT_ARGOCD_URL' }] })]);
    fireEvent.click(edit('argocd'));
    expect(modal().querySelector('[data-extra-setting="argocd-url"]')?.textContent).toContain('KT_ARGOCD_URL');
    expect(modal().querySelector('[data-extra-setting="argocd-url"] input')).toBeNull();
  });
});

describe("an extra's status in its window", () => {
  it('draws one line in its place when it fails to render, and keeps the window (#223)', () => {
    const silence = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const Broken = (): never => {
      throw new Error('the status broke');
    };
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <KeyboardStack>
            <ShellProvider extensions={[{ key: 'kubecron', nav: { label: 'KubeCron', path: 'x/kubecron' }, routes: [], SettingsStatus: Broken }]}>
              <ExtraTab cluster="prod" clusters={[]} items={items} />
            </ShellProvider>
          </KeyboardStack>
        </MemoryRouter>
      </QueryClientProvider>,
    );
    fireEvent.click(edit('kubecron'));
    const line = modal().querySelector('[role="alert"]');
    expect(line?.textContent).toBe('Its status failed to render.');
    expect(line?.getAttribute('title')).toBe('the status broke');
    expect(modal().querySelector('h2')?.textContent).toBe('KubeCron');
    expect(modal().querySelector('[data-extra-setting="checks"]')).not.toBeNull();
    silence.mockRestore();
  });
});

describe("an extra's tool badges", () => {
  const withBadges = (badges?: string[]): Extension[] => [
    {
      key: 'kubecron',
      nav: { label: 'KubeCron', path: 'x/kubecron' },
      routes: [],
      about: { description: 'd', reads: [], permissions: [], requires: [], ...(badges === undefined ? {} : { badges }) },
    } as Extension,
  ];
  const mount = (shipped: Extension[]) =>
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <ShellProvider extensions={shipped}>
            <ExtraTab cluster="prod" clusters={[]} items={[row('kubecron', 'KubeCron', { enabled: true })]} />
          </ShellProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );

  it('draws them in About and in its window, not on the card', () => {
    mount(withBadges(['Cilium', 'Calico']));
    expect(tile('kubecron').textContent).not.toContain('Cilium');
    fireEvent.click(about('kubecron'));
    expect(modal().querySelector('[data-extra-about-badges]')?.textContent).toBe('CiliumCalico');
    fireEvent.click(modal().querySelector('[data-extra-preview-close]') as HTMLElement);
    fireEvent.click(edit('kubecron'));
    expect(modal().querySelector('[data-extra-about-badges]')?.textContent).toBe('CiliumCalico');
  });

  it('draws nothing without them', () => {
    mount(withBadges());
    expect(document.querySelector('[data-extra-about-badges]')).toBeNull();
    fireEvent.click(edit('kubecron'));
    expect(document.querySelector('[data-extra-about-badges]')).toBeNull();
  });
});

describe('the columns an extra adds to the lists', () => {
  const cells = (): Promise<Record<string, never>> => Promise.resolve({});
  const shipped: Extension[] = [
    {
      key: 'kubecron',
      nav: { label: 'KubeCron', path: 'x/kubecron' },
      routes: [],
      columns: [
        { key: 'next', label: 'Next run', kinds: ['cronjobs'], cells },
        // Gated by a setting of its own: that setting decides it, not this box.
        { key: 'own', label: 'Own', kinds: ['*'], cells, setting: 'list-column' },
      ],
    },
  ];

  it('offers one Show the column box per column in the window, kept in the browser once saved', async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <ShellProvider extensions={shipped}>
            <ExtraTab cluster="prod" clusters={[]} items={[row('kubecron', 'KubeCron', { enabled: true })]} />
          </ShellProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );
    fireEvent.click(edit('kubecron'));
    const boxes = modal().querySelectorAll<HTMLInputElement>('[data-extra-column] input');
    expect(boxes).toHaveLength(1);
    expect(modal().querySelector('[data-extra-column]')?.textContent).toBe('Show the columnNext run');
    expect(boxes[0]?.checked).toBe(false);

    fireEvent.click(boxes[0] as Element);
    expect(extraColumnShown('kubecron', 'next')).toBe(false);
    fireEvent.click(modal().querySelector('button[type="submit"]') as Element);
    await waitFor(() => {
      expect(document.querySelector('[role="dialog"]')).toBeNull();
    });
    expect(extraColumnShown('kubecron', 'next')).toBe(true);
    expect(localStorage.getItem('kubetower.extracolumns')).toBe('{"kubecron/next":true}');

    // A page link, since the extra is on and has a page.
    fireEvent.click(edit('kubecron'));
    expect(modal().querySelector<HTMLInputElement>('[data-extra-column] input')?.checked).toBe(true);
    expect(modal().querySelector('[data-extra-page]')?.getAttribute('href')).toBe('/c/prod/x/kubecron');
    fireEvent.click(modal().querySelector('[data-extra-column] input') as Element);
    fireEvent.click(modal().querySelector('button[type="submit"]') as Element);
    await waitFor(() => {
      expect(localStorage.getItem('kubetower.extracolumns')).toBeNull();
    });
  });
});

describe('an extra whose component the cluster does not run', () => {
  const suggestions = (list: unknown[]) =>
    vi.stubGlobal('fetch', (input: RequestInfo | URL) => {
      const path = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
      const body = path.endsWith('/suggestions') ? { state: 'ok', items: list } : {};
      return Promise.resolve(new Response(JSON.stringify(body), { status: 200, headers: { 'content-type': 'application/json' } }));
    });
  const order = (): string[] =>
    [...document.querySelectorAll<HTMLElement>('[data-extra]')].map((one) => one.dataset['extra'] ?? '');

  it('stays listed grayed with a short state, switchable, after the others', async () => {
    suggestions([{ key: 'b', label: 'beta', evidence: 'cert-manager absent', absent: true }]);
    draw();
    await waitFor(() => {
      expect(tile('b').getAttribute('data-extra-absent')).toBe('cert-manager absent');
    });
    expect(tile('b').textContent).toContain('cert-manager absent');
    expect(tile('b').className).toContain('opacity-70');
    const toggle = tile('b').querySelector<HTMLButtonElement>('[role="switch"]');
    expect(toggle?.disabled).toBe(false);
    // Alphabetical, the absent one last: beta would have been second.
    expect(order()).toEqual(['c', 'kubecron', 'a', 'b']);
    expect(tile('c').getAttribute('data-extra-absent')).toBeNull();
    // The tile may cut it; About holds it whole.
    fireEvent.click(tile('b').querySelector('[data-extra-about]') as HTMLElement);
    expect(document.querySelector('[data-extra-preview-absent]')?.textContent).toBe('cert-manager absent');
  });

  it('is not claimed when the detection found something, or could not answer', async () => {
    suggestions([{ key: 'b', label: 'beta', evidence: 'cert-manager is installed' }]);
    draw();
    await waitFor(() => {
      expect(order()).toEqual(['c', 'b', 'kubecron', 'a']);
    });
    expect(document.querySelector('[data-extra-absent]')).toBeNull();
  });
});

describe('the sentence of a suggested extra', () => {
  const answer = (status: number, body: unknown) =>
    vi.stubGlobal('fetch', (input: RequestInfo | URL) => {
      const path = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
      const ok = path.endsWith('/suggestions');
      return Promise.resolve(
        new Response(JSON.stringify(ok ? body : {}), {
          status: ok ? status : 200,
          headers: { 'content-type': ok && status !== 200 ? 'application/problem+json' : 'application/json' },
        }),
      );
    });

  it('is a badge on the card of an off extra only, the banner sentence in its tooltip', async () => {
    answer(200, {
      state: 'ok',
      items: [
        { key: 'b', label: 'beta', evidence: '2 Redis Services in 1 namespace' },
        { key: 'kubecron', label: 'KubeCron', evidence: '3 CronJobs' },
      ],
    });
    draw();
    await waitFor(() => {
      expect(tile('b').querySelector('[data-extra-suggested]')?.getAttribute('data-extra-suggested')).toBe(
        '2 Redis Services in 1 namespace on this cluster.',
      );
    });
    expect(tile('b').querySelector('[data-extra-suggested]')?.getAttribute('title')).toBe(
      '2 Redis Services in 1 namespace on this cluster.',
    );
    expect(tile('b').querySelector('[data-extra-suggested]')?.textContent).toBe('Suggested');
    expect(tile('kubecron').querySelector('[data-extra-suggested]')).toBeNull();
    expect(tile('c').querySelector('[data-extra-suggested]')).toBeNull();
  });

  it('puts a suggested card first, with an accent the others do not carry (#62)', async () => {
    answer(200, {
      state: 'ok',
      items: [
        { key: 'b', label: 'beta', evidence: '2 Redis Services in 1 namespace' },
        // On already: never suggested, never accented.
        { key: 'kubecron', label: 'KubeCron', evidence: '3 CronJobs' },
      ],
    });
    draw();
    await waitFor(() => {
      expect(tile('b').hasAttribute('data-extra-suggested-card')).toBe(true);
    });
    const order = [...document.querySelectorAll('[data-extra]')].map((one) => one.getAttribute('data-extra'));
    expect(order).toEqual(['b', 'c', 'kubecron', 'a']);
    expect(tile('b').className).toContain('border-accent');
    for (const key of ['a', 'c', 'kubecron']) {
      expect(tile(key).hasAttribute('data-extra-suggested-card')).toBe(false);
      expect(tile(key).className).not.toContain('border-accent');
    }
  });

  it('is not drawn when the suggestions could not be read', async () => {
    answer(500, { status: 500, title: 'Internal Server Error', code: 'internal', detail: 'boom' });
    draw();
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(document.querySelector('[data-extra-suggested]')).toBeNull();
    expect(document.body.textContent).not.toContain('boom');
  });
});

describe('the order of the cards while the page is open (#62)', () => {
  const answer = () =>
    vi.stubGlobal('fetch', (input: RequestInfo | URL) => {
      const path = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
      const body = path.endsWith('/suggestions')
        ? { state: 'ok', items: [{ key: 'b', label: 'beta', evidence: '2 Redis Services in 1 namespace' }] }
        : {};
      return Promise.resolve(new Response(JSON.stringify(body), { status: 200, headers: { 'content-type': 'application/json' } }));
    });
  const tree = (list: readonly ExtensionInfo[], cluster = 'prod', client = new QueryClient()) => (
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <KeyboardStack>
          <ExtraTab cluster={cluster} clusters={[]} items={list} />
        </KeyboardStack>
      </MemoryRouter>
    </QueryClientProvider>
  );
  const order = () => [...document.querySelectorAll('[data-extra]')].map((one) => one.getAttribute('data-extra'));

  it('holds: turning the suggested extra on does not move a card under the pointer', async () => {
    answer();
    const client = new QueryClient();
    const view = render(tree(items, 'prod', client));
    await waitFor(() => {
      expect(order()).toEqual(['b', 'c', 'kubecron', 'a']);
    });
    // The listing read again after the switch: b is on, so no longer suggested.
    const after = items.map((one) => (one.key === 'b' ? { ...one, enabled: true } : one));
    view.rerender(tree(after, 'prod', client));
    await waitFor(() => {
      expect(tile('b').getAttribute('data-on')).toBe('true');
    });
    expect(order()).toEqual(['b', 'c', 'kubecron', 'a']);
  });

  it('is taken again for another cluster', async () => {
    answer();
    const client = new QueryClient();
    const view = render(tree(items, 'prod', client));
    await waitFor(() => {
      expect(order()).toEqual(['b', 'c', 'kubecron', 'a']);
    });
    // On staging the same extra is on, so nothing is suggested.
    const staging = items.map((one) => (one.key === 'b' ? { ...one, enabled: true } : one));
    view.rerender(tree(staging, 'staging', client));
    await waitFor(() => {
      expect(order()).toEqual(['c', 'b', 'kubecron', 'a']);
    });
  });
});

describe('a card across writes and clusters (#155)', () => {
  const tree = (list: readonly ExtensionInfo[], cluster = 'prod', client = new QueryClient(), extensions: Extension[] = []) => (
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <ShellProvider extensions={extensions}>
          <KeyboardStack>
            <ExtraTab cluster={cluster} clusters={[]} items={list} />
          </KeyboardStack>
        </ShellProvider>
      </MemoryRouter>
    </QueryClientProvider>
  );
  const path = (input: RequestInfo | URL) => (typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url);
  const json = (status: number, body: unknown, problem = false) =>
    Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'content-type': problem ? 'application/problem+json' : 'application/json' } }));
  const order = () => [...document.querySelectorAll('[data-extra]')].map((one) => one.getAttribute('data-extra'));

  it('keeps the focus on a pressed switch while its write is pending, and says its new state once it lands', async () => {
    let land: () => void = () => undefined;
    vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === 'PUT') return new Promise<Response>((resolve) => (land = () => resolve(new Response(null, { status: 204 }))));
      return json(200, path(input).endsWith('/suggestions') ? { state: 'ok', items: [] } : {});
    });
    const client = new QueryClient();
    const view = render(tree(items, 'prod', client));
    const button = () => tile('c').querySelector<HTMLButtonElement>('[role="switch"]') as HTMLButtonElement;
    button().focus();
    fireEvent.click(button());
    await waitFor(() => expect(button().getAttribute('aria-disabled')).toBe('true'));
    expect(button().disabled).toBe(false);
    expect(document.activeElement).toBe(button());
    land();
    // The listing read again has it on.
    view.rerender(tree(items.map((one) => (one.key === 'c' ? { ...one, enabled: true } : one)), 'prod', client));
    await waitFor(() => expect(tile('c').querySelector('[data-extra-switch-said]')?.textContent).toBe('Alpha: on'));
    expect(button().hasAttribute('aria-disabled')).toBe(false);
    expect(document.activeElement).toBe(button());
  });

  it("does not carry one cluster's refusal to another's card", async () => {
    vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === 'PUT') return json(403, { status: 403, title: 'Forbidden', code: 'forbidden', detail: 'You may not change prod' }, true);
      return json(200, path(input).endsWith('/suggestions') ? { state: 'ok', items: [] } : {});
    });
    const client = new QueryClient();
    const view = render(tree(items, 'prod', client));
    fireEvent.click(tile('c').querySelector('[role="switch"]') as Element);
    await waitFor(() => expect(tile('c').querySelector('[data-extra-failure]')).not.toBeNull());
    view.rerender(tree(items, 'staging', client));
    await waitFor(() => expect(tile('c').querySelector('[role="switch"]')?.getAttribute('aria-label')).toBe('Alpha'));
    expect(tile('c').querySelector('[data-extra-failure]')).toBeNull();
  });

  it('gets its Suggested badge back at once when the extra is turned off', async () => {
    // The cluster suggests b only while it is off.
    let bOn = true;
    vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === 'PUT') {
        bOn = (JSON.parse(String(init.body)) as { enabled: boolean }).enabled;
        return Promise.resolve(new Response(null, { status: 204 }));
      }
      return json(200, path(input).endsWith('/suggestions') ? { state: 'ok', items: bOn ? [] : [{ key: 'b', label: 'beta', evidence: '2 Redis Services in 1 namespace' }] } : {});
    });
    const client = new QueryClient();
    const on = items.map((one) => (one.key === 'b' ? { ...one, enabled: true } : one));
    const view = render(tree(on, 'prod', client));
    await waitFor(() => expect(tile('b').getAttribute('data-on')).toBe('true'));
    fireEvent.click(tile('b').querySelector('[role="switch"]') as Element);
    await waitFor(() => expect(bOn).toBe(false));
    view.rerender(tree(items, 'prod', client));
    await waitFor(() => expect(tile('b').querySelector('[data-extra-suggested]')).not.toBeNull());
  });

  it('draws a card the listing adds once the order is held after the held ones', async () => {
    vi.stubGlobal('fetch', () => json(200, { state: 'ok', items: [] }));
    const client = new QueryClient();
    const view = render(tree(items, 'prod', client));
    // Held once the suggestions have answered: a suggested card would go first.
    await waitFor(() => {
      const asked = client.getQueryCache().findAll().find((one) => JSON.stringify(one.queryKey).includes('suggestion'));
      expect(asked?.state.status).not.toBe('pending');
    });
    await waitFor(() => expect(order()).toHaveLength(4));
    const held = order();
    view.rerender(tree([row('aa', 'Aardvark'), ...items], 'prod', client));
    await waitFor(() => expect(order()).toHaveLength(5));
    expect(order()).toEqual([...held, 'aa']);
  });

  it("offers Open in the window of an extra that is on and in the menu, and not of one the menu does not list", async () => {
    vi.stubGlobal('fetch', () => json(200, { state: 'ok', items: [] }));
    const extensions: Extension[] = [
      { key: 'kubecron', nav: { label: 'KubeCron', path: 'x/kubecron' }, routes: [] },
      { key: 'c', nav: { label: 'Alpha', path: 'x/c', menu: false }, routes: [] },
    ];
    const list = items.map((one) => (one.key === 'c' ? { ...one, enabled: true } : one));
    render(tree(list, 'prod', new QueryClient(), extensions));
    fireEvent.click(edit('kubecron'));
    expect(modal().querySelector('a[data-extra-page]')?.getAttribute('href')).toBe('/c/prod/x/kubecron');
    expect(modal().querySelector('a[data-extra-page]')?.textContent).toBe('Open KubeCron');
    fireEvent.click(modal().querySelector('button:not([role="switch"])') as Element);
    fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => expect(document.querySelector('[role="dialog"]')).toBeNull());
    fireEvent.click(edit('c'));
    expect(modal().querySelector('[data-extra-page]')).toBeNull();
  });
});

describe('an extra on and not usable on the picked cluster', () => {
  it('is counted apart from the ones that open, and drawn neutral rather than on', () => {
    draw([
      ...items.filter((item) => item.key !== 'kubecron'),
      row('kubecron', 'KubeCron', { enabled: true, unavailable: { code: 'not_served', reason: 'cronjobs' } }),
      row('d', 'Delta', { enabled: true }),
    ]);
    const count = document.querySelector('[data-extras-count]');
    expect(count?.textContent).toBe('1/5 usable');
    expect(count?.getAttribute('title')).toBe('2 of 5 on, 1 usable on prod');
    const off = tile('kubecron').querySelector('[role="switch"]');
    const on = tile('d').querySelector('[role="switch"]');
    expect(off?.getAttribute('aria-checked')).toBe('true');
    expect(off?.className).toContain('bg-muted');
    expect(on?.className).not.toContain('bg-muted');
    const emblem = (key: string) => tile(key).querySelector('[data-emblem]')?.getAttribute('data-emblem');
    expect([emblem('kubecron'), emblem('d'), emblem('a')]).toEqual(['unusable', 'on', 'off']);
  });

  it('counts none usable for a person with no use grant on the cluster, every extra on', () => {
    const all = [...items, row('d', 'Delta')].map((item) => ({
      ...item,
      enabled: true,
      unavailable: { code: 'permission' as const, reason: 'use' },
    }));
    draw(all);
    const count = document.querySelector('[data-extras-count]');
    expect(count?.textContent).toBe(`0/${String(all.length)} usable`);
    expect(count?.getAttribute('title')).toBe(`${String(all.length)} of ${String(all.length)} on, 0 usable on prod`);
  });
});

