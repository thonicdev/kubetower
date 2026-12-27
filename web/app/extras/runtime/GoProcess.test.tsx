import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { GoProcReading, GoProcess } from './data';
import { GoPprof } from './GoPprof';
import { GoProcessSection } from './GoProcess';

const POD = '/x/kind/runtime/pod/shop/api-0/app';
const READ = `POST ${POD}/goproc`;

type Reply = { status?: number; body: unknown };

function stub(replies: Record<string, Reply | Reply[]>): string[] {
  const asked: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
      const call = `${init?.method ?? 'GET'} ${url}`;
      asked.push(call);
      const queued = replies[call];
      const reply = Array.isArray(queued) ? queued.shift() : queued;
      if (reply === undefined) return Promise.resolve(new Response(`no stub for ${call}`, { status: 599 }));
      return Promise.resolve(new Response(JSON.stringify(reply.body), { status: reply.status ?? 200, headers: { 'Content-Type': 'application/json' } }));
    }),
  );
  return asked;
}

function mount(element: ReactNode): void {
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{element}</QueryClientProvider>);
}

const proc: GoProcess = {
  pid: 1,
  ppid: 0,
  comm: 'noprof',
  exe: '/app/noprof',
  threads: 7,
  threadStates: { S: 6, R: 1 },
  memory: {
    rss: 12 * 1024 * 1024,
    hwm: 14 * 1024 * 1024,
    virtual: null,
    pss: 11 * 1024 * 1024,
    pssAnon: null,
    pssFile: null,
    anonymous: 8 * 1024 * 1024,
    privateDirty: null,
    privateClean: null,
    sharedDirty: null,
    sharedClean: null,
    swap: 0,
  },
  fds: { total: 9, files: 2, sockets: 3, pipes: 2, anon: 2 },
  sockets: [
    { proto: 'tcp', local: '0.0.0.0:8080', remote: '0.0.0.0:0', state: 'LISTEN' },
    { proto: 'tcp', local: '10.0.0.5:8080', remote: '10.0.0.9:51000', state: 'ESTABLISHED' },
  ],
  limits: { openFiles: { soft: 1048576, hard: 1048576 }, addressSpace: { soft: null, hard: null } },
  cpu: { userSeconds: 1.5, systemSeconds: 0.25, runSeconds: 1.75, waitSeconds: 0.01, voluntary: 120, involuntary: 3 },
  startedAt: '2026-12-06T10:00:00Z',
};

const read: GoProcReading = {
  state: 'read',
  processes: [{ pid: 1, comm: 'noprof', exe: '/app/noprof' }],
  process: proc,
  build: {
    state: 'read',
    version: 'go1.25.6',
    path: 'example.com/noprof',
    main: { path: 'example.com/noprof', version: '(devel)' },
    deps: [{ path: 'golang.org/x/sync', version: 'v0.10.0' }],
  },
};

