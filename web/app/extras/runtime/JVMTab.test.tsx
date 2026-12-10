import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { Suspense, type ReactNode } from 'react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { Container, Inspection, PerfReading, PodAnswer } from './data';
import { READ_ONLY_TITLE, podQuery } from './data';
import { runtimeInspector as jvm } from './index';
import JVMTab from './JVMTab';
import { withinCeiling } from '../../../ui/src/testing/ceiling';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

/** The JVM tab on a pod, with a fetch stub standing in for `extras/runtimeinspect`. */

interface Asked {
  url: string;
  method: string;
  marked: boolean;
  body: string | null;
}

function stub(replies: Record<string, { status?: number; body: unknown }>): Asked[] {
  const asked: Asked[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
      const method = init?.method ?? 'GET';
      asked.push({
        url,
        method,
        marked: new Headers(init?.headers).get('X-KubeTower-Request') === '1',
        body: typeof init?.body === 'string' ? init.body : null,
      });
      const reply = replies[`${method} ${url}`];
      if (reply === undefined) return Promise.resolve(new Response(`no stub for ${method} ${url}`, { status: 599 }));
      return Promise.resolve(
        new Response(JSON.stringify(reply.body), { status: reply.status ?? 200, headers: { 'Content-Type': 'application/json' } }),
      );
    }),
  );
  return asked;
}

