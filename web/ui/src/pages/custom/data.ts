import { useMutation, useQuery, useQueryClient, type UseMutationResult, type UseQueryResult } from '@tanstack/react-query';
import { useState } from 'react';

import { ApiError, asValue, request, useCapabilities, type ValueResult } from '../../api';
import type { ValueEnvelopeWire } from '../../api/envelope';
import type { components } from '../../api/schema';

/**
 * The custom extras (`/api/extras/custom`): declarative manifests the person
 * reviews, installs, turns off and removes in Settings › Extra, each view
 * drawn by the console (`/api/c/{cluster}/extras/custom/{id}/views/{view}`).
 * The desktop's alone: under the server profile every address answers 404,
 * and `useCustomExtras` then answers `null`, so nothing of them is drawn.
 */

type Schemas = components['schemas'];

export type CustomExtra = Schemas['CustomExtra'];
export type CustomManifest = Schemas['CustomManifest'];
export type CustomDiff = Schemas['CustomDiff'];
export type CustomView = Schemas['CustomView'];
export type CustomViewDecl = Schemas['CustomViewDecl'];
export type CustomSeries = Schemas['CustomSeries'];

export const customExtrasKey = ['custom-extras'] as const;

const BASE = '/api/extras/custom';
/** Where a manifest from a file is kept for review (`proposeCustomExtra`). */
const PROPOSALS = `${BASE}/proposals`;
/** The skill the console ships for an assistant (`downloadCustomExtraSkill`). */
export const SKILL_PATH = `${BASE}/skill`;

function one(id: string): string {
  return `${BASE}/${encodeURIComponent(id)}`;
}

/** The custom extras, or `null` where the console has none to offer (404). */
export async function getCustomExtras(signal?: AbortSignal): Promise<CustomExtra[] | null> {
  try {
    const list = await request<Schemas['CustomExtraList']>(BASE, signal ? { signal } : {});
    return list.items;
  } catch (error) {
    if (error instanceof ApiError && error.status === 404) return null;
    throw error;
  }
}

/** The custom extras; never asked where the console says it is shared: the
 *  server profile has no store, and its 404 would be an error in every
 *  visit's browser console. Asked only once the capabilities have answered,
 *  so a deep link opened cold on a shared console asks nothing; where they
 *  could not be read, asked anyway, as nothing says the console is shared. */
export function useCustomExtras(): UseQueryResult<CustomExtra[] | null> {
  const capabilities = useCapabilities();
  const known = capabilities.data !== undefined || capabilities.isError;
  const shared = capabilities.data?.mode === 'shared';
  return useQuery({
    queryKey: customExtrasKey,
    queryFn: ({ signal }) => getCustomExtras(signal),
    retry: false,
    enabled: known && !shared,
  });
}

/** What the four writes do. */
export type CustomAct =
  | { act: 'propose'; manifest: unknown }
  | { act: 'install'; id: string; version: string; sha256: string }
  | { act: 'enable'; id: string; enabled: boolean }
  | { act: 'remove'; id: string; version: string };

export function customWrite(act: CustomAct): Promise<CustomExtra | undefined> {
  switch (act.act) {
    case 'propose':
      return request<CustomExtra>(PROPOSALS, { method: 'POST', body: act.manifest });
    case 'install':
      return request<CustomExtra>(`${one(act.id)}/install`, {
        method: 'POST',
        body: { version: act.version, sha256: act.sha256 },
      });
    case 'enable':
      return request<CustomExtra>(`${one(act.id)}/enabled`, { method: 'PUT', body: { enabled: act.enabled } });
    case 'remove':
      return request<undefined>(`${one(act.id)}/${encodeURIComponent(act.version)}`, { method: 'DELETE' });
  }
}

/** One write; the list and every cluster's menu are read again after it. */
export function useCustomWrite(): UseMutationResult<CustomExtra | undefined, Error, CustomAct> {
  const cache = useQueryClient();
  return useMutation({
    mutationFn: customWrite,
    onSettled: async () => {
      await Promise.all([
        cache.invalidateQueries({ queryKey: customExtrasKey }),
        cache.invalidateQueries({ queryKey: ['nav'] }),
        cache.invalidateQueries({ queryKey: ['custom-view'] }),
      ]);
    },
  });
}

