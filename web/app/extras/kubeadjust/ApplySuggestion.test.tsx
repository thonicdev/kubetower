import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, describe, expect, it, vi, onTestFinished } from 'vitest';

import { installKeyboardStack } from '../../../ui/src/keyboard/stack';
import { ApplySuggestion } from './ApplySuggestion';
import type { Applied, Row } from './data';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const row: Row = {
  workload: 'api',
  workloadKind: 'Deployment',
  namespace: 'shop',
  pod: 'api-1',
  podCount: 3,
  container: 'app',
  resource: 'Memory',
  kind: 'overkill',
  action: 'Reduce request',
  message: '',
  current: '2.00 GiB',
  suggested: '768 MiB',
  appliesToBoth: false,
  warnings: [],
  kubectl: 'kubectl set resources deployment/api -c app --requests=memory=768Mi -n shop',
  scope: 'Deployment api · shop',
  confidence: 'high',
  insufficientData: false,
};
const seen: Applied = {
  changes: [{ field: 'request', from: '2.00 GiB', to: '768 MiB' }],
  restart: 'rolling',
  pods: 3,
  managedBy: '',
  managerName: '',
  pin: { uid: 'u', value: '4' },
  applied: false,
  limits: { broken: [], unread: '' },
};
const BASE = '/x/kind/kubeadjust/workload/deployments/shop/api/resources';

const json = (status: number, body: unknown): Response => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

function stub(...replies: (() => Response | Promise<Response>)[]): { url: string; method: string; body: unknown }[] {
  const asked: { url: string; method: string; body: unknown }[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      asked.push({ url: typeof input === 'string' ? input : input.toString(), method: init?.method ?? 'GET', body: JSON.parse(String(init?.body)) });
      return Promise.resolve(replies[asked.length - 1]?.() ?? json(599, {}));
    }),
  );
  return asked;
}

function mount(over: Partial<Row> = {}, readOnly: boolean | 'not known' = false): { invalidated: ReturnType<typeof vi.fn> } {
  const client = new QueryClient();
  const invalidated = vi.fn(() => Promise.resolve());
  client.invalidateQueries = invalidated as never;
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <ApplySuggestion cluster="kind" row={{ ...row, ...over }} readOnly={readOnly === 'not known' ? undefined : readOnly} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return { invalidated };
}

const open = (): void => {
  fireEvent.click(screen.getByRole('button', { name: /^Apply to api/ }));
};
const dialog = (): HTMLElement => screen.getByRole('dialog');

