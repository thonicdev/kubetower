import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import type { ReactNode } from 'react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  STORAGE_BARE,
  STORAGE_CLAIM,
  STORAGE_OVERVIEW,
  STORAGE_POD,
  STORAGE_SNAPSHOTS_REFUSED,
} from '../../../measure/storageinspector.fixture';
import { bytes, passes, type Claim } from './data';
import ClaimTab from './ClaimTab';
import { storage } from './index';
import PodTab from './PodTab';
import { storageTile } from './tile';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

type Reply = { status?: number; body: unknown; contentType?: string };

function stub(replies: Record<string, Reply>): string[] {
  const asked: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
      asked.push(url);
      const reply = replies[url];
      if (reply === undefined) return Promise.resolve(new Response(`no stub for ${url}`, { status: 599 }));
      const body = typeof reply.body === 'string' ? reply.body : JSON.stringify(reply.body);
      return Promise.resolve(new Response(body, { status: reply.status ?? 200, headers: { 'Content-Type': reply.contentType ?? 'application/json' } }));
    }),
  );
  return asked;
}

function withClient(ui: ReactNode, path = '/c/prod'): void {
  const router = createMemoryRouter([{ path: '*', element: ui }], { initialEntries: [path] });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
}

function mount(path = 'x/storage'): void {
  const router = createMemoryRouter([{ path: 'c/:cluster', children: storage.routes }], { initialEntries: [`/c/prod/${path}`] });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
}

const ROUTE = '/x/prod/storage/';
const part = (key: string) => document.querySelector(`[data-part="${key}"]`);
const kind = (key: string) => document.querySelector(`[data-kind="${key}"]`);
const disk = (claim: string) => {
  const el = row(claim).querySelector('[data-disk]');
  return [el?.getAttribute('data-disk'), el?.getAttribute('data-share')];
};
const says = (claim: string) => row(claim).querySelector('[data-troubles]')?.textContent;

function row(claim: string): HTMLElement {
  const el = document.querySelector<HTMLElement>(`[data-claim="${claim}"]`);
  if (el === null) throw new Error(`no row ${claim}`);
  return el;
}

