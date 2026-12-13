import { test as base, expect, type APIRequestContext } from '@playwright/test';

import { clusterPath } from '../ui/src/clusters/clusterPath';
import { MUTATION_HEADER, PASSWORD, sessionFile } from './session';

/**
 * An application's Stop and Start, against the kind cluster the smoke job
 * makes for this run alone.
 *
 * The one spec here that writes, and it writes only to a namespace it
 * creates for itself and deletes at the end: two Deployments of 3 and 1, a
 * StatefulSet of 2 and a CronJob, one application by `part-of`. Everything
 * goes through the console's own API - create, the Applications switch, the
 * plan and the act, the namespace's delete - as a person's browser would.
 *
 * What it proves: Stop takes the counts to 0 and suspends the CronJob, the
 * page then offers Start, and Start puts back exactly 3, 1 and 2 and resumes
 * the CronJob, each read back from the cluster through the console.
 *
 * It waits for its namespace to be gone before it ends, so nothing of it is
 * left for a spec that runs after it.
 */

const CLUSTER = process.env.KT_E2E_CLUSTER ?? '';
const NAMESPACE = `kt-e2e-stop-${String(Date.now() % 1_000_000)}`;
const APP = 'stop-start';

const test = base.extend({
  storageState: async ({ storageState }, provide) => {
    await provide(sessionFile() ?? storageState);
  },
});

test.skip(PASSWORD === '', 'KT_E2E_PASSWORD is not set: this path needs a console to sign in to');

const write = { [MUTATION_HEADER]: '1' };
const api = (path: string): string => `/api${clusterPath(CLUSTER)}${path}`;
const appApi = `/apps/part-of/${NAMESPACE}/${APP}`;

interface Target {
  kind: string;
  name: string;
  before?: string;
  after?: string;
  left?: boolean;
  refused?: boolean;
}
interface Plan {
  token: string;
  facts: { verb: string; count: number; targets?: Target[]; confirmation?: { kind: string; expected?: string } };
}
interface Outcome {
  succeeded: number;
  failed: number;
  summary?: string;
}

function workload(kind: 'Deployment' | 'StatefulSet', name: string, replicas: number): string {
  return [
    'apiVersion: apps/v1',
    `kind: ${kind}`,
    'metadata:',
    `  name: ${name}`,
    `  namespace: ${NAMESPACE}`,
    `  labels: {app.kubernetes.io/part-of: ${APP}}`,
    'spec:',
    `  replicas: ${String(replicas)}`,
    ...(kind === 'StatefulSet' ? [`  serviceName: ${name}`] : []),
    `  selector: {matchLabels: {app: ${name}}}`,
    '  template:',
    `    metadata: {labels: {app: ${name}}}`,
    '    spec:',
    '      terminationGracePeriodSeconds: 0',
    '      containers: [{name: c, image: "registry.k8s.io/pause:3.10", resources: {requests: {cpu: 5m, memory: 8Mi}, limits: {memory: 16Mi}}}]',
  ].join('\n');
}

const CRONJOB = [
  'apiVersion: batch/v1',
  'kind: CronJob',
  'metadata:',
  '  name: nightly',
  `  namespace: ${NAMESPACE}`,
  `  labels: {app.kubernetes.io/part-of: ${APP}}`,
  'spec:',
  '  schedule: "0 4 * * *"',
  '  jobTemplate:',
  '    spec:',
  '      template:',
  '        spec:',
  '          restartPolicy: Never',
  '          containers: [{name: c, image: "registry.k8s.io/pause:3.10"}]',
].join('\n');

async function create(request: APIRequestContext, document: string): Promise<void> {
  const preview = await request.post(api('/create/preview'), { headers: write, data: { document } });
  expect(preview.status(), `create preview: ${await preview.text()}`).toBe(200);
  const plan = (await preview.json()) as Plan;
  const apply = await request.post(api('/create/apply'), { headers: write, data: { token: plan.token } });
  expect(apply.status(), `create apply: ${await apply.text()}`).toBe(200);
}

async function plan(request: APIRequestContext, verb: 'stop' | 'start'): Promise<Plan> {
  const preview = await request.post(api(`${appApi}/preview`), { headers: write, data: { verb } });
  expect(preview.status(), `${verb} preview: ${await preview.text()}`).toBe(200);
  return (await preview.json()) as Plan;
}

