import { QueryClientProvider } from '@tanstack/react-query';
import { act, renderHook, waitFor } from '@testing-library/react';
import { createElement, type ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { useCapabilities, useKindPreferences } from '../api';
import { createQueryClient } from '../query/client';
import { stubFetch } from '../testing/harness';

import {
  kindsMemory,
  readChoice,
  resetKindsMemory,
  setKindsMemory,
  subscribeToKindsMemory,
  useKindsChoice,
  withFavourite,
  withFavouriteMoved,
  withShowUnused,
} from './kindsMemory';

afterEach(() => {
  resetKindsMemory();
  vi.unstubAllGlobals();
});

describe('what this browser keeps about the kinds column', () => {
  it('answers unused kinds hidden and no favorite when nothing is kept', () => {
    expect(kindsMemory()).toEqual({ showUnused: false, favourites: {} });
  });

  it('reads back what it wrote, across a fresh import', () => {
    setKindsMemory({ showUnused: true, favourites: { prod: ['pods', 'jobs'] } });
    expect(localStorage.getItem('kubetower.kinds')).toBe(
      JSON.stringify({ showUnused: true, favourites: { prod: ['pods', 'jobs'] } }),
    );

    const kept = localStorage.getItem('kubetower.kinds');
    resetKindsMemory();
    localStorage.setItem('kubetower.kinds', kept ?? '');
    expect(kindsMemory()).toEqual({ showUnused: true, favourites: { prod: ['pods', 'jobs'] } });
  });

  it('tells its listeners of a write', () => {
    let heard = 0;
    const stop = subscribeToKindsMemory(() => {
      heard += 1;
    });
    setKindsMemory({ showUnused: true, favourites: {} });
    stop();
    setKindsMemory({ showUnused: false, favourites: {} });
    expect(heard).toBe(1);
  });

  it('answers the default for what is not JSON', () => {
    localStorage.setItem('kubetower.kinds', '{not json');
    expect(kindsMemory()).toEqual({ showUnused: false, favourites: {} });
  });

  it('drops every member of the wrong type, and keeps the rest', () => {
    expect(readChoice(null)).toEqual({ showUnused: false, favourites: {} });
    expect(readChoice([true])).toEqual({ showUnused: false, favourites: {} });
    expect(readChoice({ showUnused: 'yes', favourites: [] })).toEqual({ showUnused: false, favourites: {} });
    expect(
      readChoice({
        showUnused: true,
        favourites: { prod: ['pods', 7, '', 'pods', 'jobs'], staging: 'pods', dev: [] },
      }),
    ).toEqual({ showUnused: true, favourites: { prod: ['pods', 'jobs'] } });
  });
});

describe('changing the choice', () => {
  it('sets showUnused and keeps the favorites', () => {
    const before = { showUnused: false, favourites: { prod: ['pods'] } };
    expect(withShowUnused(before, true)).toEqual({ showUnused: true, favourites: { prod: ['pods'] } });
  });

  it('marks a favorite per cluster, in the order marked', () => {
    let choice = withFavourite({ showUnused: false, favourites: {} }, 'prod', 'pods', true);
    choice = withFavourite(choice, 'prod', 'jobs', true);
    choice = withFavourite(choice, 'staging', 'pods', true);
    expect(choice.favourites).toEqual({ prod: ['pods', 'jobs'], staging: ['pods'] });
    // Marking again changes nothing.
    expect(withFavourite(choice, 'prod', 'pods', true)).toBe(choice);
  });

  it('unmarks, and drops a cluster left with none', () => {
    const choice = { showUnused: true, favourites: { prod: ['pods', 'jobs'], staging: ['pods'] } };
    expect(withFavourite(choice, 'prod', 'pods', false).favourites).toEqual({ prod: ['jobs'], staging: ['pods'] });
    expect(withFavourite(choice, 'staging', 'pods', false).favourites).toEqual({ prod: ['pods', 'jobs'] });
  });
});

describe('moving a favorite (#471)', () => {
  const choice = { showUnused: true, favourites: { prod: ['pods', 'extra:events', 'jobs', 'secrets'], dev: ['pods', 'jobs'] } };

  it('puts it before or after another, kinds and extras alike, and leaves the other clusters', () => {
    expect(withFavouriteMoved(choice, 'prod', 'jobs', 'pods', 'before').favourites).toEqual({
      prod: ['jobs', 'pods', 'extra:events', 'secrets'],
      dev: ['pods', 'jobs'],
    });
    expect(withFavouriteMoved(choice, 'prod', 'pods', 'secrets', 'after').favourites.prod).toEqual([
      'extra:events',
      'jobs',
      'secrets',
      'pods',
    ]);
    expect(withFavouriteMoved(choice, 'prod', 'extra:events', 'jobs', 'after').favourites.prod).toEqual([
      'pods',
      'jobs',
      'extra:events',
      'secrets',
    ]);
  });

  it('answers the same choice where nothing would move', () => {
    expect(withFavouriteMoved(choice, 'prod', 'jobs', 'extra:events', 'after')).toBe(choice);
    expect(withFavouriteMoved(choice, 'prod', 'jobs', 'jobs', 'before')).toBe(choice);
    expect(withFavouriteMoved(choice, 'prod', 'nodes', 'jobs', 'before')).toBe(choice);
    expect(withFavouriteMoved(choice, 'prod', 'jobs', 'nodes', 'before')).toBe(choice);
    expect(withFavouriteMoved(choice, 'staging', 'jobs', 'pods', 'before')).toBe(choice);
  });
});

describe('a read that failed, asked again', () => {
  it.each([
    ['the capabilities', {}, false],
    ["the server's copy", { '/api/capabilities': { body: { kindPreferences: true } } }, true],
  ])('leaves the choice known: %s', async (_, routes, keeps) => {
    stubFetch(routes);
    const client = createQueryClient();
    const wrapper = ({ children }: { children: ReactNode }): ReactNode =>
      createElement(QueryClientProvider, { client }, children);
    // The read's own state, drawn with the choice: what is asserted of one is
    // asserted of the render where the other is pending again.
    const { result } = renderHook(
      () => {
        const [capabilities, server] = [useCapabilities(), useKindPreferences(keeps)];
        return { read: (keeps ? server : capabilities).status, choice: useKindsChoice('prod') };
      },
      { wrapper },
    );
    await waitFor(() => {
      expect(result.current.read).toBe('error');
    });
    expect(result.current.choice.ready).toBe(true);

    vi.stubGlobal('fetch', () => new Promise<Response>(() => {}));
    void client.refetchQueries({ predicate: (query) => query.state.status === 'error' });
    await waitFor(() => {
      expect(result.current.read).toBe('pending');
    });
    expect(result.current.choice.ready).toBe(true);
    act(() => {
      result.current.choice.toggleFavourite('jobs');
    });
    expect(result.current.choice.favourites).toEqual(['jobs']);
  });
});

describe('a read that has not answered yet', () => {
  it.each([
    ['the capabilities', undefined],
    ["the server's copy", { body: { kindPreferences: true } }],
  ])('leaves the choice unknown, and the stars wait: %s', async (_, capabilities) => {
    stubFetch(capabilities === undefined ? {} : { '/api/capabilities': capabilities });
    const answered = globalThis.fetch;
    vi.stubGlobal('fetch', (input: string, init?: RequestInit) =>
      capabilities !== undefined && input.startsWith('/api/capabilities') ? answered(input, init) : new Promise<Response>(() => {}),
    );
    const client = createQueryClient();
    const wrapper = ({ children }: { children: ReactNode }): ReactNode =>
      createElement(QueryClientProvider, { client }, children);
    const { result } = renderHook(() => ({ keeps: useCapabilities().data?.kindPreferences, choice: useKindsChoice('prod') }), { wrapper });
    if (capabilities !== undefined) {
      await waitFor(() => {
        expect(result.current.keeps).toBe(true);
      });
    }
    expect(result.current.choice.ready).toBe(false);
  });
});
