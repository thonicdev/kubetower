import { fireEvent, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { resetKeyboardStack } from '../../keyboard/stack';
import { setKindsMemory } from '../../shell/kindsMemory';
import { resetNamespaceMemory } from '../../shell/namespaceMemory';
import { mountApp, stubFetch } from '../../testing/harness';

beforeEach(() => {
  setKindsMemory({ showUnused: false, favourites: { prod: ['secrets', 'extra:kafka', 'deployments'] } });
});
afterEach(() => {
  vi.unstubAllGlobals();
  resetKeyboardStack();
  resetNamespaceMemory();
  setKindsMemory({ showUnused: false, favourites: {} });
  localStorage.clear();
});

const entry = (text: string, slug: string) => ({ text, href: `/c/prod/${slug}`, namespaced: true });
const group = (key: string, label: string, items: unknown[]) => ({ key, label, deferred: false, items });
const wrong = [{ count: 2, word: 'not ready', tone: 'bad' }];
const figures = {
  deployments: { state: 'ok', data: { total: 12, more: false, wrong, unread: 'pods not read' } },
  secrets: { state: 'forbidden', reason: { code: 'forbidden', message: 'no list on secrets' } },
};

async function open(at = '/c/prod/group/favourites', asked: string[] = []): Promise<HTMLElement> {
  stubFetch({
    '/api/session': { body: { identity: 'alice', idleExpiresAt: '2999-01-01T00:00:00Z', absoluteExpiresAt: '2999-01-01T00:00:00Z' } },
    '/api/clusters': { body: { state: 'ok', items: [{ name: 'prod', label: 'prod', state: 'ok' }] } },
    '/api/c/prod/extensions': { body: { state: 'empty', items: [] } },
    '/api/c/prod/nav': {
      body: {
        state: 'ok',
        data: {
          groups: [
            group('workloads', 'Workloads', [entry('Deployments', 'deployments'), entry('Pods', 'pods')]),
            group('configuration', 'Configuration', [entry('Secrets', 'secrets')]),
            group('extra', 'Extra', [{ text: 'Kafka Explorer', href: '/c/prod/x/kafka' }]),
          ],
        },
      },
    },
    '/api/c/prod/nav/occupancy': { body: { state: 'ok', data: { kinds: {} } } },
    '/api/c/prod/namespaces': { body: { state: 'ok', items: [{ name: 'shop' }] } },
    '/api/c/prod/figures': { body: { state: 'ok', data: { kinds: figures } } },
  });
  const answer = globalThis.fetch;
  vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
    asked.push(input);
    return answer(input, init);
  });
  mountApp(at);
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
    expect(tiles(page)).toEqual(['SecretsRefused', 'Kafka Explorer', 'Deployments12Failing2 not readypods not read']);
    expect(figuresAsked(asked)).toEqual(['/api/c/prod/figures?kind=secrets&kind=deployments&namespace=shop']);
    expect(asked.filter((one) => one.includes('/groups/'))).toEqual([]);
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

  it('is opened by the heading of the menu', async () => {
    await open();
    const link = document.querySelector('#menu [data-group="favourites"] [data-group-link]');
    expect(link?.getAttribute('href')).toBe('/c/prod/group/favourites');
    expect(link?.getAttribute('aria-current')).toBe('page');
  });
});
