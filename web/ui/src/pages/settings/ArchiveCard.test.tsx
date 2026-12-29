import { fireEvent, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { resetKeyboardStack } from '../../keyboard/stack';
import { mountApp } from '../../testing/harness';

/**
 * Settings › General's Archive and Tools: a switch acts at once, a value has a
 * Save once it has changed, a refused write is said beside its setting, and a
 * write that deletes days is asked about first.
 */

afterEach(() => {
  vi.unstubAllGlobals();
  resetKeyboardStack();
});

interface Reply {
  status: number;
  body: unknown;
}

interface Kept {
  general: { archiveEnabled: boolean; captureLogs: boolean; retentionDays: number };
  image: string;
}

const CHOICES = [
  { days: 3, label: '3 days' },
  { days: 7, label: '7 days' },
  { days: 30, label: '30 days' },
];

function answer(kept: Kept): object {
  return {
    general: kept.general,
    retentionChoices: CHOICES,
    archive: { state: 'ok', data: { path: '/state/archive', bytes: 4194304, days: 6, oldestAt: '2026-09-06T00:00:00Z', writesRefused: false } },
    nodeShell: { enabled: true, available: true, image: kept.image, defaultImage: 'alpine:3.24' },
    info: { statePath: '/state', statePersistent: true, kubeconfigFiles: [], listenAddress: '127.0.0.1:5823', withoutPassword: true, version: 'kubetower test', development: false },
  };
}

/** The 409 of a write that deletes days. */
function stale(token: string, days: string, code = 'plan_changed'): Reply {
  const headline = `The next cleanup deletes ${days} of the archive.`;
  return {
    status: 409,
    body: {
      status: 409,
      title: 'Conflict',
      code,
      detail: 'days would be deleted',
      plan: {
        token,
        expiresAt: '2999-01-01T00:00:00Z',
        sentence: headline,
        facts: {
          verb: 'delete',
          button: `Delete ${days}`,
          headline,
          targets: [{ kind: 'archive', name: days, note: '3.0 MiB' }],
          count: 1,
          destructive: true,
          irreversible: true,
          confirmation: { kind: 'acknowledge' },
        },
      },
    },
  };
}

const REFUSED: Reply = {
  status: 500,
  body: { status: 500, title: 'Not saved', code: 'not_saved', detail: 'the state directory is read-only' },
};

/** A console that keeps what it is sent, unless `refuse` answers instead. */
function serve(kept: Partial<Kept> = {}, refuse: (body: Record<string, unknown>) => Reply | Promise<Reply> | undefined = () => undefined): Record<string, unknown>[] {
  const sent: Record<string, unknown>[] = [];
  const now: Kept = { general: { archiveEnabled: true, captureLogs: false, retentionDays: 7 }, image: 'busybox:1.36', ...kept };
  vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
    const raw = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
    const path = raw.split('?')[0] ?? raw;
    const json = (status: number, body: unknown) =>
      Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' } }));
    if (init?.method === 'PUT') {
      const body = JSON.parse(String(init.body)) as Record<string, unknown>;
      sent.push(body);
      const no = refuse(body);
      if (no instanceof Promise) return no.then((late) => json(late.status, late.body));
      if (no !== undefined) return json(no.status, no.body);
      if (path === '/api/settings/nodeshell') {
        now.image = String(body.image);
        return json(200, { enabled: true, available: true, image: now.image, defaultImage: 'alpine:3.24' });
      }
      const write = { ...body };
      delete write.token;
      now.general = { ...now.general, ...write };
      return json(200, answer(now));
    }
    const reads: Record<string, unknown> = {
      '/api/session': { identity: 'alice', idleExpiresAt: '2999-01-01T00:00:00Z', absoluteExpiresAt: '2999-01-01T00:00:00Z' },
      '/api/settings': answer(now),
      '/api/clusters': { state: 'ok', items: [{ name: 'prod', label: 'prod', state: 'ok' }] },
    };
    return path in reads ? json(200, reads[path]) : json(404, { status: 404, title: 'Not Found' });
  });
  return sent;
}