function mount(element: ReactNode): void {
  const router = createMemoryRouter([{ path: '/c/:cluster/*', element: <Suspense>{element}</Suspense> }], {
    initialEntries: ['/c/kind/pods'],
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
}

const app: Container = {
  name: 'app',
  image: 'eclipse-temurin:21-jdk',
  java: true,
  hints: [{ source: 'image', reason: 'a Java image' }],
  request: { bytes: 268435456, text: '256Mi' },
  limit: { bytes: 536870912, text: '512Mi' },
  heap: { bytes: 134217728, text: '128.0 MiB', from: 'default', source: '25 % of the limit' },
  risk: { level: 'ok', percent: 25, sentence: 'room' },
  notes: [],
};

const POD = '/x/kind/runtime/pod/shop/billing-0';
const INSPECT = `${POD}/app/inspect`;
const PERF = `${POD}/app/perfdata`;


const pod = (java: boolean): PodAnswer => ({
  cluster: 'kind',
  namespace: 'shop',
  name: 'billing-0',
  phase: 'Running',
  java,
  containers: [{ ...app, java, hints: java ? app.hints : [] }],
});

const fig = (bytes: number, text: string) => ({ bytes, text });

const PERF_READING: PerfReading = {
  cluster: 'kind',
  namespace: 'shop',
  pod: 'billing-0',
  container: 'app',
  state: 'read',
  pid: 1,
  source: 'hsperfdata',
  policy: 'GarbageFirst',
  memory: {
    source: 'hsperfdata',
    track: fig(536870912, '512.0 MiB'),
    segments: [
      { key: 'heap', label: 'Java heap', bytes: 201326592, text: '192.0 MiB', start: 0, width: 37.5, used: { bytes: 83886080, text: '80.0 MiB', width: 15.6 } },
      { key: 'metaspace', label: 'Metaspace', bytes: 62914560, text: '60.0 MiB', start: 37.5, width: 11.7 },
    ],
    markers: [{ key: 'limit', label: 'Limit', bytes: 536870912, text: '512.0 MiB', at: 100 }],
    committed: fig(264241152, '252.0 MiB'),
    workingSet: null,
    heapUsed: fig(83886080, '80.0 MiB'),
    heapCommitted: fig(201326592, '192.0 MiB'),
    heapMax: fig(268435456, '256.0 MiB'),
    metaspaceUsed: fig(58720256, '56.0 MiB'),
    metaspaceCommitted: fig(62914560, '60.0 MiB'),
    codeCacheUsed: null,
    codeCacheSize: null,
    heapGauge: { usedPct: 31.3, committedPct: 75 },
    notes: [],
  },
  gc: {
    collectors: [
      { name: 'G1 young collection pauses', young: true, invocations: 412, seconds: 3.2, share: 0.04 },
      { name: 'G1 full collection pauses', young: false, invocations: 0, seconds: 0, share: 0 },
      { name: 'G1 concurrent cycle pauses', young: false, invocations: 6, seconds: 0.1, share: 0 },
    ],
    policy: 'GarbageFirst',
    uptime: 7512.4,
    share: 0.1,
  },
  runtime: {
    threadsLive: 23,
    threadsPeak: 31,
    threadsDaemon: 18,
    classesLoaded: 14211,
    classesUnloaded: 3,
    compileSeconds: 41.2,
    safepoints: 1204,
    safepointSeconds: 0.912,
    uptime: 7512.4,
    generations: [
      { name: 'young', used: fig(1, '24.0 MiB'), committed: fig(1, '96.0 MiB'), max: fig(1, '256.0 MiB') },
      { name: 'old', used: fig(1, '56.0 MiB'), committed: fig(1, '96.0 MiB'), max: fig(1, '256.0 MiB') },
    ],
  },
};

const inspection: Inspection = {
  cluster: 'kind',
  namespace: 'shop',
  pod: 'billing-0',
  container: 'app',
  state: 'inspected',
  pid: 1,
  pidFrom: 'listed',
  sections: [
    { command: 'VM.version', state: 'ok' },
    {
      command: 'VM.native_memory summary',
      state: 'not-enabled',
      sentence: 'Native memory tracking is not enabled in this JVM. -XX:NativeMemoryTracking=summary',
    },
  ],
  summary: {
    vm: 'OpenJDK 64-Bit Server VM version 21.0.13+9-LTS',
    version: 'JDK 21.0.13',
    major: 21,
    uptime: '1 min 0 s',
    gc: 'G1',
    flags: [{ name: 'MaxHeapSize', value: '536870912', text: '512.0 MiB' }],
  },
  memory: {
    source: 'jvm',
    track: fig(536870912, '512.0 MiB'),
    segments: [
      { key: 'heap', label: 'Java heap', bytes: 35651584, text: '34.0 MiB', start: 0, width: 6.6, used: { bytes: 3045376, text: '2.9 MiB', width: 0.6 } },
      { key: 'outside', label: 'Outside the JVM or not tracked', bytes: 100000000, text: '95.4 MiB', start: 6.6, width: 18.6, unattributed: true },
    ],
    markers: [
      { key: 'limit', label: 'Limit', bytes: 536870912, text: '512.0 MiB', at: 100 },
      { key: 'workingSet', label: 'Working set', bytes: 167772160, text: '160.0 MiB', at: 31.3 },
    ],
    committed: fig(35651584, '34.0 MiB'),
    workingSet: fig(167772160, '160.0 MiB'),
    heapUsed: fig(3045376, '2.9 MiB'),
    heapCommitted: fig(35651584, '34.0 MiB'),
    heapMax: fig(536870912, '512.0 MiB'),
    metaspaceUsed: null,
    metaspaceCommitted: null,
    codeCacheUsed: null,
    codeCacheSize: null,
    heapGauge: { usedPct: 0.6, committedPct: 6.6 },
    notes: [],
  },
  commandLine: { jvmArgs: [{ text: '-Dspring.datasource.password=', secret: 'spring.datasource.password' }, { text: '-Xmx512m' }], javaCommand: [{ text: 'D' }] },
  properties: [
    { key: 'java.version', value: '21.0.13', masked: false },
    { key: 'spring.datasource.password', value: '••••••', masked: true },
  ],
  notes: [],
};

describe('the JVM tab', () => {
  it('is declared on pods and drawn where the spec says a container is probably Java, without running anything', async () => {
    const tab = jvm.tabs?.[0];
    expect(tab?.key).toBe('jvm');
    expect(tab?.kinds).toEqual(['pods']);
    const signal = new AbortController().signal;
    const object = { cluster: 'kind', kind: 'pods', namespace: 'shop', name: 'billing-0' };

    let asked = stub({ [`GET ${POD}`]: { body: pod(true) } });
    await expect(tab?.probe?.(object, signal)).resolves.toBe(true);
    expect(asked.map((a) => `${a.method} ${a.url}`)).toEqual([`GET ${POD}`]);

    asked = stub({ [`GET ${POD}`]: { body: pod(false) } });
    await expect(tab?.probe?.(object, signal)).resolves.toBe(false);
    await expect(tab?.probe?.({ ...object, namespace: undefined }, signal)).resolves.toBe(false);
    expect(asked.every((a) => a.method === 'GET')).toBe(true);
  });

  it('on a read-only cluster, asks nothing on its own when it opens: no probe, so no refusal audited (#157)', async () => {
    const asked = stub({ [`GET ${POD}`]: { body: pod(true) } });
    mount(<JVMTab cluster="kind" kind="pods" namespace="shop" name="billing-0" readOnly />);
    await screen.findByRole('button', { name: 'Inspect' });
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(asked.filter((a) => a.method !== 'GET')).toEqual([]);
  });

  it('on a read-only cluster, disables Inspect and every jcmd action with the read-only tooltip, and a click sends nothing', async () => {
    const asked = stub({ [`GET ${POD}`]: { body: pod(true) }, [`POST ${INSPECT}`]: { body: inspection } });
    mount(<JVMTab cluster="kind" kind="pods" namespace="shop" name="billing-0" readOnly />);
    const inspectButton = (await screen.findByRole('button', { name: 'Inspect' })) as HTMLButtonElement;
    expect(inspectButton.disabled).toBe(true);
    expect(inspectButton.getAttribute('title')).toBe(READ_ONLY_TITLE);
    fireEvent.click(inspectButton);
    for (const selector of ['[data-jvm-thread-dump]', '[data-jvm-heap-dump]', '[data-jvm-histogram-start]', '[data-jvm-jfr-record]']) {
      const button = document.querySelector<HTMLButtonElement>(selector);
      expect(button?.disabled, selector).toBe(true);
      expect(button?.getAttribute('title'), selector).toBe(READ_ONLY_TITLE);
      if (button !== null) fireEvent.click(button);
    }
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(asked.filter((a) => a.method !== 'GET')).toEqual([]);
    expect(screen.queryByText('Inspecting…')).toBeNull();
  });

  it('on a writable cluster, runs nothing in the container when it opens: no jcmd -l, no exec', async () => {
    const asked = stub({ [`GET ${POD}`]: { body: pod(true) } });
    mount(<JVMTab cluster="kind" kind="pods" namespace="shop" name="billing-0" readOnly={false} />);
    await screen.findByRole('button', { name: 'Inspect' });
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(asked.filter((a) => a.method !== 'GET')).toEqual([]);
  });

  it('runs nothing when it opens, says what Inspect runs in its title, and posts with the request header on the click', async () => {
    const asked = stub({ [`GET ${POD}`]: { body: pod(true) }, [`POST ${INSPECT}`]: { body: inspection } });
    mount(<JVMTab cluster="kind" kind="pods" namespace="shop" name="billing-0" />);
    const button = await screen.findByRole('button', { name: 'Inspect' });
    expect(button.getAttribute('title')).toBe('Runs jcmd in container app (pods/exec, recorded in the audit log)');
    // No explanatory sentence is drawn under it.
    expect(document.body.textContent).not.toMatch(/Nothing runs until you click|recorded in the audit log/);
    // Nothing but the reads.
    expect(asked.filter((a) => a.method !== 'GET')).toEqual([]);

    fireEvent.click(screen.getByRole('button', { name: 'Inspect' }));
    await screen.findByText('JDK 21.0.13');
    const post = asked.find((a) => a.method === 'POST');
    expect(post?.url).toBe(INSPECT);
    expect(post?.marked).toBe(true);

    // The server's geometry, drawn as given.
    const outside = document.querySelector<HTMLElement>('[data-segment="outside"]');
    expect(outside?.style.left).toBe('6.6%');
    expect(outside?.style.width).toBe('18.6%');
    expect(document.querySelector<HTMLElement>('[data-marker="workingSet"]')?.style.left).toBe('31.3%');
    expect(document.body.textContent).not.toContain('not attributed to anything');
    // NMT off is said in a word, not drawn as zero; the how-to is in the title.
    const nmt = document.querySelector('[data-jvm-section="not-enabled"]');
    expect(nmt?.textContent).toBe('VM.native_memory summary NMT off: add -XX:NativeMemoryTracking=summary to JAVA_TOOL_OPTIONS');
    expect(nmt?.getAttribute('title')).toContain('-XX:NativeMemoryTracking=summary');
  });

  it('draws the garbage collectors’ share of the uptime, young and other, on a scale of 10 %', async () => {
    stub({
      [`GET ${POD}`]: { body: pod(true) },
      [`POST ${INSPECT}`]: {
        body: {
          ...inspection,
          gc: {
            collectors: [
              { name: 'G1 young collection pauses', young: true, invocations: 18402, seconds: 1520.4, share: 0.6 },
              { name: 'G1 full collection pauses', young: false, invocations: 2, seconds: 3.1, share: 0 },
            ],
            policy: 'GarbageFirst',
            uptime: 273600,
            share: 0.6,
          },
        },
      },
    });
    mount(<JVMTab cluster="kind" kind="pods" namespace="shop" name="billing-0" />);
    fireEvent.click(await screen.findByRole('button', { name: 'Inspect' }));
    await screen.findByText('JDK 21.0.13');
    const gauge = document.querySelector('[data-jvm-gc]');
    expect(gauge?.textContent).toContain('GC 0.6 % of uptime · scale 10 %');
    expect(gauge?.textContent).toContain('Young18402 × · 1520.4 s');
    expect(document.querySelector<HTMLElement>('[data-gc-part="young"]')?.style.width).toBe('6%');
    // A collector that ran but rounds to 0 % still shows a sliver.
    expect(document.querySelector<HTMLElement>('[data-gc-part="old"]')?.style.width).toBe('0.5%');
  });

  it('reveals a masked value on a click, by running the one command again', async () => {
    const asked = stub({
      [`GET ${POD}`]: { body: pod(true) },
      [`POST ${INSPECT}`]: { body: inspection },
      [`POST ${INSPECT}/reveal`]: { body: { kind: 'property', name: 'spring.datasource.password', value: 'hunter2' } },
    });
    mount(<JVMTab cluster="kind" kind="pods" namespace="shop" name="billing-0" />);
    fireEvent.click(await screen.findByRole('button', { name: 'Inspect' }));
    await screen.findByText('JDK 21.0.13');
    expect(document.body.textContent).not.toContain('hunter2');
    const buttons = document.querySelectorAll<HTMLButtonElement>('[data-reveal="spring.datasource.password"]');
    const propertyButton = buttons[buttons.length - 1];
    if (propertyButton === undefined) throw new Error('no reveal button');
    fireEvent.click(propertyButton);
    await waitFor(() => expect(document.querySelector('[data-revealed="spring.datasource.password"]')?.textContent).toBe('hunter2'));
    const call = asked.find((a) => a.url === `${INSPECT}/reveal`);
    expect(call?.marked).toBe(true);
    expect(JSON.parse(call?.body ?? '{}')).toEqual({ pid: 1, kind: 'property', name: 'spring.datasource.password' });
  });

  it('names a failure the route named', async () => {
    stub({
      [`GET ${POD}`]: { body: pod(true) },
      [`POST ${INSPECT}`]: {
        status: 403,
        body: { code: 'exec_forbidden', message: 'The cluster says you may not run commands in this pod (create pods/exec).' },
      },
    });
    mount(<JVMTab cluster="kind" kind="pods" namespace="shop" name="billing-0" />);
    fireEvent.click(await screen.findByRole('button', { name: 'Inspect' }));
    await screen.findByText('You may not run commands in this pod');
    const failure = document.querySelector('[data-jvm-failure="exec_forbidden"]');
    expect(failure?.textContent).toBe('You may not run commands in this pod');
    expect(failure?.querySelector('[title]')?.getAttribute('title')).toContain('create pods/exec');
  });

  it('reads a JVM with no jcmd from its performance file, badged hsperfdata', async () => {
    const asked = stub({
      [`GET ${POD}`]: { body: pod(true) },
      [`POST ${INSPECT}`]: { status: 422, body: { code: 'no_jcmd', message: 'There is no jcmd in this image.' } },
      [`POST ${PERF}`]: { body: PERF_READING },
    });
    mount(<JVMTab cluster="kind" kind="pods" namespace="shop" name="billing-0" />);
    fireEvent.click(await screen.findByRole('button', { name: 'Inspect' }));
    const result = await waitFor(() => {
      const found = document.querySelector('[data-jvm-source="hsperfdata"]');
      if (found === null) throw new Error('no result yet');
      return found;
    });
    expect(result.querySelector('[data-pill]')?.textContent).toBe('hsperfdata');
    expect(result.querySelector('[data-jvm-memory="hsperfdata"]')).not.toBeNull();
    expect(result.querySelector('[data-jvm-heap-ring]')).not.toBeNull();
    expect(result.querySelectorAll('[data-gc-part]').length).toBe(3);
    const cards = [...result.querySelectorAll('[data-jvm-cards] li')].map((li) => li.textContent);
    expect(cards).toContain('Threads23peak 31 · daemon 18');
    expect(cards).toContain('Uptime2 h 5 minpid 1');
    expect(result.querySelector('[data-jvm-perf]')?.textContent).toContain('Safepoints1,204 · 0.912 s');
    expect(document.querySelector('[data-jvm-failure]')).toBeNull();
    // The next Inspect reads the file at once: jcmd is not run again.
    fireEvent.click(screen.getByRole('button', { name: 'Inspect again' }));
    await waitFor(() => expect(asked.filter((a) => a.url === PERF).length).toBe(2));
    expect(asked.filter((a) => a.url === INSPECT).length).toBe(1);
    expect(asked.filter((a) => a.method === 'POST').every((a) => a.marked)).toBe(true);
  });

  it('offers a tool container where the image has no shell, adds it only on the click, then reads through it', async () => {
    const plan = {
      image: `ghcr.io/thonicdev/kubetower-tools@sha256:${'ab'.repeat(32)}`,
      target: 'app',
      purpose: 'jvm',
      reused: false,
      planned: true,
      user: 65532,
      group: 65532,
      capabilities: [],
      until: '2026-12-06T12:05:00Z',
      headroomMiB: 180,
      budgetMiB: 32,
      stays: true,
    };
    const TOOLBOX = `${POD}/app/toolbox`;
    const asked = stub({
      [`GET ${POD}`]: { body: pod(true) },
      [`POST ${INSPECT}`]: { status: 422, body: { code: 'no_jcmd', message: 'There is no jcmd in this image.' } },
      [`POST ${PERF}`]: { status: 409, body: { code: 'needs_tools', message: 'No sh in this container: read it from a tool container.' } },
      [`POST ${TOOLBOX}?purpose=jvm`]: { body: plan },
      [`POST ${TOOLBOX}?purpose=jvm&confirm=confirm`]: { body: { ...plan, planned: false, name: 'kt-tools-jvm-abcde' } },
      [`POST ${PERF}?via=tools`]: { body: { ...PERF_READING, via: 'tools' } },
    });
    mount(<JVMTab cluster="kind" kind="pods" namespace="shop" name="billing-0" />);
    fireEvent.click(await screen.findByRole('button', { name: 'Inspect' }));
    const card = await waitFor(() => {
      const found = document.querySelector('[data-jvm-tools-plan]');
      if (found === null) throw new Error('no plan yet');
      return found;
    });
    expect(card.textContent).toContain('65532:65532');
    expect(card.textContent).toContain('32 MiB · 180 MiB left');
    expect(card.textContent).toContain('stays in the pod spec');
    expect(asked.some((a) => a.url.includes('confirm='))).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: 'Add and read' }));
    const result = await waitFor(() => {
      const found = document.querySelector('[data-jvm-source="hsperfdata"]');
      if (found === null) throw new Error('no result yet');
      return found;
    });
    expect([...result.querySelectorAll('[data-pill]')].map((p) => p.textContent)).toEqual(['hsperfdata', 'tool container']);
    expect(asked.filter((a) => a.url.includes('confirm=')).length).toBe(1);
    // The next Inspect reads through the tool container at once.
    fireEvent.click(screen.getByRole('button', { name: 'Inspect again' }));
    await waitFor(() => expect(asked.filter((a) => a.url === `${PERF}?via=tools`).length).toBe(2));
    expect(asked.filter((a) => a.url.includes('confirm=')).length).toBe(1);
    expect(asked.filter((a) => a.method === 'POST').every((a) => a.marked)).toBe(true);
  });

  it('names why a tool container cannot be added, and adds nothing', async () => {
    const TOOLBOX = `${POD}/app/toolbox`;
    const asked = stub({
      [`GET ${POD}`]: { body: pod(true) },
      [`POST ${INSPECT}`]: { status: 422, body: { code: 'no_jcmd', message: 'There is no jcmd in this image.' } },
      [`POST ${PERF}`]: { status: 409, body: { code: 'needs_tools', message: 'No sh in this container.' } },
      [`POST ${TOOLBOX}?purpose=jvm`]: { status: 409, body: { code: 'low_headroom', message: 'Too close to its memory limit.' } },
    });
    mount(<JVMTab cluster="kind" kind="pods" namespace="shop" name="billing-0" />);
    fireEvent.click(await screen.findByRole('button', { name: 'Inspect' }));
    const title = await screen.findByText('Too close to its memory limit');
    expect(title.closest('[data-jvm-failure="low_headroom"]')).not.toBeNull();
    expect(asked.some((a) => a.url.includes('confirm='))).toBe(false);
  });

  it('badges a shared process namespace and the JVMs with no file, and marks an estimated uptime', async () => {
    stub({
      [`GET ${POD}`]: { body: pod(true) },
      [`POST ${INSPECT}`]: { status: 422, body: { code: 'no_jcmd', message: 'There is no jcmd in this image.' } },
      [`POST ${PERF}`]: {
        body: {
          ...PERF_READING,
          sharedProcesses: true,
          noFile: [4, 6],
          runtime: { ...PERF_READING.runtime, uptimeEstimated: true },
        },
      },
    });
    mount(<JVMTab cluster="kind" kind="pods" namespace="shop" name="billing-0" />);
    fireEvent.click(await screen.findByRole('button', { name: 'Inspect' }));
    const result = await waitFor(() => {
      const found = document.querySelector('[data-jvm-source="hsperfdata"]');
      if (found === null) throw new Error('no result yet');
      return found;
    });
    const pills = [...result.querySelectorAll('[data-pill]')];
    expect(pills.map((p) => p.textContent)).toEqual(['hsperfdata', 'shared processes', '2 JVM without a file']);
    expect(pills[2]?.getAttribute('title')).toBe('pid 4, 6');
    const cards = [...result.querySelectorAll('[data-jvm-cards] li')].map((li) => li.textContent);
    expect(cards).toContain('Uptime≈ 2 h 5 minpid 1');
  });

  it('names why a JVM has no performance file', async () => {
    stub({
      [`GET ${POD}`]: { body: pod(true) },
      [`POST ${INSPECT}`]: { status: 422, body: { code: 'no_jcmd', message: 'There is no jcmd in this image.' } },
      [`POST ${PERF}`]: { status: 422, body: { code: 'no_perfdata', message: 'No performance file: the JVM runs with -XX:-UsePerfData.' } },
    });
    mount(<JVMTab cluster="kind" kind="pods" namespace="shop" name="billing-0" />);
    fireEvent.click(await screen.findByRole('button', { name: 'Inspect' }));
    const title = await screen.findByText('No performance file');
    expect(title.closest('[data-jvm-failure="no_perfdata"]')).not.toBeNull();
  });

  it('titles a read-only cluster\'s refusal, the line in its tooltip', async () => {
    const line = 'kind is read-only: no command, tunnel or dump.';
    stub({
      [`GET ${POD}`]: { body: pod(true) },
      [`POST ${INSPECT}`]: { status: 403, body: { code: 'read_only', message: line } },
    });
    mount(<JVMTab cluster="kind" kind="pods" namespace="shop" name="billing-0" />);
    fireEvent.click(await screen.findByRole('button', { name: 'Inspect' }));
    const title = await screen.findByText('Read-only cluster');
    expect(title.closest('[data-jvm-failure="read_only"]')).not.toBeNull();
    expect(title.getAttribute('title')).toBe(line);
  });

  it('draws an Attach disabled badge with the cause in its tooltip, greys the jcmd actions and reads the performance file', async () => {
    const cause = 'The JVM does not support the attach mechanism.';
    stub({
      [`GET ${POD}`]: { body: pod(true) },
      [`POST ${INSPECT}`]: { status: 422, body: { code: 'attach_disabled', message: cause } },
      [`POST ${PERF}`]: { body: PERF_READING },
    });
    mount(<JVMTab cluster="kind" kind="pods" namespace="shop" name="billing-0" />);
    fireEvent.click(await screen.findByRole('button', { name: 'Inspect' }));
    const badge = await screen.findByText('Attach disabled');
    expect(badge.getAttribute('title')).toBe(cause);
    expect(document.querySelector('[data-jvm-failure="attach_disabled"]')).toBeNull();
    await waitFor(() => expect(document.querySelector('[data-jvm-source="hsperfdata"]')).not.toBeNull());
    const inspect = screen.getByRole('button', { name: 'Inspect again' });
    expect(inspect).toHaveProperty('disabled', false);
    expect(inspect.getAttribute('title')).toMatch(/performance file/);
    expect(screen.getByRole('button', { name: 'Thread dump' })).toHaveProperty('disabled', true);
  });

  it('lets the person pick a JVM when there are several, by main class and pid only', async () => {
    const asked = stub({
      [`GET ${POD}`]: { body: pod(true) },
      [`POST ${INSPECT}`]: {
        body: { ...inspection, state: 'choose', jvms: [{ pid: 1, mainClass: 'app.Main' }, { pid: 7, mainClass: 'worker.jar' }], sections: undefined, summary: undefined, memory: undefined },
      },
      [`POST ${INSPECT}?pid=7`]: { body: { ...inspection, pid: 7, pidFrom: 'chosen' } },
    });
    mount(<JVMTab cluster="kind" kind="pods" namespace="shop" name="billing-0" />);
    fireEvent.click(await screen.findByRole('button', { name: 'Inspect' }));
    fireEvent.click(await screen.findByRole('button', { name: /worker\.jar/ }));
    await screen.findByText('JDK 21.0.13');
    expect(asked.map((a) => a.url)).toContain(`${INSPECT}?pid=7`);
  });
});

