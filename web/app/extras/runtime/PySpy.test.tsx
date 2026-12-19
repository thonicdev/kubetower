import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { layout } from './FlameGraph';
import { PythonFlame, PythonStacks } from './PySpy';
import type { FlameNode, PyStacks, ToolboxPlan } from './data';

const POD = '/x/kind/runtime/pod/shop/py-0/app';

function stub(replies: Record<string, { status?: number; body: unknown }[]>): string[] {
  const asked: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
      const call = `${init?.method ?? 'GET'} ${url}`;
      asked.push(call);
      const queue = replies[call];
      const reply = queue !== undefined && queue.length > 1 ? queue.shift() : queue?.[0];
      if (reply === undefined) return Promise.resolve(new Response(`no stub for ${call}`, { status: 599 }));
      const problem = (reply.status ?? 200) >= 400;
      return Promise.resolve(
        new Response(JSON.stringify(reply.body), {
          status: reply.status ?? 200,
          headers: { 'Content-Type': problem ? 'application/problem+json' : 'application/json' },
        }),
      );
    }),
  );
  return asked;
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

const target = { cluster: 'kind', namespace: 'shop', name: 'py-0', container: 'app', readOnly: false };

const stacks: PyStacks = {
  processes: [
    { pid: 1, parent: 0, threads: 1 },
    { pid: 8, parent: 1, threads: 2 },
    { pid: 9, parent: 1, threads: 2, problem: 'process_gone', detail: 'Failed to get process executable name.' },
  ],
  threads: 5,
  more: false,
  scope: '1',
  groups: [
    {
      count: 2,
      active: true,
      ownsGil: true,
      threads: ['MainThread'],
      pids: [8, 9],
      frames: [
        { name: 'render', file: 'shop/views.py', path: '/app/shop/views.py', line: 42 },
        { name: 'handle', file: 'gunicorn/workers/sync.py', path: '/usr/lib/gunicorn/workers/sync.py', line: 136 },
      ],
    },
    { count: 1, active: false, ownsGil: false, threads: ['MainThread'], pids: [1], frames: [{ name: 'sleep', file: 'arbiter.py', path: '/x/arbiter.py', line: 357 }] },
  ],
};

const plan: ToolboxPlan = {
  image: 'ghcr.io/thonicdev/kubetower-tools@sha256:' + 'ab'.repeat(32),
  target: 'app',
  purpose: 'python',
  reused: false,
  planned: true,
  user: 0,
  group: 0,
  capabilities: ['SYS_PTRACE'],
  until: '2026-12-08T12:05:00Z',
  headroomMiB: 300,
  budgetMiB: 64,
  stays: true,
};

const needsTools = { status: 409, body: { code: 'needs_tools', message: 'No tool container runs beside this container.' } };

describe('the stacks', () => {
  it('reads nothing until Read, then groups the threads by stack, running first', async () => {
    const asked = stub({ [`POST ${POD}/python/stacks`]: [{ body: stacks }] });
    const { container } = render(<PythonStacks {...target} />);
    expect(asked).toEqual([]);
    fireEvent.click(container.querySelector('[data-python-stacks-read]') as HTMLButtonElement);
    await waitFor(() => {
      expect(container.querySelectorAll('[data-python-stack]')).toHaveLength(2);
    });
    const rows = [...container.querySelectorAll('[data-python-stack]')];
    expect(rows[0]?.getAttribute('data-python-stack')).toBe('active');
    expect(rows[0]?.textContent).toContain('render (shop/views.py:42)');
    expect(rows[0]?.textContent).toContain('GIL');
    expect(rows[0]?.textContent).toContain('2 processes');
    expect(container.textContent).toContain('5 threads');
    expect(container.querySelector('[data-python-unread]')?.textContent).toBe('1 unread');
    expect(asked).toEqual([`POST ${POD}/python/stacks`]);
  });

  it('adds the tool container only after its plan, as root with SYS_PTRACE, then reads', async () => {
    const asked = stub({
      [`POST ${POD}/python/stacks`]: [needsTools, { body: stacks }],
      [`POST ${POD}/toolbox?purpose=python`]: [{ body: plan }],
      [`POST ${POD}/toolbox?purpose=python&confirm=confirm`]: [{ body: { ...plan, planned: false, name: 'kt-tools-python-abcde' } }],
    });
    const { container } = render(<PythonStacks {...target} />);
    fireEvent.click(container.querySelector('[data-python-stacks-read]') as HTMLButtonElement);
    await waitFor(() => {
      expect(container.querySelector('[data-jvm-tools-plan]')).not.toBeNull();
    });
    expect(container.querySelector('[data-jvm-tools-plan]')?.textContent).toContain('0:0');
    expect(container.querySelector('[data-jvm-tools-plan]')?.textContent).toContain('SYS_PTRACE');
    const root = [...container.querySelectorAll('[data-jvm-tools-plan] [data-tone="warn"]')].map((pill) => pill.textContent);
    expect(root).toContain('root');
    expect(asked).not.toContain(`POST ${POD}/toolbox?purpose=python&confirm=confirm`);
    fireEvent.click(container.querySelector('[data-jvm-tools-add]') as HTMLButtonElement);
    await waitFor(() => {
      expect(container.querySelectorAll('[data-python-stack]')).toHaveLength(2);
    });
    expect(asked).toEqual([
      `POST ${POD}/python/stacks`,
      `POST ${POD}/toolbox?purpose=python`,
      `POST ${POD}/toolbox?purpose=python&confirm=confirm`,
      `POST ${POD}/python/stacks`,
    ]);
  });

  it.each([
    ['ptrace_denied', 403, 'The kernel refused py-spy the process: ptrace_scope 3.'],
    ['python_unsupported', 422, 'py-spy cannot read this Python.'],
    ['pod_security', 403, "Refused by the namespace's Pod Security level: baseline."],
    ['runs_as_non_root', 409, 'The pod runs as non-root; this tool runs as root.'],
    ['no_python_process', 404, 'No Python process runs in this container.'],
  ])('says %s in one line', async (code, status, message) => {
    stub({ [`POST ${POD}/python/stacks`]: [{ status, body: { code, message } }] });
    const { container } = render(<PythonStacks {...target} />);
    fireEvent.click(container.querySelector('[data-python-stacks-read]') as HTMLButtonElement);
    await waitFor(() => {
      expect(container.querySelector(`[data-python-failure="${code}"]`)?.textContent).toBe(message);
    });
  });

  it('asks nothing on a read-only cluster', () => {
    const asked = stub({});
    const { container } = render(<PythonStacks {...target} readOnly />);
    expect((container.querySelector('[data-python-stacks-read]') as HTMLButtonElement).disabled).toBe(true);
    expect(asked).toEqual([]);
  });
});

