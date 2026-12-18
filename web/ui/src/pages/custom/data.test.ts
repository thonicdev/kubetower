import { describe, expect, it } from 'vitest';

import { viewChanges, type CustomManifest } from './data';

function withColumns(columns: string[]): CustomManifest {
  return {
    queries: [],
    kinds: [{ id: 'ingresses', group: 'networking.k8s.io', version: 'v1', resource: 'ingresses' }],
    views: [{ id: 'list', title: 'Ingresses', widget: 'objects', source: 'ingresses', columns }],
  };
}

describe('the changes between two versions of a custom extra', () => {
  it('leaves an objects view with the same columns unmarked, whatever array holds them', () => {
    const before = withColumns(['value:.spec.ingressClassName', 'count:.spec.rules']);
    const after = withColumns(['value:.spec.ingressClassName', 'count:.spec.rules']);
    expect(after.views[0]?.columns).not.toBe(before.views[0]?.columns);
    expect(viewChanges(before, after).changed.size).toBe(0);
  });

  it('marks an objects view whose columns changed', () => {
    const before = withColumns(['value:.spec.ingressClassName']);
    const after = withColumns(['value:.spec.ingressClassName', 'count:.spec.rules']);
    expect(viewChanges(before, after).changed.get('list')).toEqual(['columns']);
  });
});