describe('the Storage Inspector page', () => {
  it('draws the head from the counts and the claims fullest first', async () => {
    stub({ [ROUTE]: { body: STORAGE_OVERVIEW } });
    mount();
    await screen.findByRole('table');
    const c = STORAGE_OVERVIEW.counts;
    expect(part('orphans')?.textContent).toBe(`${String(c.orphans)}Orphans`);
    expect(part('full')?.textContent).toBe(`${String(c.warn + c.bad)}≥ 80 %, some not read`);
    expect(part('full')?.querySelector('[data-mark="bad"]')).not.toBeNull();
    expect(part('lost')).toBeNull();
    expect(kind('volumes')?.textContent).toBe(`Volumes ${String(c.volumes)}`);
    expect(kind('all')?.getAttribute('title')).toBe(`${String(c.bound)} bound · ${String(c.pending)} pending · ${String(c.lost)} lost`);
    expect(document.querySelectorAll('[data-claim]')[0]?.getAttribute('data-claim')).toBe('shop/data-orders-db-0');
  });

  it('colours a fill green under 80 %, amber from 80 and red from 90', async () => {
    stub({ [ROUTE]: { body: STORAGE_OVERVIEW } });
    mount();
    await screen.findByRole('table');
    expect(row('shop/data-orders-db-0').querySelector('[data-fill]')?.getAttribute('data-level')).toBe('bad');
    expect(row('search/data-index-1').querySelector('[data-fill]')?.getAttribute('data-level')).toBe('warn');
    expect(row('billing/ledger').querySelector('[data-fill]')?.getAttribute('data-level')).toBe('ok');
    expect(disk('shop/data-orders-db-0')).toEqual(['bad', '0.92']);
    expect(disk('search/data-index-1')).toEqual(['warn', '0.84']);
    expect(disk('billing/ledger')).toEqual(['ok', '0.42']);
    expect(within(row('shop/data-orders-db-0')).getByText('92%')).toBeTruthy();
  });

  it('says what is wrong with a claim in words, and nothing of one that is well', async () => {
    const [full, warm, shared, ledger] = STORAGE_OVERVIEW.claims as [Claim, Claim, Claim, Claim];
    const lost: Claim = { ...ledger, name: 'lost', phase: 'Lost' };
    const odd: Claim = { ...ledger, name: 'odd', phase: 'Resizing', mount: 'unknown' };
    const well: Claim = { ...full, name: 'well', fill: ledger.fill };
    stub({ [ROUTE]: { body: { ...STORAGE_OVERVIEW, claims: [full, warm, shared, ledger, lost, odd, well, ...STORAGE_OVERVIEW.claims.slice(4)], counts: { ...STORAGE_OVERVIEW.counts, lost: 1 } } } });
    mount();
    await screen.findByRole('table');
    expect(says('shop/data-orders-db-0')).toBe('Almost full');
    expect(says('search/data-index-1')).toBe('Filling up');
    expect(says('billing/ledger')).toBe('Snapshot not ready');
    expect(says('search/scratch')).toBe('Pending · Unmounted');
    expect(says('analytics/data-warehouse-0')).toBe('Workload gone');
    expect(says('billing/reports')).toBe('No metrics');
    expect(says('shop/cart-cache')).toBeUndefined();
    // On a phone it is under the name, in the same words.
    expect(row('search/scratch').querySelector('[data-narrow-state]')?.textContent).toBe('Pending · Unmounted');
    expect(says('shop/well')).toBeUndefined();
    expect(disk('shop/well')[0]).toBe('ok');
    // A claim that is not bound, or in a phase nobody knows, has no healthy disk.
    expect(disk('billing/lost')[0]).toBe('bad');
    expect(row('billing/lost').querySelector('[data-troubles]')?.getAttribute('data-troubles')).toBe('bad');
    expect(disk('billing/odd')[0]).toBe('unknown');
    expect(says('billing/odd')).toBe('Resizing · Snapshot not ready · Mount not read');
    fireEvent.click(part('lost') as Element);
    await waitFor(() => expect([...document.querySelectorAll('[data-claim]')].map((el) => el.getAttribute('data-claim'))).toEqual(['billing/lost']));
  });

  it('says Retain beside the class, and under the name where the class has no room', async () => {
    stub({ [ROUTE]: { body: STORAGE_OVERVIEW } });
    mount();
    await screen.findByRole('table');
    const kept = row('shop/data-orders-db-0');
    expect(kept.textContent).toContain('gp3-retain · Retain');
    expect([...kept.querySelectorAll('[data-under]')].map((el) => el.textContent)).toContain('Retain');
    expect(row('search/data-index-1').textContent).not.toContain('Retain');
  });

  it('names a shared filesystem, whose size used has no share', async () => {
    stub({ [ROUTE]: { body: STORAGE_OVERVIEW } });
    mount();
    await screen.findByRole('table');
    const shared = row('shop/cart-cache').querySelector('[data-fill="shared"]');
    expect(shared?.textContent).toBe('3.2 GiBshared');
    expect(shared?.getAttribute('title')).toBe('Shared filesystem: the capacity is the whole share');
    expect(row('billing/ledger').textContent).not.toContain('shared');
  });

  it('counts the claims that are pending, and lists them alone', async () => {
    stub({ [ROUTE]: { body: STORAGE_OVERVIEW } });
    mount();
    await screen.findByRole('table');
    expect(part('pending')?.textContent).toBe(`${String(STORAGE_OVERVIEW.counts.pending)}Pending`);
    expect(part('pending')?.querySelector('[data-mark="warn"]')).not.toBeNull();
    fireEvent.click(part('pending') as Element);
    await waitFor(() => expect([...document.querySelectorAll('[data-claim]')].map((el) => el.getAttribute('data-claim'))).toEqual(['search/scratch']));
  });

  it('keeps on a phone what its columns say elsewhere', async () => {
    stub({ [ROUTE]: { body: STORAGE_OVERVIEW } });
    mount();
    await screen.findByRole('table');
    const under = (el: Element | null, what: string) => el?.querySelector(`[data-narrow="${what}"]`)?.textContent;
    expect(under(row('shop/data-orders-db-0'), 'class')).toBe('gp3-retain · Retain');
    expect(under(row('search/data-index-1'), 'class')).toBe('gp3');
    fireEvent.click(kind('volumes') as Element);
    await screen.findByLabelText('Volumes');
    expect(under(document.querySelector('[data-volume="pvc-0c41f7d9"]'), 'class')).toBe('gp3-retain · Retain');
    expect(under(document.querySelector('[data-volume="pvc-0c41f7d9"]'), 'claim')).toBe('shop/data-orders-db-0');
    fireEvent.click(kind('classes') as Element);
    await screen.findByLabelText('Classes');
    expect(under(document.querySelector('[data-class="gp3-retain"]'), 'class')).toBe('ebs.csi.aws.comRetain · WaitForFirstConsumer2 claims · 2 volumes');
  });

  it('says how a claim may be mounted, and by how many pods', async () => {
    stub({ [ROUTE]: { body: STORAGE_OVERVIEW } });
    mount();
    await screen.findByRole('table');
    expect(row('shop/cart-cache').textContent).toContain('5 GiBRWX');
    expect(row('shop/cart-cache').textContent).toContain('2 pods');
    expect(row('billing/ledger').textContent).not.toContain('pods');
  });

  it('says a partial list is a floor, and that the mounts were not read', async () => {
    stub({ [ROUTE]: { body: { ...STORAGE_OVERVIEW, complete: false, mountsRead: { state: 'refused', message: 'Refused' } } } });
    mount();
    await screen.findByRole('table');
    expect(document.querySelector('[data-total]')?.textContent).toBe(`≥ ${String(STORAGE_OVERVIEW.counts.claims)}claims`);
    expect(part('orphans')?.textContent).toBe(`≥ ${String(STORAGE_OVERVIEW.counts.orphans)}Orphans`);
    expect(document.querySelector('[data-glance="mounts"] [data-section="refused"]')?.textContent).toBe('Refused');
    cleanup();
    stub({ [ROUTE]: { body: STORAGE_OVERVIEW } });
    mount();
    await screen.findByRole('table');
    expect(document.querySelector('[data-glance="mounts"]')).toBeNull();
  });

  it('says there is no orphan, and lists no kind as the one shown', async () => {
    stub({ [ROUTE]: { body: STORAGE_OVERVIEW } });
    mount('x/storage?show=orphans');
    await screen.findByLabelText('Volumes');
    expect(document.querySelector('[data-kind][aria-pressed="true"]')).toBeNull();
    cleanup();
    const none = <T extends { orphan?: unknown }>(all: readonly T[]) => all.filter((one) => one.orphan === undefined);
    stub({ [ROUTE]: { body: { ...STORAGE_OVERVIEW, claims: none(STORAGE_OVERVIEW.claims), volumes: none(STORAGE_OVERVIEW.volumes), classes: none(STORAGE_OVERVIEW.classes) } } });
    mount('x/storage?show=orphans');
    expect((await screen.findByText('No orphan')).getAttribute('data-state')).toBe('empty');
  });

  it('switches between the claims, the volumes and the classes', async () => {
    stub({ [ROUTE]: { body: STORAGE_OVERVIEW } });
    mount();
    await screen.findByRole('table');
    expect(kind('all')?.getAttribute('aria-pressed')).toBe('true');
    fireEvent.click(kind('volumes') as Element);
    await screen.findByLabelText('Volumes');
    expect(kind('volumes')?.getAttribute('aria-pressed')).toBe('true');
    expect(kind('all')?.getAttribute('aria-pressed')).toBe('false');
    expect(document.querySelector('[data-claim]')).toBeNull();
    fireEvent.click(kind('classes') as Element);
    await screen.findByLabelText('Classes');
    fireEvent.click(kind('all') as Element);
    await screen.findByLabelText('Claims');
  });

  it('gives no number for the volumes nobody could read, and a floor where some were not', async () => {
    stub({ [ROUTE]: { body: { ...STORAGE_OVERVIEW, complete: false, volumesRead: { state: 'refused', message: 'Refused' } } } });
    mount('x/storage?show=volumes');
    await waitFor(() => expect(kind('volumes')?.textContent).toBe('Volumes –'));
    expect(kind('volumes')?.getAttribute('title')).toBe('Not read');
    expect(kind('classes')?.textContent).toBe(`Classes ≥ ${String(STORAGE_OVERVIEW.counts.classes)}`);
    expect(document.querySelector('[data-section="refused"]')?.textContent).toBe('Refused');
  });

  it('never draws a percentage for a claim with no figure', async () => {
    stub({ [ROUTE]: { body: STORAGE_BARE } });
    mount();
    await screen.findByRole('table');
    for (const el of document.querySelectorAll('[data-claim]')) {
      expect(el.querySelector('[data-disk]')?.getAttribute('data-disk')).toBe('none');
      expect(el.textContent).not.toMatch(/\b0%/);
    }
    expect(row('billing/reports').querySelector('[data-fill]')?.getAttribute('data-fill')).toBe('unread');
    expect(says('billing/reports')).toBe('No metrics');
    expect(row('billing/reports').querySelector('[data-trouble="unread"]')?.getAttribute('title')).toContain('metrics backend nor the kubelet');
    expect(row('shop/legacy-uploads').querySelector('[data-fill]')?.getAttribute('data-fill')).toBe('unmounted');
  });

  it('names what gave the fill figures (#91)', async () => {
    stub({ [ROUTE]: { body: STORAGE_OVERVIEW } });
    mount();
    await screen.findByRole('table');
    const via = document.querySelector('[data-glance="fill"] [data-fill-via]');
    expect(via?.getAttribute('data-fill-via')).toBe('victoriametrics,kubelet');
    expect(via?.textContent).toBe('VictoriaMetrics + kubelet');
    expect(via?.getAttribute('title')).toBe('Fill read from VictoriaMetrics and kubelet');
    cleanup();
    // Nothing gave a figure: no name.
    stub({ [ROUTE]: { body: STORAGE_BARE } });
    mount();
    await waitFor(() => {
      expect(document.querySelector('[data-source="unreadable"] [data-no-metrics]')).not.toBeNull();
    });
    expect(document.querySelector('[data-glance="fill"]')).toBeNull();
  });

  it('says No metrics available when no fill could be read, what grants it on hover', async () => {
    stub({ [ROUTE]: { body: STORAGE_BARE } });
    mount();
    const line = await waitFor(() => {
      const found = document.querySelector<HTMLElement>('[data-source="unreadable"] [data-no-metrics]');
      expect(found?.textContent).toBe('No metrics available');
      return found as HTMLElement;
    });
    expect(line.closest('[data-source]')?.getAttribute('data-source')).toBe('unreadable');
    expect(line.getAttribute('title')).toContain('Fill unreadable · needs nodes/proxy (chart: rbac.nodeProxy)');
    // Never the red sentence of before #91.
    expect(screen.queryByText('Fill unreadable · needs nodes/proxy (chart: rbac.nodeProxy)')).toBeNull();
    // How many are full is unknown, never 0: only how many were not read is said.
    expect(part('full')).toBeNull();
    expect(part('unmeasured')?.textContent).toBe('5Unread');
    cleanup();
    mount('x/storage?show=full');
    await waitFor(() => expect(part('full')?.textContent).toBe('Fill not read'));
  });

  it('tells absent snapshot kinds from refused ones', async () => {
    stub({ [ROUTE]: { body: STORAGE_BARE } });
    mount();
    await screen.findByRole('table');
    const absent = document.querySelector('[data-glance="snapshots"] [data-section]');
    expect(absent?.getAttribute('data-section')).toBe('absent');
    expect(absent?.textContent).toBe('Not installed');
    // Nothing to read is not a read that failed.
    expect(part('unsnapshotted')).toBeNull();
    cleanup();

    stub({ [ROUTE]: { body: STORAGE_SNAPSHOTS_REFUSED } });
    mount();
    await screen.findByRole('table');
    const refused = document.querySelector('[data-glance="snapshots"] [data-section]');
    expect(refused?.getAttribute('data-section')).toBe('refused');
    expect(refused?.textContent).toBe('Refused');
    expect(part('unsnapshotted')?.textContent).toBe('Snapshots not read');
  });

  it('lists every orphan by kind, each with its reason and a link to its page', async () => {
    stub({ [ROUTE]: { body: STORAGE_OVERVIEW } });
    mount('x/storage?show=orphans');
    await screen.findByLabelText('Volumes');
    const orphans = document.querySelector('[data-orphans]');
    expect(orphans?.querySelectorAll('[data-claim]')).toHaveLength(3);
    const released = document.querySelector('[data-volume="pvc-5b1e0c2a"]');
    expect(released?.querySelector('[data-troubles]')?.textContent).toBe('Released · No claim');
    expect(released?.querySelector('[data-trouble="released"]')?.getAttribute('title')).toBe('Its claim was deleted');
    expect(released?.textContent).toContain('Retain');
    expect(released?.querySelector('a')?.getAttribute('href')).toBe('/c/prod/persistentvolumes/pvc-5b1e0c2a');
    expect(document.querySelector('[data-class="st1-cold"] [data-troubles]')?.textContent).toBe('Unused');
    expect(says('analytics/data-warehouse-0')).toBe('Workload gone');
    // Read-only: nothing on the page deletes or resizes.
    expect(screen.queryByRole('button', { name: /delete|resize|expand/i })).toBeNull();
  });

  it('filters by a count and back', async () => {
    stub({ [ROUTE]: { body: STORAGE_OVERVIEW } });
    mount();
    await screen.findByRole('table');
    fireEvent.click(screen.getByRole('button', { name: /≥ 80 %/ }));
    await waitFor(() => expect(document.querySelectorAll('[data-claim]')).toHaveLength(2));
    fireEvent.click(screen.getByRole('button', { name: /≥ 80 %/ }));
    await waitFor(() => expect(document.querySelectorAll('[data-claim]')).toHaveLength(STORAGE_OVERVIEW.claims.length));
  });

  it('answers a refusal as one, and offers no retry', async () => {
    stub({ [ROUTE]: { status: 403, body: { code: 'list_forbidden', message: 'You may not list the PersistentVolumeClaims here.' } } });
    mount();
    const notice = await screen.findByText('Refused');
    expect(notice.closest('[data-problem]')?.getAttribute('data-problem')).toBe('list_forbidden');
    expect(screen.queryByRole('button', { name: 'Try again' })).toBeNull();
  });
});

