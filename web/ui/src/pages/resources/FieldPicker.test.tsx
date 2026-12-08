import { QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { FieldTree } from '../../api';
import { createQueryClient } from '../../query/client';
import { defaultHeading, narrowTree, rendersFor } from './customColumns';
import { FieldPicker } from './FieldPicker';

/**
 * The field picker (#232): the tree the server read (names, types, presence -
 * never a value), a search, the renderings a field offers, its heading, a CRD's
 * printer columns in one click, and a preview of a few cells, never of a
 * Secret.
 */

const CONTAINERS = '.spec.template.spec.containers';

const DEPLOYMENTS: FieldTree = {
  kind: 'deployments',
  sampled: 6,
  of: 6,
  fields: [
    {
      name: 'spec',
      path: '.spec',
      type: 'object',
      seen: 6,
      children: [
        { name: 'replicas', path: '.spec.replicas', type: 'integer', seen: 6 },
        {
          name: 'template',
          path: '.spec.template',
          type: 'object',
          seen: 6,
          children: [
            {
              name: 'spec',
              path: '.spec.template.spec',
              type: 'object',
              seen: 6,
              children: [
                {
                  name: 'containers',
                  path: CONTAINERS,
                  type: 'array',
                  seen: 6,
                  children: [
                    { name: 'imagePullPolicy', path: `${CONTAINERS}[*].imagePullPolicy`, type: 'string', seen: 6 },
                    { name: 'env', path: `${CONTAINERS}[*].env`, type: 'array', seen: 5 },
                    { name: 'readinessProbe', path: `${CONTAINERS}[*].readinessProbe`, type: 'object', seen: 4 },
                  ],
                },
              ],
            },
          ],
        },
      ],
    },
  ],
};

const CERTIFICATES: FieldTree = {
  kind: 'certificates.cert-manager.io',
  sampled: 3,
  of: 3,
  fields: [{ name: 'spec', path: '.spec', type: 'object', seen: 3, children: [] }],
  printerColumns: [
    { name: 'Ready', jsonPath: '.status.conditions[?(@.type=="Ready")].status', type: 'string', priority: 0, shown: true },
    { name: 'Issuer', jsonPath: '.spec.issuerRef.name', type: 'string', priority: 1, shown: false },
  ],
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

/** Serves the tree, and a preview's three cells when one is asked for. */
function serve(tree: FieldTree): string[] {
  const asked: string[] = [];
  vi.stubGlobal('fetch', (input: RequestInfo | URL) => {
    const address = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
    asked.push(address);
    const preview = new URL(address, 'http://console.example').searchParams.get('preview');
    const data: FieldTree =
      preview === null
        ? tree
        : {
            ...tree,
            preview: [
              { name: 'ledger-api', namespace: 'payments', text: 'IfNotPresent' },
              { name: 'cart', namespace: 'shop-prod', text: 'Always' },
            ],
          };
    return Promise.resolve(
      new Response(JSON.stringify({ state: 'ok', data }), { status: 200, headers: { 'Content-Type': 'application/json' } }),
    );
  });
  return asked;
}

function mount(kind = 'deployments', existing: readonly string[] = []) {
  const onAdd = vi.fn();
  const onClose = vi.fn();
  render(
    <QueryClientProvider client={createQueryClient()}>
      <FieldPicker
        cluster="prod"
        kind={kind}
        label="Deployments"
        namespaces={[]}
        existing={new Set(existing)}
        onAdd={onAdd}
        onClose={onClose}
      />
    </QueryClientProvider>,
  );
  return { onAdd, onClose };
}

const field = (path: string): HTMLElement => {
  const found = document.querySelector(`[data-field="${path}"]`);
  if (!(found instanceof HTMLElement)) throw new Error(`no field ${path}`);
  return found;
};

describe('the field picker', () => {
  it('finds a field by its name and marks one some objects lack', async () => {
    serve(DEPLOYMENTS);
    mount();
    await waitFor(() => {
      expect(document.querySelector('[data-sampled]')?.textContent).toBe('6/6');
    });
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search fields' }), { target: { value: 'probe' } });
    const probe = field(`${CONTAINERS}[*].readinessProbe`);
    expect(probe.querySelector('mark')?.textContent).toBe('Probe');
    const seen = probe.parentElement?.querySelector('[data-seen]');
    expect(seen?.textContent).toBe('4/6');
    expect(seen?.className).toContain('text-warn');
    expect(document.querySelector(`[data-field="${CONTAINERS}[*].imagePullPolicy"]`)).toBeNull();
  });

  it('offers what a field can be drawn as, the others greyed, and adds it under its heading', async () => {
    serve(DEPLOYMENTS);
    const { onAdd } = mount();
    await waitFor(() => {
      expect(document.querySelector('[data-sampled]')).not.toBeNull();
    });
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search fields' }), { target: { value: 'pull' } });
    fireEvent.click(field(`${CONTAINERS}[*].imagePullPolicy`));
    expect(document.querySelector('[data-chosen-path]')?.textContent).toBe(`${CONTAINERS}[*].imagePullPolicy`);
    const radio = (render: string) => document.querySelector(`[data-render="${render}"] input`) as HTMLInputElement;
    expect(radio('value').checked).toBe(true);
    expect(radio('count').disabled).toBe(true);
    expect(radio('present').disabled).toBe(false);
    expect(radio('per-container').disabled).toBe(false);
    const heading = screen.getByRole('textbox', { name: 'Heading' });
    expect((heading as HTMLInputElement).value).toBe('imagePullPolicy');
    fireEvent.change(heading, { target: { value: 'Pull policy' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add column' }));
    expect(onAdd).toHaveBeenCalledWith({ render: 'value', path: `${CONTAINERS}[*].imagePullPolicy` }, 'Pull policy');

    // A list offers Count, and its heading defaults to its own name.
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search fields' }), { target: { value: 'env' } });
    fireEvent.click(field(`${CONTAINERS}[*].env`));
    expect(radio('count').checked).toBe(true);
    expect(radio('value').disabled).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: 'Add column' }));
    expect(onAdd).toHaveBeenLastCalledWith({ render: 'count', path: `${CONTAINERS}[*].env` }, 'env');
  });

  it('previews a few cells of the chosen field', async () => {
    const asked = serve(DEPLOYMENTS);
    mount();
    await waitFor(() => {
      expect(document.querySelector('[data-sampled]')).not.toBeNull();
    });
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search fields' }), { target: { value: 'pull' } });
    fireEvent.click(field(`${CONTAINERS}[*].imagePullPolicy`));
    await waitFor(() => {
      expect(document.querySelector('[data-preview]')?.textContent).toContain('IfNotPresent');
    });
    expect(asked.some((one) => one.includes('preview=value%3A'))).toBe(true);
  });

  it('never asks for a Secret’s cells', async () => {
    const asked = serve({ kind: 'secrets', sampled: 1, of: 1, fields: [{ name: 'type', path: '.type', type: 'string', seen: 1 }] });
    mount('secrets');
    await waitFor(() => {
      expect(document.querySelector('[data-sampled]')).not.toBeNull();
    });
    fireEvent.click(field('.type'));
    expect(document.querySelector('[data-chosen-path]')).not.toBeNull();
    expect(asked.every((one) => !one.includes('preview='))).toBe(true);
    expect(document.querySelector('[data-preview]')).toBeNull();
  });

  it('lists a CRD’s printer columns first: shown ones ticked, a wide one added in one click', async () => {
    serve(CERTIFICATES);
    const { onAdd } = mount('certificates.cert-manager.io');
    await waitFor(() => {
      expect(document.querySelector('[data-printer-columns]')).not.toBeNull();
    });
    const section = document.querySelector('[data-printer-columns]') as HTMLElement;
    const rows = within(section).getAllByRole('listitem');
    expect(rows[0]?.querySelector('[data-printer-shown]')).not.toBeNull();
    expect(rows[1]?.textContent).toContain('wide');
    fireEvent.click(within(rows[1] as HTMLElement).getByRole('button', { name: 'Add' }));
    expect(onAdd).toHaveBeenCalledWith({ render: 'value', path: '.spec.issuerRef.name' }, 'Issuer');
    // Added: ticked in place.
    expect(rows[1]?.querySelector('[data-printer-shown]')).not.toBeNull();
  });

  it('will not add a column the table already has', async () => {
    serve(DEPLOYMENTS);
    mount('deployments', [`f:present:${CONTAINERS}[*].readinessProbe`]);
    await waitFor(() => {
      expect(document.querySelector('[data-sampled]')).not.toBeNull();
    });
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search fields' }), { target: { value: 'readiness' } });
    fireEvent.click(field(`${CONTAINERS}[*].readinessProbe`));
    expect((screen.getByRole('button', { name: 'Add column' }) as HTMLButtonElement).disabled).toBe(true);
  });
});

describe('what a field can be', () => {
  it('names a field by its last segment, or the key a bracket names', () => {
    expect(defaultHeading(`${CONTAINERS}[*].imagePullPolicy`)).toBe('imagePullPolicy');
    expect(defaultHeading('.status.conditions[?(@.type=="Ready")].status')).toBe('status');
    expect(defaultHeading(".metadata.labels['app\\.kubernetes\\.io/name']")).toBe('app.kubernetes.io/name');
  });

  it('offers per container only to a scalar under a list', () => {
    expect(rendersFor({ type: 'string', path: '.spec.nodeName' })).toEqual(['value', 'present']);
    expect(rendersFor({ type: 'map', path: '.metadata.labels' })).toEqual(['count', 'present']);
    expect(rendersFor({ type: 'object', path: `${CONTAINERS}[*].readinessProbe` })).toEqual(['present']);
  });

  it('keeps the ancestors of a match', () => {
    const narrowed = narrowTree(DEPLOYMENTS.fields, 'replicas');
    expect(narrowed).toHaveLength(1);
    expect(narrowed[0]?.children?.map((one) => one.name)).toEqual(['replicas']);
  });
});