describe('Apply a suggestion', () => {
  it('says which limit refuses the new pods, before the change and after it', async () => {
    const limits = { broken: [{ limitRange: 'team-bounds', container: 'app', says: 'minimum memory usage per Container is 1Gi, but request is 768Mi' }], unread: '' };
    stub(
      () => json(200, { ...seen, limits }),
      () => json(200, { ...seen, applied: true, limits }),
    );
    mount();
    open();
    const apply = await screen.findByRole('button', { name: 'Apply, restart 3 pods' });
    const told = (): string => dialog().querySelector('[data-limits]')?.textContent ?? '';
    expect(told()).toBe(`team-bounds app${limits.broken[0]?.says ?? ''}`);
    expect(dialog().querySelector('[data-limits] [data-mark="bad"]')).not.toBeNull();
    fireEvent.click(apply);
    await screen.findByRole('heading', { name: 'Applied, new pods refused' });
    expect(told()).toContain('minimum memory usage per Container is 1Gi, but request is 768Mi');
  });

  it('says that the LimitRanges were not read, and nothing where the change keeps to them', async () => {
    stub(
      () => json(200, { ...seen, limits: { broken: [], unread: 'you may not list limitranges' } }),
      () => json(200, { ...seen, applied: true }),
    );
    mount();
    open();
    const apply = await screen.findByRole('button', { name: 'Apply, restart 3 pods' });
    expect(dialog().querySelector('[data-limits]')?.textContent).toBe('Not checked: you may not list limitranges');
    expect(dialog().querySelector('[data-limits] [data-mark="warn"]')).not.toBeNull();
    fireEvent.click(apply);
    await screen.findByRole('heading', { name: 'Applied' });
    expect(dialog().querySelector('[data-limits]')).toBeNull();
  });

  it('asks for the dry run alone, and draws what it answered before anything is applied', async () => {
    const asked = stub(() => json(200, { ...seen, managedBy: 'Argo CD application', managerName: 'shop-app' }));
    mount();
    expect(asked).toHaveLength(0);
    open();
    await screen.findByText('Accepted');
    // The browser names the suggestion and sends no value of its own.
    expect(asked).toEqual([{ url: `${BASE}/preview`, method: 'POST', body: { command: row.kubectl } }]);
    const text = dialog().textContent;
    for (const said of ['Memory request', '2.00 GiB → 768 MiB', '3 pods, rolling', 'Argo CD application shop-app', row.kubectl]) expect(text).toContain(said);
    fireEvent.click(within(dialog()).getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(asked).toHaveLength(1);
  });

  it('applies on the object previewed once confirmed, then reads the page again', async () => {
    const asked = stub(
      () => json(200, seen),
      () => json(200, { ...seen, applied: true }),
    );
    const { invalidated } = mount();
    open();
    fireEvent.click(await screen.findByRole('button', { name: 'Apply, restart 3 pods' }));
    await screen.findByRole('heading', { name: 'Applied' });
    expect(asked[1]).toEqual({ url: `${BASE}?confirm=confirm`, method: 'POST', body: { command: row.kubectl, pin: seen.pin } });
    expect(within(dialog()).getByRole('link', { name: 'Open Deployment' }).getAttribute('href')).toBe('/c/kind/deployments/shop/api');
    expect(invalidated).not.toHaveBeenCalled();
    // Done: there is nothing left to cancel.
    expect(dialog().querySelector('[data-dialog-cancel]')?.textContent).toBe('Close');
    fireEvent.click(within(dialog()).getAllByRole('button', { name: 'Close' })[0] as HTMLElement);
    expect(invalidated).toHaveBeenCalledWith({ queryKey: ['kubeadjust', 'kind'] });
  });

  it("says the cluster's refusal of the dry run, and offers no way to apply", async () => {
    stub(() => json(422, { code: 'apply_refused', message: 'minimum memory usage per Container is 1Gi' }));
    mount();
    open();
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain('minimum memory usage per Container is 1Gi');
    expect(screen.getByRole('heading', { name: 'Refused by the cluster' })).toBeTruthy();
    expect(within(dialog()).queryByRole('button', { name: /^Apply|Check again/ })).toBeNull();
  });

  it('offers another check, never another write, once the workload changed', async () => {
    const asked = stub(
      () => json(200, seen),
      () => json(409, { code: 'apply_changed', message: 'The workload changed in the meantime.' }),
      () => json(200, seen),
    );
    mount();
    open();
    fireEvent.click(await screen.findByRole('button', { name: 'Apply, restart 3 pods' }));
    await screen.findByRole('heading', { name: 'Changed since' });
    expect(within(dialog()).queryByRole('button', { name: /^Apply/ })).toBeNull();
    fireEvent.click(within(dialog()).getByRole('button', { name: 'Check again' }));
    await screen.findByText('Accepted');
    expect(asked.map((a) => a.url)).toEqual([`${BASE}/preview`, `${BASE}?confirm=confirm`, `${BASE}/preview`]);
  });

  it('says on the row that the person may not edit it, once the cluster said so', async () => {
    stub(() => json(403, { code: 'apply_denied', message: 'The cluster does not allow you to change this workload.' }));
    mount();
    open();
    await screen.findByRole('heading', { name: 'Not allowed to edit' });
    fireEvent.click(within(dialog()).getAllByRole('button', { name: 'Close' })[0] as HTMLElement);
    expect(document.querySelector('[data-apply-denied]')?.textContent).toBe('Not allowed to edit');
    expect(screen.queryByRole('button', { name: /^Apply/ })).toBeNull();
    expect(screen.getByRole('button', { name: 'Copy command' })).toBeTruthy();
  });

  const closeAll = (): HTMLElement[] => within(dialog()).queryAllByRole('button', { name: 'Close' });

  it.each([
    ['a connection cut', () => Promise.reject<Response>(new TypeError('Failed to fetch'))],
    ["a proxy's page", () => new Response('<h1>504</h1>', { status: 504, headers: { 'Content-Type': 'text/html' } })],
    ["the console's own", () => json(502, { code: 'apply_unanswered', message: 'No answer came back: the change may have been made.' })],
  ])('says neither applied nor not applied once the answer to the write is lost: %s', async (_, lost) => {
    const asked = stub(() => json(200, seen), lost, () => json(409, { code: 'apply_no_change', message: 'Nothing to change' }));
    const { invalidated } = mount();
    open();
    fireEvent.click(await screen.findByRole('button', { name: 'Apply, restart 3 pods' }));
    await screen.findByRole('heading', { name: 'Result not known' });
    expect(screen.getByRole('alert').textContent).toBe('No answer came back: the change may have been made.');
    expect(screen.getByRole('alert').querySelector('[data-mark="warn"]')).not.toBeNull();
    expect(dialog().textContent).not.toMatch(/applied/i);
    // Looked at again, never sent again.
    fireEvent.click(within(dialog()).getByRole('button', { name: 'Check again' }));
    await screen.findByRole('heading', { name: 'Already in place' });
    expect(screen.getByRole('alert').textContent).toBe('Nothing to change');
    // With the object it was sent for: another one of that name is not it.
    expect(asked[2]).toEqual({ url: `${BASE}/preview`, method: 'POST', body: { command: row.kubectl, pin: seen.pin } });
    // The page's older value is not drawn as the one before.
    expect(dialog().textContent).not.toContain('→');
    expect(screen.getByRole('alert').querySelector('[data-mark="ok"]')).not.toBeNull();
    expect(within(dialog()).queryByRole('button', { name: /^Apply|Check again/ })).toBeNull();
    fireEvent.click(closeAll()[0] as HTMLElement);
    expect(invalidated).toHaveBeenCalledTimes(1);
    // Opened anew, nothing has been sent.
    open();
    await vi.waitFor(() => {
      expect(asked[3]?.body).toEqual({ command: row.kubectl });
    });
  });

  it('says a dry run that got no answer changed nothing', async () => {
    stub(() => Promise.reject<Response>(new TypeError('Failed to fetch')));
    mount();
    open();
    await screen.findByRole('heading', { name: 'Not applied' });
    expect(within(dialog()).getByRole('button', { name: 'Check again' })).toBeTruthy();
  });

  it("says in the console's words what it does not ask for, and offers nothing to press again", async () => {
    stub(() => json(422, { code: 'apply_unmade', message: 'Deployment api runs this ReplicaSet: change that one instead' }));
    const { invalidated } = mount();
    open();
    await screen.findByRole('heading', { name: 'Not applied' });
    expect(screen.getByRole('alert').textContent).toContain('Deployment api runs this ReplicaSet');
    expect(within(dialog()).queryByRole('button', { name: /^Apply|Check again/ })).toBeNull();
    fireEvent.click(closeAll()[0] as HTMLElement);
    expect(invalidated).toHaveBeenCalledTimes(1);
  });

  it('stays open while the change is being sent, with the keyboard in it, and says how it ended', async () => {
    let answer: (r: Response) => void = () => {};
    const asked = stub(
      () => json(200, seen),
      () => new Promise<Response>((done) => (answer = done)),
    );
    onTestFinished(installKeyboardStack());
    mount();
    open();
    const apply = await screen.findByRole<HTMLButtonElement>('button', { name: 'Apply, restart 3 pods' });
    apply.focus();
    fireEvent.click(apply);
    await waitFor(() => expect(document.querySelector('[data-apply-step="sending"]')).not.toBeNull());
    expect(apply.disabled).toBe(true);
    expect(within(dialog()).getByRole<HTMLButtonElement>('button', { name: 'Cancel' }).disabled).toBe(true);
    expect(closeAll()).toHaveLength(0);
    expect(document.activeElement).toBe(document.querySelector('[data-apply-step]'));
    fireEvent.keyDown(document.activeElement as Element, { key: 'Escape' });
    expect(screen.queryByRole('dialog')).not.toBeNull();
    answer(json(200, { ...seen, applied: true }));
    await screen.findByRole('heading', { name: 'Applied' });
    expect(asked).toHaveLength(2);
    fireEvent.keyDown(document.activeElement as Element, { key: 'Escape' });
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('says after a minute that the result is not known, and draws the answer if it still comes', async () => {
    let answer: (r: Response) => void = () => {};
    stub(
      () => json(200, seen),
      () => new Promise<Response>((done) => (answer = done)),
    );
    mount();
    open();
    const apply = await screen.findByRole('button', { name: 'Apply, restart 3 pods' });
    vi.useFakeTimers();
    onTestFinished(() => void vi.useRealTimers());
    fireEvent.click(apply);
    await act(() => vi.advanceTimersByTimeAsync(59_000));
    expect(document.querySelector('[data-apply-step="sending"]')).not.toBeNull();
    await act(() => vi.advanceTimersByTimeAsync(2_000));
    expect(screen.getByRole('heading', { name: 'Result not known' })).toBeTruthy();
    expect(closeAll().length).toBeGreaterThan(0);
    answer(json(200, { ...seen, applied: true }));
    await act(() => vi.advanceTimersByTimeAsync(10));
    expect(screen.getByRole('heading', { name: 'Applied' })).toBeTruthy();
  });

  it('still says it was applied a minute after the answer came', async () => {
    stub(
      () => json(200, seen),
      () => json(200, { ...seen, applied: true }),
    );
    mount();
    open();
    const apply = await screen.findByRole('button', { name: 'Apply, restart 3 pods' });
    vi.useFakeTimers();
    onTestFinished(() => void vi.useRealTimers());
    fireEvent.click(apply);
    await act(() => vi.advanceTimersByTimeAsync(10));
    expect(screen.getByRole('heading', { name: 'Applied' })).toBeTruthy();
    await act(() => vi.advanceTimersByTimeAsync(61_000));
    expect(screen.getByRole('heading', { name: 'Applied' })).toBeTruthy();
  });

  it('draws no answer that arrives after its dialog was closed', async () => {
    let answer: (r: Response) => void = () => {};
    stub(() => new Promise<Response>((done) => (answer = done)));
    mount();
    open();
    fireEvent.click(within(dialog()).getByRole('button', { name: 'Cancel' }));
    answer(json(200, seen));
    await new Promise((done) => setTimeout(done, 20));
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it.each([
    [{ restart: 'recreate', pods: 2 }, '2 pods, all stopped at once', 'Apply, restart 2 pods'],
    [{ restart: 'on-delete', pods: 0 }, 'Each pod once it is deleted', 'Apply'],
    [{ restart: 'next-run', pods: 0 }, 'No pod, from the next run on', 'Apply'],
    [{ restart: 'paused', pods: 0 }, 'Once the rollout is resumed', 'Apply'],
    [{ restart: 'none', pods: 0 }, 'No pod, new ones only', 'Apply'],
    [{ restart: 'rolling', pods: 0 }, 'No pod', 'Apply'],
  ] as const)('says how it restarts: %o', async (over, words, button) => {
    stub(() => json(200, { ...seen, ...over }));
    mount();
    open();
    expect(await screen.findByRole('button', { name: button })).toBeTruthy();
    expect(dialog().textContent).toContain(words);
  });

  it('offers no Apply on a read-only cluster nor before it is known, and none for a Job', async () => {
    mount({}, true);
    expect(screen.queryByRole('button', { name: /^Apply/ })).toBeNull();
    expect(screen.getByRole('button', { name: 'Copy command' })).toBeTruthy();
    cleanup();
    mount({}, 'not known');
    expect(screen.queryByRole('button', { name: /^Apply/ })).toBeNull();
    cleanup();
    mount({ workloadKind: 'Job', kubectl: '' });
    await waitFor(() => expect(screen.getByText('No command for a Job')).toBeTruthy());
    expect(screen.queryByRole('button')).toBeNull();
  });
});