describe('the filters and the formatting', () => {
  it('pass a claim by what it is', () => {
    const [full, warm, shared, ledger, unread, unmounted] = STORAGE_OVERVIEW.claims as [Claim, Claim, Claim, Claim, Claim, Claim];
    expect(passes(full, 'full') && passes(warm, 'full') && !passes(ledger, 'full') && !passes(shared, 'full')).toBe(true);
    expect(passes(unread, 'unmeasured') && !passes(full, 'unmeasured')).toBe(true);
    expect(passes(unmounted, 'orphans') && !passes(full, 'orphans')).toBe(true);
    expect(passes(shared, 'unsnapshotted') && !passes(full, 'unsnapshotted')).toBe(true);
  });

  it('spells bytes as a person reads them', () => {
    expect(bytes(0)).toBe('0 B');
    expect(bytes(512)).toBe('512 B');
    expect(bytes(1.5 * 1024 ** 3)).toBe('1.5 GiB');
    expect(bytes(20 * 1024 ** 3)).toBe('20 GiB');
  });
});

describe('the Storage tabs', () => {
  it('draw a claim with its fill, volume, class and snapshots newest first', async () => {
    stub({ '/x/prod/storage/claim/shop/data-orders-db-0': { body: STORAGE_CLAIM } });
    withClient(<ClaimTab cluster="prod" kind="persistentvolumeclaims" namespace="shop" name="data-orders-db-0" />);
    await screen.findByLabelText('Snapshots');
    expect(document.querySelector('[data-fill]')?.getAttribute('data-level')).toBe('bad');
    expect(screen.getByText('pvc-0c41f7d9').getAttribute('href')).toBe('/c/prod/persistentvolumes/pvc-0c41f7d9');
    expect([...document.querySelectorAll('[data-snapshot]')].map((el) => el.getAttribute('data-snapshot'))).toEqual([
      'orders-db-0-1120',
      'orders-db-0-1119',
      'orders-db-0-1118',
    ]);
  });

  it("draw a pod's claims, and the pod tab is offered only on a pod that mounts one", async () => {
    stub({
      '/x/prod/storage/pod/shop/orders-db-0': { body: STORAGE_POD },
      '/x/prod/storage/pod/shop/web': { body: { ...STORAGE_POD, claims: [] } },
    });
    withClient(<PodTab cluster="prod" kind="pods" namespace="shop" name="orders-db-0" />);
    await screen.findByLabelText('Claim data-orders-db-0');
    const tab = storage.tabs?.find((t) => t.key === 'pod');
    const signal = new AbortController().signal;
    await expect(tab?.probe?.({ cluster: 'prod', kind: 'pods', namespace: 'shop', name: 'orders-db-0' }, signal)).resolves.toBe(true);
    await expect(tab?.probe?.({ cluster: 'prod', kind: 'pods', namespace: 'shop', name: 'web' }, signal)).resolves.toBe(false);
  });
});