async function act(request: APIRequestContext, made: Plan): Promise<Outcome> {
  const done = await request.post(api(`${appApi}/act`), { headers: write, data: { token: made.token } });
  expect(done.status(), `act: ${await done.text()}`).toBe(200);
  return (await done.json()) as Outcome;
}

/** Each object's before and after, as the plan read them off the cluster. */
function changes(made: Plan): Record<string, string> {
  const out: Record<string, string> = {};
  for (const target of made.facts.targets ?? []) out[target.name] = `${target.before ?? ''} -> ${target.after ?? ''}`;
  return out;
}

test('an application stops to 0 and suspended, and starts back to exactly what it ran', async ({ page }) => {
  test.skip(CLUSTER === '', 'KT_E2E_CLUSTER is not set');
  test.setTimeout(300_000);
  const request = page.request;

  const switchPath = api('/settings/apps');
  const before = (await (await request.get(switchPath)).json()) as { enabled: boolean };
  if (!before.enabled) {
    const on = await request.put(switchPath, { headers: write, data: { enabled: true } });
    expect(on.status(), 'Applications is off and the console would not turn it on').toBe(200);
  }

  let created = false;
  try {
    await create(request, `apiVersion: v1\nkind: Namespace\nmetadata:\n  name: ${NAMESPACE}\n`);
    created = true;
    await create(request, workload('Deployment', 'server', 3));
    await create(request, workload('Deployment', 'map', 1));
    await create(request, workload('StatefulSet', 'db', 2));
    await create(request, CRONJOB);

    // Stop: every object, before and after.
    const stop = await plan(request, 'stop');
    expect(stop.facts.count).toBe(4);
    expect(changes(stop)).toEqual({
      server: '3 -> 0', map: '1 -> 0', db: '2 -> 0', nightly: 'active -> suspended',
    });
    const stopped = await act(request, stop);
    expect(stopped, JSON.stringify(stopped)).toMatchObject({ succeeded: 4, failed: 0 });

    // The page now offers Start and not Stop, and the browser draws it.
    await page.goto(`${clusterPath(CLUSTER)}/apps/part-of/${NAMESPACE}/${APP}`);
    await expect(page.locator('[data-app-switch="start"] button')).toBeVisible({ timeout: 30_000 });
    await expect(page.locator('[data-app-switch="stop"]')).toHaveCount(0);

    // Start: read back off the cluster as it is now - 0 and suspended - and
    // what it will put back.
    const start = await plan(request, 'start');
    expect(changes(start)).toEqual({
      server: '0 -> 3', map: '0 -> 1', db: '0 -> 2', nightly: 'suspended -> active',
    });
    const started = await act(request, start);
    expect(started, JSON.stringify(started)).toMatchObject({ succeeded: 4, failed: 0 });

    // Running again, exactly: the next Stop reads 3, 1, 2 and active.
    expect(changes(await plan(request, 'stop'))).toEqual({
      server: '3 -> 0', map: '1 -> 0', db: '2 -> 0', nightly: 'active -> suspended',
    });
  } finally {
    if (created) {
      const target = { kind: 'namespaces', name: NAMESPACE };
      const preview = await request.post(api('/actions/preview'), { headers: write, data: { verb: 'delete', target } });
      if (preview.ok()) {
        const made = (await preview.json()) as Plan;
        const confirmed = made.facts.confirmation?.expected;
        await request.post(api('/actions'), {
          headers: write,
          data: confirmed === undefined ? { token: made.token } : { token: made.token, confirmed },
        });
      }
      // Gone before the next spec: its pods, terminating, would otherwise be
      // the first rows of a list another spec opens.
      await expect
        .poll(
          async () => {
            const read = await request.get(api(`/r/namespaces/${NAMESPACE}`));
            if (read.status() === 404) return 'gone';
            const body = (await read.json()) as { state?: string };
            return body.state === 'absent' ? 'gone' : 'there';
          },
          { timeout: 120_000, intervals: [1_000] },
        )
        .toBe('gone');
    }
    if (!before.enabled) await request.put(switchPath, { headers: write, data: { enabled: false } });
  }
});
