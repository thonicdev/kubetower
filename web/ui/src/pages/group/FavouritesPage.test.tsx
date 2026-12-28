import { act, fireEvent, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import type { Ref } from '../../api';
import { resetKeyboardStack } from '../../keyboard/stack';
import { setKindsMemory } from '../../shell/kindsMemory';
import { resetNamespaceMemory } from '../../shell/namespaceMemory';
import { forgetOtherClusters, rememberGroup } from '../../shell/navMemory';
import { mountApp, stubFetch, type MountedApp } from '../../testing/harness';

beforeEach(() => {
  setKindsMemory({ showUnused: false, favourites: { prod: ['secrets', 'extra:kafka', 'deployments'] } });
});
afterEach(() => {
  vi.unstubAllGlobals();
  resetKeyboardStack();
  resetNamespaceMemory();
  forgetOtherClusters([]);
  setKindsMemory({ showUnused: false, favourites: {} });
  localStorage.clear();
});

const entry = (text: string, slug: string, cluster = 'prod') => ({ text, href: `/c/${cluster}/${slug}`, namespaced: true });
const group = (key: string, label: string, items: Ref[]) => ({ key, label, deferred: false, items });
const wrong = [{ count: 2, word: 'not ready', tone: 'bad' }];
const figures = {
  deployments: { state: 'ok', data: { total: 12, more: false, wrong, unread: 'pods not read' } },
  secrets: { state: 'forbidden', reason: { code: 'forbidden', message: 'no list on secrets' } },
};

let app: MountedApp;
const menuOf = (cluster: string) => ({
  body: {
    state: 'ok',
    data: {
      groups: [
        group('workloads', 'Workloads', [entry('Deployments', 'deployments', cluster), entry('Pods', 'pods', cluster)]),
        group('configuration', 'Configuration', [entry('Secrets', 'secrets', cluster)]),
        group('cluster', 'Cluster', [{ text: 'Nodes', href: `/c/${cluster}/nodes`, namespaced: false }]),
        { ...group('custom-resources', 'Custom Resources', []), deferred: true },
        group('extra', 'Extra', [{ text: 'Kafka Explorer', href: `/c/${cluster}/x/kafka` }]),
      ],
    },
  },
});
const never = () => new Promise<Response>(() => undefined);

/** `answers` may answer the nth reading of the figures, from 1, in place of `figuresBody`. */
async function open(at = '/c/prod/group/favourites', asked: string[] = [], figuresBody: unknown = { state: 'ok', data: { kinds: figures } }, answers: (nth: number) => Promise<Response> | undefined = () => undefined): Promise<HTMLElement> {
  stubFetch({
    '/api/session': { body: { identity: 'alice', idleExpiresAt: '2999-01-01T00:00:00Z', absoluteExpiresAt: '2999-01-01T00:00:00Z' } },
    '/api/clusters': { body: { state: 'ok', items: ['prod', 'dev'].map((name) => ({ name, label: name, state: 'ok' })) } },
    '/api/c/prod/extensions': { body: { state: 'empty', items: [] } },
    '/api/c/prod/nav': menuOf('prod'),
    '/api/c/dev/nav': menuOf('dev'),
    '/api/c/prod/nav/occupancy': { body: { state: 'ok', data: { kinds: {} } } },
    '/api/c/prod/namespaces': { body: { state: 'ok', items: [{ name: 'shop' }] } },
    '/api/c/prod/figures': { body: figuresBody },
  });
  const answer = globalThis.fetch;
  vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
    asked.push(input);
    const nth = figuresAsked(asked).length;
    return (input.includes('/figures') ? answers(nth) : undefined) ?? answer(input, init);
  });
  app = mountApp(at);
  return waitFor(() => {
    const page = document.querySelector<HTMLElement>('[data-group-page="favourites"]');
    if (page?.querySelector('ul li') == null) throw new Error('no tile yet');
    return page;
  });
}