describe('the Overview tile', () => {
  it('grades red with a claim at 90 % and leads to the full claims', async () => {
    stub({ [ROUTE]: { body: STORAGE_OVERVIEW } });
    const tile = await storageTile('prod', new AbortController().signal);
    expect(tile.status).toEqual({ text: '1 ≥ 90 %', tone: 'bad' });
    expect(tile.title).toBe('8 claims');
    expect(tile.to).toBe('/c/prod/x/storage?show=full');
    expect(tile.detail).toBe('Fill partial · some kubelets did not answer');
  });

  it('grades amber on orphans alone, and says why it has no fill', async () => {
    stub({ [ROUTE]: { body: STORAGE_BARE } });
    const tile = await storageTile('prod', new AbortController().signal);
    expect(tile.status?.tone).toBe('warn');
    expect(tile.to).toBe('/c/prod/x/storage?show=orphans');
    expect(tile.detail).toContain('rbac.nodeProxy');
    expect(tile.badges).not.toContain(expect.stringContaining('snapshotted'));
  });

  it('withholds OK while a mounted claim is unread, and says how many', async () => {
    // One claim measured, seven unread, nothing orphaned or full.
    const counts = { ...STORAGE_OVERVIEW.counts, orphans: 0, orphanClaims: 0, orphanVolumes: 0, orphanClasses: 0, warn: 0, bad: 0, measured: 1, shared: 0, unread: 7 };
    const partly = { ...STORAGE_OVERVIEW, counts };
    stub({ [ROUTE]: { body: partly } });
    const tile = await storageTile('prod', new AbortController().signal);
    expect(tile.status).toBeUndefined();
    expect(tile.badges).toContain('7 unread');
    cleanup();
    stub({ [ROUTE]: { body: partly } });
    mount();
    await screen.findByRole('table');
    expect(part('unmeasured')?.textContent).toBe('7Unread');
    expect(document.querySelector('[data-total]')?.textContent).not.toContain('all');
    cleanup();
    mount('x/storage?show=full');
    await waitFor(() => expect(part('full')?.textContent).toBe('0≥ 80 %, some not read'));
  });

  it('carries no grade when the kubelets answered and measured no claim', async () => {
    // A driver reporting no volume stats: the source read, every claim unread.
    const counts = { ...STORAGE_BARE.counts, orphans: 0, orphanClaims: 0, orphanVolumes: 0, orphanClasses: 0 };
    const answered = { ...STORAGE_BARE, counts, fill: { state: 'read' as const, asked: 2, answered: 2 } };
    stub({ [ROUTE]: { body: answered } });
    const tile = await storageTile('prod', new AbortController().signal);
    expect(tile.status).toBeUndefined();
    expect(tile.badges).toContain('5 unread');
    cleanup();
    stub({ [ROUTE]: { body: answered } });
    mount();
    await screen.findByRole('table');
    expect(part('full')).toBeNull();
    expect(part('unmeasured')?.textContent).toBe('5Unread');
  });

  it('draws no fill badge on a cluster with no claim at all (#182)', async () => {
    const counts = {
      ...STORAGE_BARE.counts,
      claims: 0,
      volumes: 0,
      orphans: 0,
      orphanClaims: 0,
      orphanVolumes: 0,
      orphanClasses: 0,
      measured: 0,
      shared: 0,
      unread: 0,
    };
    stub({ [ROUTE]: { body: { ...STORAGE_BARE, counts, claims: [] } } });
    const tile = await storageTile('prod', new AbortController().signal);
    expect(tile.title).toBe('0 claims');
    expect(tile.badges).not.toContain('fill unread');
  });

  it('carries no grade, never a green OK, when no kubelet was read and nothing is orphaned', async () => {
    const counts = { ...STORAGE_BARE.counts, orphans: 0, orphanClaims: 0, orphanVolumes: 0, orphanClasses: 0 };
    stub({ [ROUTE]: { body: { ...STORAGE_BARE, counts } } });
    const tile = await storageTile('prod', new AbortController().signal);
    expect(tile.status).toBeUndefined();
    expect(tile.badges).toContain('5 unread');
  });
});