const section = <GoProcessSection cluster="kind" namespace="shop" name="api-0" container="app" />;

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("the Go tab's process view", () => {
  it('reads nothing until asked, then draws the process, its sockets and its modules', async () => {
    const asked = stub({ [READ]: { body: read } });
    mount(section);
    expect(asked).toEqual([]);
    fireEvent.click(screen.getByRole('button', { name: 'Read' }));
    await waitFor(() => expect(document.querySelector('[data-goproc-pid="1"]')).not.toBeNull());
    expect(asked).toEqual([READ]);
    expect(document.querySelector('[data-goproc-build="read"]')?.textContent).toContain('go1.25.6');
    expect(document.querySelector('[data-goproc-term="threads"]')?.textContent).toMatch(/^7/);
    expect(document.querySelector('[data-goproc-term="rss"]')?.textContent).toContain('12.0 MiB');
    expect(document.querySelector('[data-goproc-term="fds"]')?.textContent).toContain('1,048,576');
    expect(document.querySelectorAll('[data-goproc-sockets] tbody tr')).toHaveLength(2);
    expect(document.querySelector('[data-goproc-modules]')?.textContent).toContain('golang.org/x/sync');
    expect(screen.getByRole('button', { name: 'Read again' })).toBeDefined();
  });

  it('offers the Go processes to pick from, then reads the one picked', async () => {
    const asked = stub({
      [READ]: {
        body: {
          state: 'choose',
          processes: [
            { pid: 7, comm: 'api', exe: '/bin/api' },
            { pid: 9, comm: 'sidecar', exe: '/bin/sidecar' },
          ],
        },
      },
      [`${READ}?pid=9`]: { body: { ...read, process: { ...proc, pid: 9, comm: 'sidecar' } } },
    });
    mount(section);
    fireEvent.click(screen.getByRole('button', { name: 'Read' }));
    const choice = await screen.findByRole('button', { name: /9 sidecar/ });
    expect(document.querySelectorAll('[data-goproc-choose] button')).toHaveLength(2);
    fireEvent.click(choice);
    await waitFor(() => expect(document.querySelector('[data-goproc-pid="9"]')).not.toBeNull());
    expect(asked).toEqual([READ, `${READ}?pid=9`]);
  });

  it('plans a tool container where the container has no shell, adds it only on the click, then reads through it', async () => {
    const asked = stub({
      [READ]: { status: 409, body: { code: 'needs_tools', message: 'This container has no shell.' } },
      [`POST ${POD}/toolbox?purpose=proc`]: {
        body: {
          image: 'busybox:1.37',
          target: 'app',
          purpose: 'proc',
          reused: false,
          planned: true,
          user: 65532,
          group: 65532,
          capabilities: [],
          until: 'the pod is deleted',
          headroomMiB: null,
          budgetMiB: 16,
          stays: true,
        },
      },
      [`POST ${POD}/toolbox?purpose=proc&confirm=confirm`]: {
        body: {
          image: 'busybox:1.37',
          target: 'app',
          purpose: 'proc',
          reused: false,
          planned: false,
          user: 65532,
          group: 65532,
          capabilities: [],
          until: 'the pod is deleted',
          headroomMiB: null,
          budgetMiB: 16,
          stays: true,
        },
      },
      [`${READ}?via=tools`]: { body: { ...read, via: 'tools' } },
    });
    mount(section);
    fireEvent.click(screen.getByRole('button', { name: 'Read' }));
    const add = await screen.findByRole('button', { name: 'Add and read' });
    expect(asked).toEqual([READ, `POST ${POD}/toolbox?purpose=proc`]);
    fireEvent.click(add);
    await waitFor(() => expect(document.querySelector('[data-goproc-pid="1"]')).not.toBeNull());
    expect(asked.slice(2)).toEqual([`POST ${POD}/toolbox?purpose=proc&confirm=confirm`, `${READ}?via=tools`]);
    expect(screen.getByText('tool container')).toBeDefined();
  });

  it('says the Go version is unknown, with why on hover, and still draws the process', async () => {
    stub({ [READ]: { body: { ...read, build: { state: 'unknown', reason: 'No dd in this container.', deps: [] } } } });
    mount(section);
    fireEvent.click(screen.getByRole('button', { name: 'Read' }));
    await waitFor(() => expect(document.querySelector('[data-goproc-build="unknown"]')).not.toBeNull());
    expect(document.querySelector('[data-goproc-build="unknown"] [title]')?.getAttribute('title')).toBe('No dd in this container.');
    expect(document.querySelector('[data-goproc-pid="1"]')).not.toBeNull();
    expect(document.querySelector('[data-goproc-modules]')).toBeNull();
  });

  it('says the process is gone', async () => {
    stub({ [READ]: { status: 404, body: { code: 'process_gone', message: 'The process 1 is gone.' } } });
    mount(section);
    fireEvent.click(screen.getByRole('button', { name: 'Read' }));
    expect(await screen.findByText(/is gone/)).toBeDefined();
  });
});

describe('the Go tab with and without pprof', () => {
  const tab = <GoPprof cluster="kind" namespace="shop" name="api-0" container="app" readOnly={false} />;

  it('keeps the pprof actions where pprof answers, and reads the process only on a click', async () => {
    const asked = stub({ [`POST ${POD}/pprof`]: { body: { port: 6060, source: 'default', reachable: true } }, [READ]: { body: read } });
    mount(tab);
    await screen.findByRole('button', { name: 'Goroutines' });
    expect(document.querySelector('[data-pprof-unreachable]')).toBeNull();
    expect(document.querySelector('[data-goproc]')).not.toBeNull();
    expect(asked).toEqual([`POST ${POD}/pprof`]);
  });

  it('replaces the greyed actions with the process view, read once on arrival, where pprof does not answer', async () => {
    const asked = stub({
      [`POST ${POD}/pprof`]: { body: { port: 6060, source: 'default', reachable: false, detail: 'connection refused' } },
      [READ]: { body: read },
    });
    mount(tab);
    await waitFor(() => expect(document.querySelector('[data-goproc-pid="1"]')).not.toBeNull());
    expect(screen.queryByRole('button', { name: 'Goroutines' })).toBeNull();
    expect(document.querySelector('[data-pprof-unreachable] [title]')?.getAttribute('title')).toBe(
      'connection refused. Goroutines and the Go heap need a pprof endpoint.',
    );
    expect(asked.filter((a) => a === READ)).toHaveLength(1);
  });
});

describe('a read refused to the person', () => {
  it('is drawn as a refusal', async () => {
    stub({ [READ]: { status: 403, body: { code: 'exec_forbidden', message: 'You may not run commands in this pod.' } } });
    mount(<GoProcessSection cluster="kind" namespace="shop" name="api-0" container="app" />);
    fireEvent.click(screen.getByRole('button', { name: 'Read' }));
    expect((await screen.findByRole('alert')).getAttribute('data-refused')).toBe('exec_forbidden');
  });
});