describe('the JVM tab holds nothing open', () => {
  it('reads the pod once, caches it for a bounded time, and asks nothing after it is closed', async () => {
    const options = podQuery('kind', 'shop', 'billing-0');
    expect(options.gcTime).toBeLessThanOrEqual(60_000);
    expect(options.refetchOnWindowFocus).toBe(false);
    expect('refetchInterval' in options).toBe(false);

    const asked = stub({ [`GET ${POD}`]: { body: pod(true) }, [`POST ${INSPECT}`]: { body: inspection } });
    mount(<JVMTab cluster="kind" kind="pods" namespace="shop" name="billing-0" />);
    fireEvent.click(await screen.findByRole('button', { name: 'Inspect' }));
    await screen.findByText('JDK 21.0.13');
    const before = asked.length;
    cleanup();
    // A window regaining focus and time passing ask nothing once the tab is gone.
    window.dispatchEvent(new Event('focus'));
    document.dispatchEvent(new Event('visibilitychange'));
    await new Promise((resolve) => setTimeout(resolve, 200));
    expect(asked.length).toBe(before);
    expect(asked.filter((a) => a.method === 'POST' && a.url === INSPECT)).toHaveLength(1);
    expect(asked.filter((a) => a.method === 'POST' && a.url.endsWith('/tools'))).toHaveLength(0);
  });

  it('draws a large answer within a time ceiling', async () => {
    const memory = inspection.memory;
    if (memory === undefined) throw new Error('the fixture has a memory bar');
    const big: Inspection = {
      ...inspection,
      allFlags: Array.from({ length: 500 }, (_, i) => ({ name: `Flag${String(i)}`, value: String(i) })),
      properties: Array.from({ length: 1000 }, (_, i) => ({ key: `p.${String(i)}`, value: 'v'.repeat(200), masked: i % 50 === 0 })),
      memory: {
        ...memory,
        nmt: Array.from({ length: 64 }, (_, i) => ({ name: `Category ${String(i)}`, reserved: fig(1024, '1.0 KiB'), committed: fig(512, '512 B') })),
      },
    };
    stub({ [`GET ${POD}`]: { body: pod(true) }, [`POST ${INSPECT}`]: { body: big } });
    mount(<JVMTab cluster="kind" kind="pods" namespace="shop" name="billing-0" />);
    fireEvent.click(await screen.findByRole('button', { name: 'Inspect' }));
    const start = performance.now();
    await screen.findByText('JDK 21.0.13', undefined, { timeout: 10_000 });
    withinCeiling(performance.now() - start, 8_000);
    expect(document.querySelectorAll('[data-jvm-tab] tr').length).toBe(1000 + 64);
  });
});