export const customViewKey = (cluster: string, id: string, view: string) => ['custom-view', cluster, id, view] as const;

/** A view is drawn again on the lists' pace. */
const REFRESH_MS = 30_000;

/** A short id for one opening of a view: its audit record is kept once per
 *  opening, so a view opened again is recorded again. */
function newOpening(): string {
  return Math.random().toString(36).slice(2, 12) || '0';
}

export function useCustomView(cluster: string, id: string, view: string): UseQueryResult<ValueResult<CustomView>> {
  const [opening] = useState(newOpening);
  return useQuery({
    queryKey: customViewKey(cluster, id, view),
    queryFn: async ({ signal }) =>
      asValue(
        await request<ValueEnvelopeWire<CustomView>>(
          `/api/c/${encodeURIComponent(cluster)}/extras/custom/${encodeURIComponent(id)}/views/${encodeURIComponent(view)}?opening=${opening}`,
          { signal },
        ),
      ),
    refetchInterval: REFRESH_MS,
    retry: false,
  });
}

/** The first twelve characters of a sha256, as the card draws it. */
export function shortHash(sha256: string): string {
  return sha256.slice(0, 12);
}

/** The state a card shows, by the list's word. */
export type ShownState = 'active' | 'disabled' | 'to review' | 'modified' | 'missing' | 'invalid';

export function shownState(extra: CustomExtra): ShownState {
  return extra.state === 'review' ? 'to review' : extra.state;
}

/** The starting prompt "New extra with Claude" copies. */
export const STARTING_PROMPT = [
  'Write a KubeTower custom extra for this cluster.',
  'It is one manifest.json: id, name, version, contract 1, the Prometheus queries and Kubernetes kinds it reads,',
  'and its views (timeseries, value, table or objects). Read-only, no code.',
  'Check every query against the cluster first, then propose the manifest to the console for my review.',
].join(' ');

/** The local day of an instant, `YYYY-MM-DD`; the text itself when it does not read. */
export function dayOf(iso: string): string {
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return iso;
  const two = (n: number): string => String(n).padStart(2, '0');
  return `${String(at.getFullYear())}-${two(at.getMonth() + 1)}-${two(at.getDate())}`;
}

/** A manifest that declares nothing: the installed version when its file
 *  cannot be read, so that, as the server's difference does, everything the
 *  update declares counts as added. */
export const NO_MANIFEST: CustomManifest = { queries: [], kinds: [], views: [] };

/** The fields of a view, other than its id, an update can change. */
const VIEW_FIELDS = ['title', 'widget', 'source', 'columns', 'labelSelector'] as const;

/** What an update does to the views, matched by id: the ones it adds, the
 *  ones it keeps but changes (with the fields that changed), the ones it
 *  drops. `before` undefined is no installed version: nothing is marked. */
export function viewChanges(
  before: CustomManifest | undefined,
  after: CustomManifest | undefined,
): { added: ReadonlySet<string>; changed: ReadonlyMap<string, string[]>; removed: CustomViewDecl[] } {
  if (before === undefined || after === undefined) return { added: new Set(), changed: new Map(), removed: [] };
  const had = new Map(before.views.map((view) => [view.id, view]));
  const has = new Set(after.views.map((view) => view.id));
  const added = new Set<string>();
  const changed = new Map<string, string[]>();
  for (const view of after.views) {
    const old = had.get(view.id);
    if (old === undefined) {
      added.add(view.id);
      continue;
    }
    const fields = VIEW_FIELDS.filter((field) => JSON.stringify(old[field] ?? null) !== JSON.stringify(view[field] ?? null));
    if (fields.length > 0) changed.set(view.id, fields);
  }
  return { added, changed, removed: before.views.filter((view) => !has.has(view.id)) };
}