const tiles = (page: HTMLElement) => [...page.querySelectorAll('ul[aria-label="Favorites"] > li')].map((one) => one.textContent);
const figuresAsked = (asked: readonly string[]) => asked.filter((one) => one.includes('/figures'));

describe('the page of the favorites', () => {
  it("has the menu's favorites in their order, and asks only for their kinds", async () => {
    const asked: string[] = [];
    const page = await open('/c/prod/group/favourites?namespace=shop', asked);
    await waitFor(() => {
      expect(tiles(page)).toEqual(['SecretsRefused', 'Kafka Explorer', 'Deployments12Failing2 not readypods not read']);
    });
    expect(figuresAsked(asked)).toEqual(['/api/c/prod/figures?kind=secrets&kind=deployments&namespace=shop']);
    expect(asked.filter((one) => one.includes('/groups/'))).toEqual([]);
    expect(page.querySelector('[data-kind-tile="deployments"] a')?.getAttribute('href')).toBe('/c/prod/deployments?namespace=shop');
  });

  it('takes a favorite out with its star', async () => {
    const page = await open();
    const star = page.querySelector('button[aria-label="Favorite: Secrets"]');
    if (star === null) throw new Error('no star');
    fireEvent.click(star);
    await waitFor(() => {
      expect(tiles(page)).toEqual(['Kafka Explorer', 'Deployments12Failing2 not readypods not read']);
    });
  });

  it('asks for no figure where only extras are marked', async () => {
    setKindsMemory({ showUnused: false, favourites: { prod: ['extra:kafka'] } });
    const asked: string[] = [];
    const page = await open(undefined, asked);
    expect(tiles(page)).toEqual(['Kafka Explorer']);
    expect(figuresAsked(asked)).toEqual([]);
  });

  it('has its tiles before the figures come, and where they do not', async () => {
    expect(tiles(await open(undefined, [], undefined, never))).toEqual(['Secrets…', 'Kafka Explorer', 'Deployments…']);
    app.view.unmount();

    const page = await open(undefined, [], { state: 'unreachable', reason: { code: 'unreachable', message: 'no answer in 5s' } });
    await waitFor(() => {
      expect(tiles(page)).toEqual(['SecretsNot read', 'Kafka Explorer', 'DeploymentsNot read']);
    });
    expect(page.textContent).toContain('no answer in 5s');
  });

  it('keeps the keyboard on the page as the tiles go', async () => {
    const page = await open();
    const star = (name: string) => {
      const found = page.querySelector<HTMLElement>(`button[aria-label="Favorite: ${name}"]`);
      if (found === null) throw new Error(`no star for ${name}`);
      return found;
    };
    fireEvent.click(star('Kafka Explorer'));
    expect(document.activeElement).toBe(star('Deployments'));
    fireEvent.click(star('Deployments'));
    expect(document.activeElement).toBe(star('Secrets'));
    // Enter held down takes one favorite out, and not the next ones too.
    expect(fireEvent.keyDown(star('Secrets'), { key: 'Enter', repeat: true })).toBe(false);
    expect(fireEvent.keyDown(star('Secrets'), { key: 'Enter' })).toBe(true);
    fireEvent.click(star('Secrets'));
    expect(document.activeElement).toBe(page.querySelector('h1'));
    expect(page.textContent).toContain('No favorites');
  });

  it('keeps the figures it has while a favorite goes, and none of other namespaces or of another cluster', async () => {
    setKindsMemory({ showUnused: false, favourites: { prod: ['secrets', 'deployments'], dev: ['deployments'] } });
    const page = await open('/c/prod/group/favourites?namespace=shop', [], undefined, (nth) => (nth === 1 ? undefined : never()));
    const read = 'Deployments12Failing2 not readypods not read';
    await waitFor(() => {
      expect(tiles(page)).toEqual(['SecretsRefused', read]);
    });
    fireEvent.click(page.querySelector('button[aria-label="Favorite: Secrets"]') as HTMLElement);
    await waitFor(() => {
      expect(tiles(page)).toEqual([read]);
    });
    for (const at of ['/c/prod/group/favourites?namespace=web', '/c/dev/group/favourites?namespace=shop']) {
      await act(() => app.router.navigate('/c/prod/group/favourites?namespace=shop'));
      await act(() => app.router.navigate(at));
      await waitFor(() => {
        const now = document.querySelector<HTMLElement>('[data-group-page]');
        expect(now === null ? [] : tiles(now)).toEqual(['Deployments…']);
      });
    }
  });

  it('marks figures that hold only what the person may list', async () => {
    const page = await open(undefined, [], { state: 'ok', data: { kinds: figures, accessNote: 'Counted where you may.' } });
    await waitFor(() => {
      expect(page.querySelector('[title="Counted where you may."]')?.textContent).toBe('Your namespaces');
    });
  });

  it('says what was not read in place of a note that all is calm', async () => {
    setKindsMemory({ showUnused: false, favourites: { prod: ['deployments'] } });
    const calm = { total: 3, more: false, wrong: [], note: '2 suspended' };
    const page = await open(undefined, [], { state: 'ok', data: { kinds: { deployments: { state: 'ok', data: { ...calm, unread: 'pods not read' } } } } });
    await waitFor(() => {
      expect(tiles(page)).toEqual(['Deployments3pods not read']);
    });
    app.view.unmount();
    const read = await open(undefined, [], { state: 'ok', data: { kinds: { deployments: { state: 'ok', data: calm } } } });
    await waitFor(() => {
      expect(tiles(read)).toEqual(['Deployments32 suspended']);
    });
  });

  it('says that a favorite just marked is being read, and not that it was not', async () => {
    setKindsMemory({ showUnused: false, favourites: { prod: ['deployments'] } });
    const page = await open(undefined, [], undefined, (nth) => (nth === 1 ? undefined : never()));
    const read = 'Deployments12Failing2 not readypods not read';
    await waitFor(() => {
      expect(tiles(page)).toEqual([read]);
    });
    act(() => {
      setKindsMemory({ showUnused: false, favourites: { prod: ['deployments', 'pods'] } });
    });
    await waitFor(() => {
      expect(tiles(page)).toEqual([read, 'Pods…']);
    });
  });

  it('opens a kind that is in no namespace without the one chosen', async () => {
    setKindsMemory({ showUnused: false, favourites: { prod: ['nodes', 'deployments'] } });
    const page = await open('/c/prod/group/favourites?namespace=shop');
    const links = [...page.querySelectorAll('[data-kind-tile] a')].map((one) => one.getAttribute('href'));
    expect(links).toEqual(['/c/prod/nodes', '/c/prod/deployments?namespace=shop']);
  });

  it('has a custom resource once its heading was opened, and none the cluster no longer has', async () => {
    setKindsMemory({ showUnused: false, favourites: { prod: ['widgets.example.com', 'gone.example.com', 'deployments'] } });
    const names = (page: HTMLElement) => [...page.querySelectorAll('[data-kind-tile]')].map((one) => one.getAttribute('data-kind-tile'));
    expect(names(await open())).toEqual(['deployments']);
    app.view.unmount();

    const opened = { ...group('example.com', 'example.com', [entry('Widgets', 'widgets.example.com')]) };
    rememberGroup('prod', 'custom-resources', { key: 'custom-resources', label: 'Custom Resources', deferred: false, items: [], groups: [opened] }, Date.now());
    const asked: string[] = [];
    expect(names(await open(undefined, asked))).toEqual(['widgets.example.com', 'deployments']);
    expect(figuresAsked(asked).join()).toContain('widgets.example.com');
    expect(figuresAsked(asked).join()).not.toContain('gone.example.com');
  });

  it('is opened by the heading of the menu', async () => {
    await open();
    const link = document.querySelector('#menu [data-group="favourites"] [data-group-link]');
    expect(link?.getAttribute('href')).toBe('/c/prod/group/favourites');
    expect(link?.getAttribute('aria-current')).toBe('page');
  });
});
