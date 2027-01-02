import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { ExtensionInfo } from '../../api';
import { KeyboardStack } from '../../keyboard/KeyboardStack';
import { resetKeyboardStack } from '../../keyboard/stack';
import { ExtraTab } from './ExtraTab';

afterEach(() => {
  resetKeyboardStack();
  vi.unstubAllGlobals();
});

const argo: ExtensionInfo = {
  key: 'argocd',
  label: 'Delivery Center',
  enabled: true,
  pinned: false,
  writable: true,
  unavailable: { code: 'not_served', reason: 'Neither applications.argoproj.io nor kustomizations.kustomize.toolkit.fluxcd.io is served on this cluster.' },
  settings: [
    { key: 'list-column', label: 'Show the Argo CD column in the lists', value: true, default: true, kind: 'bool', perCluster: false },
    { key: 'argo-url', label: 'Argo CD URL', value: false, default: false, kind: 'text', text: 'https://argo.prod', perCluster: true },
    { key: 'tool', label: 'Tool', value: false, default: false, kind: 'choice', text: '', perCluster: true, options: [{ value: 'argocd', label: 'Argo CD' }] },
  ],
};
const quiet: ExtensionInfo = { key: 'quiet', label: 'Quiet', enabled: false, pinned: false, writable: true, settings: [] };

function draw(cluster = 'prod') {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter>
        <KeyboardStack>
          <ExtraTab cluster={cluster} clusters={[]} items={[argo, quiet]} />
        </KeyboardStack>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}
const tile = (key: string): HTMLElement => document.querySelector<HTMLElement>(`[data-extra="${key}"]`) as HTMLElement;

describe('Settings > Extra: one switch for every cluster, the picked cluster for the rest', () => {
  it('draws one switch per tile, named by the extension alone, and On or Off for every cluster', () => {
    draw();
    const switches = tile('argocd').querySelectorAll('[role="switch"]');
    expect(switches).toHaveLength(1);
    expect(switches[0]?.getAttribute('aria-label')).toBe('Delivery Center');
    // On and unavailable here: the switch says On, the badge the rest.
    expect(switches[0]?.getAttribute('aria-checked')).toBe('true');
    expect(tile('argocd').querySelector('[data-extra-state]')).toBeNull();
    expect(tile('quiet').querySelector('[data-extra-state="off"] [title]')?.getAttribute('title')).toBe('Off for every cluster');
  });

  it('badges an extension unavailable on the picked cluster, what is missing in its tooltip', () => {
    draw('staging');
    const badge = tile('argocd').querySelector('[data-extra-unavailable="not_served"]');
    expect(badge?.textContent).toBe('Unavailable');
    expect(badge?.querySelector('[title]')?.getAttribute('title')).toBe(`staging: ${argo.unavailable?.reason ?? ''}`);
    expect(tile('quiet').querySelector('[data-extra-unavailable]')).toBeNull();
  });

  it('puts the per-cluster settings under the picked cluster, and the others outside it', () => {
    draw();
    fireEvent.click(tile('argocd').querySelector('[data-extra-edit]') as HTMLElement);
    const dialog = document.querySelector('[role="dialog"]') as HTMLElement;
    const block = dialog.querySelector('[data-extra-cluster-settings="prod"]') as HTMLElement;
    expect(block).not.toBeNull();
    expect(block.querySelector('legend')?.textContent).toBe('prod');
    expect(block.querySelector('[data-extra-setting="argo-url"]')).not.toBeNull();
    expect(block.querySelector('[data-extra-setting="tool"]')).not.toBeNull();
    expect(block.querySelector('[data-extra-setting="list-column"]')).toBeNull();
    // Each per-cluster setting is drawn once, and only in the block.
    for (const key of ['argo-url', 'tool']) {
      const drawn = dialog.querySelectorAll(`[data-extra-setting="${key}"]`);
      expect(drawn).toHaveLength(1);
      expect(block.contains(drawn[0] ?? null)).toBe(true);
    }
    const global = dialog.querySelector('[data-extra-setting="list-column"]');
    expect(global).not.toBeNull();
    expect(block.contains(global)).toBe(false);
  });

  it('has Save wait while it saves, and not refuse the pointer', async () => {
    vi.stubGlobal('fetch', vi.fn(() => new Promise(() => undefined)));
    draw();
    fireEvent.click(tile('argocd').querySelector('[data-extra-edit]') as HTMLElement);
    const save = () => document.querySelector('[role="dialog"] button[type="submit"]') as HTMLElement;
    expect(save().className).not.toContain('cursor-wait');
    fireEvent.change(document.querySelector('[data-extra-setting="argo-url"] input') as HTMLElement, { target: { value: 'https://argo.next' } });
    fireEvent.click(save());
    await waitFor(() => expect(save().textContent).toBe('Saving…'));
    // Above the cursor of what cannot be pressed.
    expect(save().className.split(' ')).toContain('!cursor-wait');
  });

  it('draws no cluster block for an extension whose settings are all for every cluster', () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <KeyboardStack>
            <ExtraTab cluster="prod" clusters={[]} items={[{ ...argo, settings: argo.settings.slice(0, 1) }]} />
          </KeyboardStack>
        </MemoryRouter>
      </QueryClientProvider>,
    );
    fireEvent.click(tile('argocd').querySelector('[data-extra-edit]') as HTMLElement);
    expect(document.querySelector('[data-extra-cluster-settings]')).toBeNull();
    expect(document.querySelector('[data-extra-setting="list-column"]')).not.toBeNull();
  });
});