async function line(setting: string): Promise<HTMLElement> {
  await waitFor(() => {
    expect(document.querySelector(`[data-setting="${setting}"]`)).not.toBeNull();
  });
  return document.querySelector(`[data-setting="${setting}"]`) as HTMLElement;
}

const select = (at: HTMLElement): HTMLSelectElement => within(at).getByRole('combobox');
const saveIn = (at: HTMLElement): HTMLElement | null => within(at).queryByRole('button', { name: 'Save' });
const dialog = (): HTMLElement | null => document.querySelector<HTMLElement>('[role="dialog"]');
function pressIn(at: HTMLElement | null, name: string): void {
  if (at === null) throw new Error('no dialog is open');
  fireEvent.click(within(at).getByRole('button', { name }));
}
async function asked(): Promise<HTMLElement> {
  await waitFor(() => {
    expect(dialog()).not.toBeNull();
  });
  return dialog() as HTMLElement;
}

describe('one way to save', () => {
  it('a switch acts at once, and draws what the console kept', async () => {
    const sent = serve();
    mountApp('/settings/general');
    const at = await line('archiveEnabled');
    expect(saveIn(at)).toBeNull();
    fireEvent.click(within(at).getByRole('switch'));
    await waitFor(() => {
      expect(within(at).getByRole('switch').getAttribute('aria-checked')).toBe('false');
    });
    expect(sent).toEqual([{ archiveEnabled: false }]);
    // The capture has nothing to write to while the archive is off.
    const capture = within(await line('captureLogs')).getByRole<HTMLButtonElement>('switch');
    expect(capture.disabled || capture.getAttribute('aria-disabled') === 'true').toBe(true);
  });

  it('two switches pressed in a row are both saved', async () => {
    const sent = serve({ general: { archiveEnabled: true, captureLogs: true, retentionDays: 7 } });
    mountApp('/settings/general');
    fireEvent.click(within(await line('captureLogs')).getByRole('switch'));
    fireEvent.click(within(await line('archiveEnabled')).getByRole('switch'));
    await waitFor(() => {
      expect(sent).toEqual([{ captureLogs: false }, { archiveEnabled: false }]);
    });
  });

  it('a picked duration shows Save only while it differs, and sends it alone', async () => {
    const sent = serve();
    mountApp('/settings/general');
    const at = await line('retentionDays');
    expect(saveIn(at)).toBeNull();
    fireEvent.change(select(at), { target: { value: '30' } });
    expect(saveIn(at)).not.toBeNull();
    fireEvent.change(select(at), { target: { value: '7' } });
    expect(saveIn(at)).toBeNull();
    fireEvent.change(select(at), { target: { value: '30' } });
    expect(sent).toEqual([]);
    pressIn(at, 'Save');
    await waitFor(() => {
      expect(at.textContent).toContain('Saved');
    });
    expect(sent).toEqual([{ retentionDays: 30 }]);
    expect(select(at).value).toBe('30');
    expect(saveIn(at)).toBeNull();
  });

  it('a typed image shows Save only once it differs, and an emptied one is sent empty', async () => {
    const sent = serve();
    mountApp('/settings/general');
    const at = await line('nodeShell');
    const field = within(at).getByRole<HTMLInputElement>('textbox');
    expect(saveIn(at)).toBeNull();
    fireEvent.change(field, { target: { value: 'busybox:1.36 ' } });
    expect(saveIn(at)).toBeNull();
    fireEvent.change(field, { target: { value: '' } });
    pressIn(at, 'Save');
    await waitFor(() => {
      expect(at.textContent).toContain('Saved');
    });
    expect(sent).toEqual([{ enabled: true, image: '' }]);
  });
});