const record = {
  pid: 1,
  seconds: 30,
  rate: 50,
  subprocesses: true,
  samples: 1500,
  errors: 0,
  threads: 3,
  left: 4,
  root: {
    name: 'all',
    total: 1500,
    self: 0,
    children: [
      { name: 'handle', file: 'sync.py', line: 136, total: 1200, self: 100, children: [{ name: 'render', file: 'views.py', line: 42, total: 1100, self: 1100 }] },
      { name: 'sleep', file: 'arbiter.py', line: 357, total: 300, self: 300 },
    ],
  },
};

describe('the flame graph', () => {
  it('records only behind a confirmation naming the duration, then draws the frames', async () => {
    const asked = stub({ [`POST ${POD}/python/record?confirm=confirm&seconds=30`]: [{ body: record }] });
    const { container, getByRole } = render(<PythonFlame {...target} />);
    fireEvent.click(container.querySelector('[data-python-flame-seconds="30"]') as HTMLButtonElement);
    fireEvent.click(container.querySelector('[data-python-flame-record]') as HTMLButtonElement);
    expect(asked).toEqual([]);
    const dialog = getByRole('dialog');
    expect(dialog.textContent).toContain('30 s · 50 samples/s');
    fireEvent.click(dialog.querySelector('[data-python-flame-go]') as HTMLButtonElement);
    await waitFor(() => {
      expect(container.querySelector('[data-flame]')).not.toBeNull();
    });
    expect(asked).toEqual([`POST ${POD}/python/record?confirm=confirm&seconds=30`]);
    expect(container.textContent).toContain('1,500 samples');
    expect(container.textContent).toContain('with children');
    const render_ = container.querySelector('[data-flame-frame="render"]') as HTMLButtonElement;
    // jsdom serializes a percentage to a few decimals: compare the number.
    expect(render_.style.width.endsWith('%')).toBe(true);
    expect(Number.parseFloat(render_.style.width)).toBeCloseTo((1100 / 1500) * 100, 3);
    expect(render_.title).toContain('views.py:42');
    fireEvent.click(container.querySelector('[data-flame-frame="handle"]') as HTMLButtonElement);
    const zoomed = (container.querySelector('[data-flame-frame="render"]') as HTMLButtonElement).style.width;
    expect(zoomed.endsWith('%')).toBe(true);
    expect(Number.parseFloat(zoomed)).toBeCloseTo((1100 / 1200) * 100, 3);
    expect(container.querySelector('[data-flame-frame="sleep"]')).toBeNull();
    fireEvent.click(container.querySelector('[data-flame-reset]') as HTMLButtonElement);
    expect(container.querySelector('[data-flame-frame="sleep"]')).not.toBeNull();
  });

  it('cancels with nothing asked', () => {
    const asked = stub({});
    const { container, getByRole, queryByRole } = render(<PythonFlame {...target} />);
    fireEvent.click(container.querySelector('[data-python-flame-record]') as HTMLButtonElement);
    fireEvent.click(getByRole('button', { name: 'Cancel' }));
    expect(queryByRole('dialog')).toBeNull();
    expect(asked).toEqual([]);
  });

  it('says a refusal in one line', async () => {
    stub({ [`POST ${POD}/python/record?confirm=confirm&seconds=10`]: [{ status: 403, body: { code: 'ptrace_denied', message: 'The kernel refused py-spy the process: ptrace_scope 3.' } }] });
    const { container, getByRole } = render(<PythonFlame {...target} />);
    fireEvent.click(container.querySelector('[data-python-flame-record]') as HTMLButtonElement);
    fireEvent.click(getByRole('dialog').querySelector('[data-python-flame-go]') as HTMLButtonElement);
    await waitFor(() => {
      expect(container.querySelector('[data-python-failure="ptrace_denied"]')?.textContent).toContain('ptrace_scope 3');
    });
  });

  it('leaves out a frame narrower than one in 500', () => {
    const root: FlameNode = { name: 'all', total: 1000, self: 0, children: [{ name: 'big', total: 999, self: 999 }, { name: 'tiny', total: 1, self: 1 }] };
    expect(layout(root, []).map((b) => b.node.name)).toEqual(['all', 'big']);
  });
});
