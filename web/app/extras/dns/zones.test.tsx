import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { Suspense } from 'react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { Stats, Zone } from './data';
import { DNSPage } from './DNSPage';
import { MAX_ZONES, SHOWN_ZONES, Zones, zoneTone } from './zones';

afterEach(() => {
  vi.unstubAllGlobals();
});

const zone = (name: string, over: Partial<Zone> = {}): Zone => ({ zone: name, qps: 10, servfail: 0, p99: 0.002, ...over });
const many = (n: number): Zone[] => Array.from({ length: n }, (_, i) => zone(`z${String(i).padStart(2, '0')}.example.`, { qps: 100 - i }));

const rows = () => Array.from(document.querySelectorAll<HTMLElement>('[data-zones] tbody tr'));
const heading = () => document.querySelector('[data-zones] h2')?.textContent;
const more = () => document.querySelector<HTMLButtonElement>('[data-zones-more]');
const unfold = () => {
  const button = more();
  if (button === null) throw new Error('no +N');
  fireEvent.click(button);
};
const partial = () => document.querySelector<HTMLElement>('[data-zones-partial]');

describe('the zone table', () => {
  it('draws one row per zone, in the order sent, with QPS, SERVFAIL and p99', () => {
    render(<Zones zones={[zone('cluster.local.', { qps: 248 }), zone('.', { qps: 7.25, servfail: 0.012, p99: 0.18 }), zone('failing.test.', { qps: 1, servfail: 1, p99: 1.95 })]} leftOut={0} />);
    expect(rows().map((r) => r.dataset.zone)).toEqual(['cluster.local.', '.', 'failing.test.']);
    const cells = (i: number) => Array.from(rows()[i]?.querySelectorAll('td') ?? []).map((c) => c.textContent);
    expect(cells(0)).toEqual(['cluster.local.', '248', '0 %', '2 ms']);
    expect(cells(1)).toEqual(['.', '7.3', '1.2 %', '180 ms']);
    expect(cells(2)).toEqual(['failing.test.', '1', '100 %', '2 s']);
    expect(Array.from(rows()[2]?.querySelectorAll('[data-tone]') ?? []).map((c) => (c as HTMLElement).dataset.tone)).toEqual(['bad', 'bad']);
    expect(partial()).toBeNull();
    expect(heading()).toBe('Zones 3');
  });

  it('reads a figure the window did not hold as a dash, never a zero', () => {
    render(<Zones zones={[zone('.', { servfail: null, p99: null })]} leftOut={0} />);
    const cells = Array.from(rows()[0]?.querySelectorAll('td') ?? []).map((c) => c.textContent);
    expect(cells.slice(2)).toEqual(['-', '-']);
  });

  it('says Partial with the count left out, the detail only in the title', () => {
    render(<Zones zones={many(MAX_ZONES)} leftOut={12} />);
    expect(rows()).toHaveLength(SHOWN_ZONES);
    expect(partial()?.textContent).toBe('Partial · 12 omitted');
    unfold();
    expect(rows()).toHaveLength(50);
    expect(partial()?.textContent).toBe('Partial · 12 omitted');
    expect(partial()?.title).toMatch(/50 busiest.*12 quieter/);
    expect(heading()).toMatch(/^Zones\s*62/);
  });

  it('draws at most fifty zones and counts the rest when more are sent', () => {
    render(<Zones zones={many(60)} leftOut={2} />);
    expect(more()?.textContent).toBe('+40');
    unfold();
    expect(rows()).toHaveLength(50);
    expect(rows()[49]?.dataset.zone).toBe('z49.example.');
    expect(partial()?.textContent).toBe('Partial · 12 omitted');
  });

  it('draws ten rows, and +N unfolds the rest and folds them again, Partial staying', () => {
    render(<Zones zones={many(MAX_ZONES)} leftOut={7} />);
    expect(rows().map((r) => r.dataset.zone)).toEqual(many(SHOWN_ZONES).map((z) => z.zone));
    const button = more();
    expect(button?.textContent).toBe('+40');
    expect(button?.getAttribute('aria-expanded')).toBe('false');
    expect(button?.getAttribute('aria-controls')).toBe(document.querySelector('[data-zones] tbody')?.id);
    expect(button?.title).not.toBe('');
    expect(partial()?.textContent).toBe('Partial · 7 omitted');
    unfold();
    expect(rows()).toHaveLength(50);
    expect(rows()[49]?.dataset.zone).toBe('z49.example.');
    expect(more()?.getAttribute('aria-expanded')).toBe('true');
    expect(partial()?.textContent).toBe('Partial · 7 omitted');
    unfold();
    expect(rows()).toHaveLength(SHOWN_ZONES);
    expect(more()?.getAttribute('aria-expanded')).toBe('false');
  });

  it('has no +N when ten zones or fewer are sent', () => {
    render(<Zones zones={many(SHOWN_ZONES)} leftOut={0} />);
    expect(rows()).toHaveLength(SHOWN_ZONES);
    expect(more()).toBeNull();
  });

  it('unfolds from the keyboard: +N is a button', () => {
    render(<Zones zones={many(12)} leftOut={0} />);
    const button = more();
    expect(button?.tagName).toBe('BUTTON');
    expect(button?.type).toBe('button');
    button?.focus();
    expect(document.activeElement).toBe(button);
  });

  it('says Failed, the reason in the title, when the zones could not be read', () => {
    render(<Zones zones={[]} leftOut={0} failed="query timed out" />);
    const word = document.querySelector<HTMLElement>('[data-zones] [data-state="failed"]');
    expect(word?.textContent).toBe('Failed');
    expect(word?.title).toBe('query timed out');
    expect(word?.className).toContain('text-warn');
    expect(screen.queryByText('No zones')).toBeNull();
    expect(document.querySelector('[data-zones] table')).toBeNull();
    // No count beside Failed: a 0 there would read as no zones.
    expect(document.querySelector('[data-zones] h2')?.textContent).not.toMatch(/[0-9]/);
  });

  it('says No zones for an empty list', () => {
    render(<Zones zones={[]} leftOut={0} />);
    expect(screen.getByText('No zones')).toBeTruthy();
    expect(document.querySelector('[data-zones] table')).toBeNull();
  });

  it('colours at the tiles thresholds', () => {
    expect(zoneTone('servfail', zone('a', { servfail: 0.01 }))).toBe('none');
    expect(zoneTone('servfail', zone('a', { servfail: 0.02 }))).toBe('warn');
    expect(zoneTone('servfail', zone('a', { servfail: 0.06 }))).toBe('bad');
    expect(zoneTone('p99', zone('a', { p99: 0.1 }))).toBe('none');
    expect(zoneTone('p99', zone('a', { p99: 0.2 }))).toBe('warn');
    expect(zoneTone('p99', zone('a', { p99: 1.2 }))).toBe('bad');
    expect(zoneTone('p99', zone('a', { p99: null }))).toBe('none');
  });
});