describe('a refused save is said beside what changed', () => {
  it('leaves the switch where it was', async () => {
    serve({}, () => REFUSED);
    mountApp('/settings/general');
    const at = await line('captureLogs');
    fireEvent.click(within(at).getByRole('switch'));
    await waitFor(() => {
      expect(within(at).getByRole('alert').textContent).toContain('read-only');
    });
    expect(within(at).getByRole('switch').getAttribute('aria-checked')).toBe('false');
    expect(document.querySelectorAll('#page [role="alert"]')).toHaveLength(1);
  });

  it('keeps the picked duration and the typed image, ready to save again', async () => {
    serve({}, () => REFUSED);
    mountApp('/settings/general');
    const keep = await line('retentionDays');
    fireEvent.change(select(keep), { target: { value: '30' } });
    pressIn(keep, 'Save');
    const shell = await line('nodeShell');
    fireEvent.change(within(shell).getByRole('textbox'), { target: { value: 'debian:13' } });
    pressIn(shell, 'Save');
    await waitFor(() => {
      expect(within(keep).getByRole('alert').textContent).toContain('read-only');
      expect(within(shell).getByRole('alert').textContent).toContain('read-only');
    });
    expect(select(keep).value).toBe('30');
    expect(within(shell).getByRole<HTMLInputElement>('textbox').value).toBe('debian:13');
    expect(saveIn(keep)).not.toBeNull();
    expect(saveIn(shell)).not.toBeNull();
  });
});

describe('what a save leaves behind', () => {
  it('a value not written down is said so, and never Saved', async () => {
    const now = answer({ general: { archiveEnabled: true, captureLogs: false, retentionDays: 30 }, image: '' });
    serve({}, () => ({ status: 200, body: { ...now, applied: { persisted: false, note: 'will not survive a restart' } } }));
    mountApp('/settings/general');
    const at = await line('retentionDays');
    fireEvent.change(select(at), { target: { value: '30' } });
    pressIn(at, 'Save');
    await waitFor(() => {
      expect(at.textContent).toContain('will not survive a restart');
    });
    expect(at.textContent).not.toContain('Saved');
  });

  it('a refusal goes once another value is picked', async () => {
    serve({}, () => REFUSED);
    mountApp('/settings/general');
    const at = await line('retentionDays');
    fireEvent.change(select(at), { target: { value: '30' } });
    pressIn(at, 'Save');
    await waitFor(() => {
      expect(within(at).getByRole('alert').textContent).toContain('read-only');
    });
    fireEvent.change(select(at), { target: { value: '7' } });
    await waitFor(() => {
      expect(within(at).queryByRole('alert')).toBeNull();
    });
  });

  it('gives the keyboard to the list once Save is gone', async () => {
    serve();
    mountApp('/settings/general');
    const at = await line('retentionDays');
    fireEvent.change(select(at), { target: { value: '30' } });
    saveIn(at)?.focus();
    pressIn(at, 'Save');
    await waitFor(() => {
      expect(document.activeElement).toBe(select(at));
    });
  });
});

