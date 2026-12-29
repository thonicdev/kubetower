import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import CollectorStatus from './CollectorStatus';
import type { CollectorState } from './data';
import { CollectorNotice, checkCommand, installCommand, shellWord, sourceTokens } from './InstallCollector';
import { kubecron } from './index';

afterEach(() => {
  vi.unstubAllGlobals();
});

function stub(bodies: unknown[]): string[] {
  const asked: string[] = [];
  vi.stubGlobal('fetch', (input: RequestInfo | URL) => {
    const path = String(typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url);
    asked.push(path);
    const body = bodies[Math.min(asked.length - 1, bodies.length - 1)];
    return Promise.resolve(new Response(JSON.stringify(body), { headers: { 'Content-Type': 'application/json' } }));
  });
  return asked;
}

function mount(revision = 0) {
  const client = new QueryClient();
  const view = render(
    <QueryClientProvider client={client}>
      <CollectorStatus cluster="prod" revision={revision} />
    </QueryClientProvider>,
  );
  return {
    rerender: (next: number) =>
      view.rerender(
        <QueryClientProvider client={client}>
          <CollectorStatus cluster="prod" revision={next} />
        </QueryClientProvider>,
      ),
  };
}

describe("KubeCron's diagnosis in its Settings tile", () => {
  it('is what the extension hands the tile', () => {
    expect(kubecron.SettingsStatus).toBeDefined();
  });

  it('draws each step with where its value came from, and reads again after a save', async () => {
    const asked = stub([
      {
        collector: {
          state: 'unusable',
          detail: 'the collector at kubecron/kubecron refused the token from Secret kubecron/kubecron-api (401)',
          checks: [
            { step: 'collector', state: 'ok', detail: 'the collector\'s Service kubecron/kubecron, set for this cluster in Settings', source: 'setting' },
            { step: 'secret', state: 'ok', detail: 'the token\'s Secret kubecron/kubecron-api, key api-token, the default', source: 'default' },
            { step: 'reach', state: 'ok', detail: 'the collector at kubecron/kubecron answers' },
            { step: 'token', state: 'refused', detail: 'the collector at kubecron/kubecron refused the token from Secret kubecron/kubecron-api (401)' },
          ],
        },
      },
      { collector: { state: 'ok', where: 'kubecron/kubecron', checks: [] } },
    ]);
    const view = mount(0);
    await waitFor(() => {
      expect(document.querySelector('[data-collector-status="unusable"]')).not.toBeNull();
    });
    expect(asked[0]).toBe('/x/prod/kubecron/status');
    expect(document.querySelector('[data-check="token"]')?.getAttribute('data-check-state')).toBe('refused');
    expect(document.querySelector('[data-check="collector"] [data-check-source]')?.textContent).toContain('setting');
    // Short labels on screen; each sentence in a tooltip.
    const headline = document.querySelector('[data-collector-headline]');
    expect(headline?.firstChild?.textContent).toBe('Collector: not read');
    expect(headline?.getAttribute('title')).toBe('The collector at kubecron/kubecron refused the token from Secret kubecron/kubecron-api (401).');
    const token = document.querySelector('[data-check="token"]');
    expect(token?.querySelector('[data-check-value]')?.textContent).toBe('refused');
    expect(token?.getAttribute('title')).toBe('The collector at kubecron/kubecron refused the token from Secret kubecron/kubecron-api (401).');
    expect(document.querySelector('[data-check="reach"] [data-check-value]')?.textContent).toBe('ok');
    view.rerender(1);
    expect(await screen.findByText('Collector: kubecron/kubecron')).toBeTruthy();
    expect(asked).toHaveLength(2);
  });

  it('says a read-only cluster in a short label, the sentence in its tooltip', async () => {
    const reach = 'the cluster is marked read-only, so no port-forward to the collector at kubecron/kubecron:8080 is opened';
    stub([{ collector: { state: 'unusable', detail: reach, checks: [{ step: 'reach', state: 'read_only', detail: reach }] } }]);
    mount();
    const headline = await screen.findByText('Collector: read-only cluster');
    expect(headline.getAttribute('title')).toContain('The cluster is marked read-only');
    expect(document.querySelector('[data-check="reach"] [data-check-value]')?.textContent).toBe('read-only cluster');
    expect(document.querySelector('[data-check="reach"] [data-check-mark]')?.getAttribute('title')).toBe('Read-only cluster: prod');
  });

  it('says how the collector was reached in short tokens, the sentence in its tooltip', async () => {
    stub([
      {
        collector: {
          state: 'ok',
          via: 'configuration',
          where: 'ops/cron',
          source: 'the collector at ops/cron, set for this cluster in Settings, read with the token from Secret ops/cron-api',
          checks: [
            { step: 'collector', state: 'ok', detail: 'the collector at ops/cron', value: 'ops/cron', source: 'setting' },
            { step: 'secret', state: 'ok', detail: "the token's Secret ops/cron-api", value: 'ops/cron-api', source: 'default' },
          ],
        },
      },
    ]);
    mount();
    expect(await screen.findByText('Collector: ops/cron')).toBeTruthy();
    const from = document.querySelector('[data-collector-source]');
    expect(from?.firstChild?.textContent).toBe('configured · ops/cron · token ops/cron-api');
    expect(from?.getAttribute('title')).toBe('The collector at ops/cron, set for this cluster in Settings, read with the token from Secret ops/cron-api.');
  });

  it('names several labelled collectors as the KubeCron page does', async () => {
    const several: CollectorState = {
      state: 'unusable',
      detail: '2 Services are labeled kubecron.io/collector=true (a/kubecron, b/kubecron), and none is chosen',
      candidates: ['a/kubecron', 'b/kubecron'],
      checks: [{ step: 'collector', state: 'several', detail: '2 Services are labeled kubecron.io/collector=true', source: 'default' }],
    };
    stub([{ collector: several }]);
    mount();
    await waitFor(() => {
      expect(document.querySelector('[data-collector-headline]')).not.toBeNull();
    });
    const tile = document.querySelector('[data-collector-headline]')?.firstChild?.textContent;
    render(
      <MemoryRouter>
        <CollectorNotice cluster="prod" state={several} />
      </MemoryRouter>,
    );
    const page = document.querySelector('[data-collector-line]')?.firstChild?.textContent;
    expect(tile).toBe('Collector: several · a/kubecron, b/kubecron');
    expect(page).toBe(tile);
  });

  it('holds the install and check commands for the cluster, each to copy, and the project', async () => {
    stub([{ collector: { state: 'absent', detail: 'no KubeCron collector runs in this cluster' } }]);
    mount();
    expect(await screen.findByText('No collector')).toBeTruthy();
    const command = (name: string) => document.querySelector(`[data-command="${name}"] pre`)?.textContent ?? '';
    expect(command('install')).toBe(installCommand('prod'));
    expect(command('install')).toContain('--set mode=server');
    expect(command('install')).toContain('--kube-context prod');
    expect(command('install')).toContain('--set-string clusterID=prod');
    expect(command('check')).toBe('kubectl --context prod get svc -A -l kubecron.io/collector=true');
    expect(screen.getByRole('button', { name: 'Copy the install command' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Copy the check command' })).toBeTruthy();
    expect(screen.getByRole('link', { name: 'github.com/schmitech-fr/kubecron (opens a new tab)' }).getAttribute('href')).toBe('https://github.com/schmitech-fr/kubecron');
    expect(document.querySelector('img')).toBeNull();
  });

  it('offers no install where a collector is read', async () => {
    stub([{ collector: { state: 'ok', where: 'kubecron/kubecron', checks: [] } }]);
    mount();
    expect(await screen.findByText('Collector: kubecron/kubecron')).toBeTruthy();
    expect(document.querySelector('pre')).toBeNull();
  });

  it('names the context as one shell word, and none from inside the cluster', () => {
    expect(shellWord('arn:aws:eks:eu-west-3:1234:cluster/shop')).toBe('arn:aws:eks:eu-west-3:1234:cluster/shop');
    expect(checkCommand('my cluster; id')).toContain("--context 'my cluster; id' get svc");
    expect(shellWord("it's")).toBe("'it'\\''s'");
    expect(checkCommand('in-cluster')).toBe('kubectl get svc -A -l kubecron.io/collector=true');
    expect(installCommand('in-cluster')).not.toContain('--kube-context');
  });

  it('names the cluster to Helm as it is, whatever is in its name', () => {
    const id = (cluster: string) => /--set-string clusterID=(.*) \\$/m.exec(installCommand(cluster))?.[1];
    expect(id('arn:aws:eks:eu-west-3:1234:cluster/shop')).toBe('arn:aws:eks:eu-west-3:1234:cluster/shop');
    expect(id('a,b')).toBe("'a\\,b'");
    expect(id('DOM\\user')).toBe("'DOM\\\\user'");
    expect(id('{x}')).toBe("'\\{x}'");
  });

  it('offers no install where the settings for it cannot be used', async () => {
    stub([{ collector: { state: 'misconfigured', detail: 'not <namespace>/<service>' } }]);
    mount();
    expect(await screen.findByText('Collector: invalid settings')).toBeTruthy();
    expect(document.querySelector('pre')).toBeNull();
  });

  it('says a collector found and not asked as such, never as read', async () => {
    stub([
      {
        collector: {
          state: 'ok',
          detail: 'There is no CronJob here this console may show, so the collector was not asked.',
          checks: [{ step: 'collector', state: 'ok', detail: "the collector's Service ops/cron", value: 'ops/cron' }],
        },
      },
    ]);
    mount();
    const headline = await screen.findByText('Collector: ops/cron · not asked');
    expect(headline.className).not.toContain('text-ok');
    expect(headline.getAttribute('title')).toContain('was not asked');
  });

  it('rechecks on request', async () => {
    const asked = stub([{ collector: { state: 'absent', detail: 'no KubeCron collector runs in this cluster' } }]);
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Recheck' }));
    await waitFor(() => {
      expect(asked).toHaveLength(2);
    });
  });
});

describe('the one line a collector that is not read is said in', () => {
  const line = (state: CollectorState): string | undefined => {
    render(
      <MemoryRouter>
        <CollectorNotice cluster="prod" state={state} />
      </MemoryRouter>,
    );
    return document.querySelector('[data-collector-line]')?.firstChild?.textContent ?? undefined;
  };
  const secret = {
    step: 'secret',
    state: 'missing',
    detail: "the token's Secret ops/kubecron-api, the default, was not found; none is sent",
    value: 'ops/kubecron-api',
  } as const;

  it('never blames a step that stopped nothing', () => {
    const detail = 'the collector at ops/cron answered 500';
    const reach = { step: 'reach', state: 'ok', detail: 'the collector at ops/cron answers' } as const;
    expect(line({ state: 'unusable', detail, checks: [secret, reach] })).toBe(`Collector: not read · ${detail}`);
  });

  it('names the step that stopped it, after one that did not', () => {
    const detail = 'its Service ops/cron exposes no port';
    const stop = { step: 'collector', state: 'failed', detail, value: 'ops/cron' } as const;
    expect(line({ state: 'unusable', detail, checks: [secret, stop] })).toBe('Collector: not read · Collector ops/cron · failed');
  });

  it('says none the person may list apart from none', () => {
    const detail = 'no Service you may list is labeled kubecron.io/collector=true';
    expect(line({ state: 'absent', detail, checks: [{ step: 'collector', state: 'unlisted', detail }] })).toBe('No collector you may list');
  });

  it('names the variable a shared console needs', () => {
    const detail = 'KT_KUBECRON_COLLECTOR is not set';
    const unset = { step: 'collector', state: 'unset', detail, value: 'KT_KUBECRON_COLLECTOR' } as const;
    expect(line({ state: 'absent', detail, checks: [unset] })).toBe('Collector: KT_KUBECRON_COLLECTOR not set');
  });

  it('says a state it does not know as not read, never as nothing', () => {
    expect(line({ state: 'resting', detail: 'the collector rests' } as unknown as CollectorState)).toBe(
      'Collector: not read · the collector rests',
    );
  });
});

describe("the collector's source tokens", () => {
  const collector = { step: 'collector', state: 'ok', detail: 'the collector at ops/cron', value: 'ops/cron' } as const;

  it('reads an empty where as missing and falls back to the collector check', () => {
    expect(sourceTokens({ state: 'ok', via: 'label', where: '', checks: [collector] })).toBe('by label · ops/cron');
  });

  it('draws no token for a Secret whose value is empty, and no trailing space', () => {
    const tokens = sourceTokens({
      state: 'ok',
      via: 'configuration',
      where: 'ops/cron',
      checks: [collector, { step: 'secret', state: 'ok', detail: "the token's Secret", value: '' }],
    });
    expect(tokens).toBe('configured · ops/cron');
  });

  it('is empty, never a placeholder word, where the route named nothing', () => {
    expect(sourceTokens({ state: 'unusable', where: '', checks: [] })).toBe('');
  });

  it('reads an empty where on a working collector as read', async () => {
    stub([{ collector: { state: 'ok', detail: 'the collector answers', where: '', checks: [] } }]);
    mount();
    expect(await screen.findByText('Collector: read')).toBeDefined();
  });

  it('draws no source line where there is no token', async () => {
    stub([{ collector: { state: 'unusable', detail: 'not read', source: 'the default', checks: [] } }]);
    mount();
    await waitFor(() => {
      expect(document.querySelector('[data-collector-status="unusable"]')).not.toBeNull();
    });
    expect(document.querySelector('[data-collector-source]')).toBeNull();
  });
});