function stats(over: Partial<Stats> = {}): Stats {
  return { state: 'read', span: '1h', namespace: 'kube-system', pods: [], upstreams: [], ...over };
}

function page(body: Stats): void {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } }))),
  );
  const router = createMemoryRouter([{ path: '/c/:cluster/x/dns', element: <Suspense><DNSPage /></Suspense> }], { initialEntries: ['/c/prod/x/dns'] });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
}

describe('the DNS page', () => {
  it('draws the zones it was sent, Partial beyond the cap', async () => {
    page(stats({ zones: many(MAX_ZONES), zonesLeftOut: 3 }));
    await waitFor(() => expect(rows()).toHaveLength(SHOWN_ZONES));
    expect(partial()?.textContent).toBe('Partial · 3 omitted');
  });

  it('says Failed when only the zones could not be read', async () => {
    page(stats({ zones: [], zonesFailed: 'query timed out' }));
    await waitFor(() => expect(document.querySelector('[data-zones] [data-state="failed"]')?.textContent).toBe('Failed'));
    expect(screen.queryByText('No zones')).toBeNull();
  });

  it('draws no zone table for an answer without zones', async () => {
    page(stats());
    await waitFor(() => expect(document.querySelector('[data-dns]')).toBeTruthy());
    expect(document.querySelector('[data-zones]')).toBeNull();
  });
});