describe('a write that deletes days is asked about first', () => {
  it('cannot be called off once it is agreed to', async () => {
    let settle: (reply: Reply) => void = () => undefined;
    serve({}, (body) =>
      body.token === undefined
        ? stale('four', '4 days')
        : new Promise<Reply>((resolve) => {
            settle = resolve;
          }),
    );
    mountApp('/settings/general');
    const at = await line('retentionDays');
    fireEvent.change(select(at), { target: { value: '3' } });
    pressIn(at, 'Save');
    const open = await asked();
    const cancel = within(open).getByRole<HTMLButtonElement>('button', { name: 'Cancel' });
    expect(cancel.disabled).toBe(false);
    pressIn(open, 'Delete 4 days');
    await waitFor(() => {
      expect(cancel.disabled).toBe(true);
    });
    fireEvent.keyDown(document.body, { key: 'Escape' });
    expect(dialog()).not.toBeNull();
    settle(REFUSED);
    await waitFor(() => {
      expect(cancel.disabled).toBe(false);
    });
    pressIn(dialog(), 'Cancel');
    await waitFor(() => {
      expect(dialog()).toBeNull();
    });
  });

  it('says when the plan could not be asked for again', async () => {
    let first = true;
    serve({}, () => {
      if (!first) return REFUSED;
      first = false;
      const plan = stale('four', '4 days');
      (plan.body as { plan: { expiresIn?: number } }).plan.expiresIn = 5;
      return plan;
    });
    mountApp('/settings/general');
    const at = await line('retentionDays');
    fireEvent.change(select(at), { target: { value: '3' } });
    pressIn(at, 'Save');
    await asked();
    await waitFor(() => {
      expect(within(dialog() as HTMLElement).queryByRole('button', { name: 'Ask again' })).not.toBeNull();
    });
    pressIn(dialog(), 'Ask again');
    await waitFor(() => {
      expect(dialog()?.textContent).toContain('the state directory is read-only');
    });
  });

  const needsToken = (body: Record<string, unknown>): Reply | undefined =>
    body.token === 'four' ? undefined : stale('four', '4 days');

  it('draws the days the server counted, and saves with the plan agreed to', async () => {
    const sent = serve({}, needsToken);
    mountApp('/settings/general');
    const at = await line('retentionDays');
    fireEvent.change(select(at), { target: { value: '3' } });
    pressIn(at, 'Save');
    expect((await asked()).textContent).toContain('deletes 4 days of the archive');
    // A question, not a failure.
    expect(at.querySelector('[role="alert"]')).toBeNull();
    pressIn(dialog(), 'Delete 4 days');
    await waitFor(() => {
      expect(dialog()).toBeNull();
    });
    expect(sent).toEqual([{ retentionDays: 3 }, { retentionDays: 3, token: 'four' }]);
    expect(select(at).value).toBe('3');
  });

  it('Cancel sends nothing more, and keeps the picked value unsaved', async () => {
    const sent = serve({}, needsToken);
    mountApp('/settings/general');
    const at = await line('retentionDays');
    fireEvent.change(select(at), { target: { value: '3' } });
    pressIn(at, 'Save');
    await asked();
    pressIn(dialog(), 'Cancel');
    await waitFor(() => {
      expect(dialog()).toBeNull();
    });
    expect(sent).toEqual([{ retentionDays: 3 }]);
    expect(select(at).value).toBe('3');
    expect(saveIn(at)).not.toBeNull();
    expect(at.querySelector('[role="alert"]')).toBeNull();
  });

  it('asks again where more days went over the limit since', async () => {
    const sent = serve({}, (body) => (body.token === 'five' ? undefined : body.token === 'four' ? stale('five', '5 days') : stale('four', '4 days')));
    mountApp('/settings/general');
    const at = await line('retentionDays');
    fireEvent.change(select(at), { target: { value: '3' } });
    pressIn(at, 'Save');
    await asked();
    pressIn(dialog(), 'Delete 4 days');
    await waitFor(() => {
      expect(dialog()?.textContent).toContain('deletes 5 days of the archive');
    });
    // The dialog holds its button a moment when the days changed under it.
    const agree = within(dialog() as HTMLElement).getByRole<HTMLButtonElement>('button', { name: 'Delete 5 days' });
    expect(agree.disabled).toBe(true);
    await waitFor(() => {
      expect(agree.disabled).toBe(false);
    }, { timeout: 5000 });
    pressIn(dialog(), 'Delete 5 days');
    await waitFor(() => {
      expect(dialog()).toBeNull();
    });
    expect(sent.map((one) => one.token)).toEqual([undefined, 'four', 'five']);
  });

  it('says a refusal in the dialog, which stays', async () => {
    serve({}, (body) => (body.token === undefined ? stale('four', '4 days') : REFUSED));
    mountApp('/settings/general');
    const at = await line('retentionDays');
    fireEvent.change(select(at), { target: { value: '3' } });
    pressIn(at, 'Save');
    await asked();
    pressIn(dialog(), 'Delete 4 days');
    await waitFor(() => {
      expect(dialog()?.textContent).toContain('the state directory is read-only');
    });
  });

  it('asks before turning the archive back on over older days', async () => {
    const sent = serve({ general: { archiveEnabled: false, captureLogs: false, retentionDays: 7 } }, needsToken);
    mountApp('/settings/general');
    const at = await line('archiveEnabled');
    fireEvent.click(within(at).getByRole('switch'));
    await asked();
    expect(within(at).getByRole('switch', { hidden: true }).getAttribute('aria-checked')).toBe('false');
    pressIn(dialog(), 'Delete 4 days');
    await waitFor(() => {
      expect(within(at).getByRole('switch').getAttribute('aria-checked')).toBe('true');
    });
    expect(sent).toEqual([{ archiveEnabled: true }, { archiveEnabled: true, token: 'four' }]);
  });
});
