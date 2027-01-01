import { fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { resetKeyboardStack } from '../../keyboard/stack';
import { mountApp } from '../../testing/harness';
import { INSTALL_POLL_MS, INSTALL_TIMEOUT_MS, REFUSED_MS, type UpdateInstall } from './updateInstall';

/**
 * The update's badge, banner and steps (#48, #290): what is drawn for each
 * state of `info.update.install`; by hand, Download and restart is one
 * request; automatic, a ready release offers Restart now.
 */

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  resetKeyboardStack();
});

/** By hand: "Install updates automatically" off (#122). */
const idle: UpdateInstall = {
  phase: 'idle',
  enabled: false,
  when: 'quit',
  password: false,
  supported: true,
  installation: 'linux-appimage',
  ends: { terminals: 0, forwards: 0 },
};

function settings(install: UpdateInstall | undefined, state = 'newer', latest = '0.1.3'): unknown {
  return {
    general: { archiveEnabled: false, captureLogs: false, retentionDays: 7 },
    retentionChoices: [{ days: 7, label: '7 days' }],
    archive: { state: 'empty' },
    nodeShell: { enabled: false, available: false, image: '', defaultImage: 'alpine:3.24' },
    info: {
      statePath: '/state',
      statePersistent: true,
      kubeconfigFiles: [],
      listenAddress: '127.0.0.1:5823',
      withoutPassword: true,
      version: 'kubetower 0.1.2',
      development: false,
      repositoryUrl: 'https://github.com/thonicdev/kubetower',
      documentationUrl: 'https://example.com/docs',
      update: {
        state,
        latest,
        releaseUrl: 'https://github.com/thonicdev/kubetower/releases/tag/0.1.3',
        checking: false,
        ...(install === undefined ? {} : { install }),
      },
    },
  };
}

interface Console {
  sent: { method: string; path: string; body: unknown }[];
  /** Every GET, in order. */
  reads: string[];
  /** What GET /api/settings/update and the next settings read answer. */
  now: { install: UpdateInstall };
  /** The console has stopped: its settings are refused. */
  down: boolean;
}

/** A console whose update is `install`; the writes answer `next(method, path)`. */
function console(
  install: UpdateInstall | undefined,
  next: (
    method: string,
    path: string,
    body: unknown,
  ) => { status: number; body: unknown; now?: UpdateInstall } | Promise<{ status: number; body: unknown; now?: UpdateInstall }> = (_m, _p) => ({
    status: 200,
    body: install,
  }),
  state = 'newer',
  /** GET answers that replace the defaults below. */
  extra: Readonly<Record<string, unknown>> = {},
): Console {
  const out: Console = { sent: [], reads: [], now: { install: install ?? idle }, down: false };
  vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url).split('?')[0] ?? '';
    const method = init?.method ?? 'GET';
    const json = (status: number, body: unknown): Promise<Response> =>
      Promise.resolve(
        new Response(JSON.stringify(body), {
          status,
          headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' },
        }),
      );
    if (method !== 'GET') {
      const body: unknown = init?.body === undefined ? undefined : JSON.parse(String(init.body));
      out.sent.push({ method, path, body });
      return Promise.resolve(next(method, path, body)).then((answer) => {
        if (answer.now !== undefined) out.now.install = answer.now;
        else if (answer.status === 200) out.now.install = answer.body as UpdateInstall;
        return json(answer.status, answer.body);
      });
    }
    out.reads.push(path);
    if (path in extra) return json(200, extra[path]);
    if (out.down && path.startsWith('/api/settings')) return json(500, { status: 500, title: 'Stopped', code: 'stopped', detail: 'the console has stopped' });
    switch (path) {
      case '/api/session':
        return json(200, { identity: 'alice', idleExpiresAt: '2999-01-01T00:00:00Z', absoluteExpiresAt: '2999-01-01T00:00:00Z' });
      case '/api/clusters':
        return json(200, { state: 'ok', items: [{ name: 'prod', label: 'prod', state: 'ok' }, { name: 'staging', label: 'staging', state: 'ok' }] });
      case '/api/settings':
        return json(200, settings(install === undefined ? undefined : out.now.install, state));
      case '/api/settings/update':
        return json(200, out.now.install);
      default:
        return json(404, { status: 404, title: 'Not Found', code: 'not_found', detail: `no stub for ${path}` });
    }
  });
  return out;
}

/**
 * Past INSTALL_TIMEOUT_MS by the wall clock, then one poll, under fake timers:
 * the poll reads the clock, so no three minutes of polls are run (#99).
 */
async function pastTheTimeout(): Promise<void> {
  // The clock's timer armed first, at its full delay, so only the poll's
  // reading of the wall clock can end it.
  await vi.advanceTimersByTimeAsync(0);
  vi.setSystemTime(Date.now() + INSTALL_TIMEOUT_MS);
  await vi.advanceTimersByTimeAsync(INSTALL_POLL_MS);
}

const banner = (): HTMLElement | null => document.querySelector<HTMLElement>('[data-update-banner]');
/** "Install updates automatically" (#122). */
const switchOf = (): HTMLElement | null => document.querySelector<HTMLElement>('[data-install-updates] [role="switch"]');
/** The one control of the screen: the banner's, or on About its update line's. */
const control = (): HTMLElement | null => {
  const all = document.querySelectorAll<HTMLElement>('[data-update-control]');
  expect(all.length).toBeLessThan(2);
  return all[0] ?? null;
};

describe('the badge on Settings', () => {
  it('is drawn while a newer release can be installed, with the version in its tooltip', async () => {
    console(idle);
    mountApp('/c/prod/x/nope');
    await waitFor(() => {
      expect(document.querySelector('a[href^="/settings"] [data-count-badge]')?.textContent).toBe('1');
    });
    const link = document.querySelector('a[href^="/settings"]');
    // The running build and the release it would become (#48).
    expect(link?.getAttribute('title')).toBe('Update available\nRunning: kubetower 0.1.2\nNew: 0.1.3');
    // The badge is not part of the link's name.
    expect(screen.getByRole('link', { name: 'Settings' })).toBe(link);
  });

  it('is not "available" on hover while the release is downloaded, verified or installed (#1095)', async () => {
    for (const [phase, word] of [['downloading', 'Update'], ['verifying', 'Update'], ['installing', 'Update'], ['ready', 'Update available'], ['failed', 'Update available']] as const) {
      console({ ...idle, phase, version: '0.1.3' });
      const { view } = mountApp('/c/prod/x/nope');
      await waitFor(() => {
        expect(document.querySelector('a[href^="/settings"]')?.getAttribute('title'), phase).toBe(`${word}\nRunning: kubetower 0.1.2\nNew: 0.1.3`);
      });
      view.unmount();
      vi.unstubAllGlobals();
    }
  });

  it('names the release the next step is about, where a newer one is out since (#1095)', async () => {
    for (const [phase, version] of [['idle', '0.1.4'], ['downloading', '0.1.3'], ['verifying', '0.1.3'], ['ready', '0.1.3'], ['installing', '0.1.3'], ['failed', '0.1.4'], ['manual', '0.1.3']] as const) {
      const install = { ...idle, phase, ...(phase === 'idle' ? {} : { version: '0.1.3' }) };
      console(install, undefined, 'newer', { '/api/settings': settings(install, 'newer', '0.1.4') });
      const { view } = mountApp('/c/prod/x/nope');
      await waitFor(() => {
        expect(document.querySelector('a[href^="/settings"]')?.getAttribute('title')?.split('\n').at(-1), phase).toBe(`New: ${version}`);
      });
      view.unmount();
      vi.unstubAllGlobals();
    }
  });

  for (const [name, install, state] of [
    ['an automatic update that needs nobody', { ...idle, enabled: true }, 'newer'],
    ['an installation that cannot be updated', { ...idle, supported: false }, 'newer'],
    ['the latest release', idle, 'current'],
    ['no installer at all', undefined, 'newer'],
  ] as const) {
    it(`is not drawn for ${name}`, async () => {
      console(install, undefined, state);
      mountApp('/c/prod/x/nope');
      await waitFor(() => {
        expect(document.querySelector('a[href^="/settings"]')).not.toBeNull();
      });
      // Give the settings read its turn.
      await new Promise((resolve) => setTimeout(resolve, 50));
      expect(document.querySelector('[data-count-badge]')).toBeNull();
    });
  }
});

describe('the banner and its one click', () => {
  it('by hand, asks for download and restart in one request, saying first what it closes', async () => {
    const downloading: UpdateInstall = { ...idle, phase: 'downloading', version: '0.1.3', done: 0, total: 4 };
    const c = console({ ...idle, ends: { terminals: 2, forwards: 1 } }, () => ({ status: 200, body: downloading }));
    mountApp('/settings/general');
    await waitFor(() => {
      expect(banner()?.textContent).toContain('Update available');
    });
    expect(banner()?.textContent).toContain('0.1.3');
    const button = banner()?.querySelector<HTMLButtonElement>('[data-update-download]');
    expect(button?.textContent).toBe('Download and restart');
    // What the restart ends, before the click.
    expect(button?.title).toBe('KubeTower 0.1.3\nCloses 2 terminals · 1 forward');
    expect(banner()?.querySelector('[data-update-ends]')).toBeNull();
    fireEvent.click(button as Element);
    await waitFor(() => {
      expect(control()?.getAttribute('data-update-control')).toBe('downloading');
    });
    // The server carries on to the install: no second request is the page's.
    c.now.install = { ...downloading, phase: 'installing' };
    await waitFor(() => {
      expect(control()?.querySelector('[data-update-step="installing"]') ?? null).not.toBeNull();
    });
    expect(c.sent).toEqual([{ method: 'POST', path: '/api/settings/update/download-and-restart', body: undefined }]);
  });

  it('draws each step in place', async () => {
    for (const [install, step] of [
      [{ ...idle, phase: 'downloading', version: '0.1.3', done: 5 * 1024 * 1024, total: 20 * 1024 * 1024 }, 'downloading'],
      [{ ...idle, phase: 'verifying', version: '0.1.3' }, 'verifying'],
      [{ ...idle, phase: 'installing', version: '0.1.3' }, 'installing'],
      [{ ...idle, phase: 'failed', reason: 'kubetower-0.1.3-x86_64.AppImage does not match its signed sha256' }, 'failed'],
    ] as const) {
      console(install);
      const { view } = mountApp('/settings/general');
      await waitFor(() => {
        expect(document.querySelector(`[data-update-banner] [data-update-step="${step}"]`)).not.toBeNull();
      });
      if (step === 'downloading') {
        expect(document.querySelector('[role="progressbar"]')?.getAttribute('aria-valuenow')).toBe('25');
        expect(banner()?.textContent).toContain('5.0 / 20.0 MiB');
      }
      if (step === 'failed') {
        expect(banner()?.textContent).toContain('does not match its signed sha256');
        expect(banner()?.querySelector('[data-update-retry]') ?? null).not.toBeNull();
      }
      view.unmount();
      vi.unstubAllGlobals();
    }
  });

  it('says the update on its left and the step on its right, in every phase (#1095)', async () => {
    const at = { ...idle, version: '0.1.3' };
    for (const [install, left, right] of [
      [idle, 'Update available', 'Download and restart'],
      [{ ...at, phase: 'downloading', done: 5 * 1024 * 1024, total: 20 * 1024 * 1024 }, 'Update', '5.0 / 20.0 MiB'],
      [{ ...at, phase: 'verifying' }, 'Update', 'Verifying'],
      [{ ...at, phase: 'ready' }, 'Update ready', 'Restart now'],
      [{ ...at, phase: 'installing' }, 'Update', 'Installing…'],
      [{ ...at, phase: 'failed', reason: 'no answer' }, 'Update available', 'no answerRetry'],
      [{ ...at, phase: 'manual', folder: '/tmp/x' }, 'Update available', 'Not writableOpen folderRetry'],
    ] as const) {
      console(install);
      const { view } = mountApp('/settings/general');
      await waitFor(() => {
        expect(control()?.textContent, install.phase).toBe(right);
      });
      expect(banner()?.querySelector('[data-update-title]')?.textContent, install.phase).toBe(left);
      expect(banner()?.textContent, install.phase).toBe(`${left}0.1.3${right}`);
      view.unmount();
      vi.unstubAllGlobals();
    }
  });

  it('offers Open folder on the verified file where the installation cannot be written, with no raw error', async () => {
    const manual: UpdateInstall = {
      ...idle,
      phase: 'manual',
      installation: 'linux-tar',
      version: '0.1.3',
      asset: 'kubetower_0.1.3_linux_amd64.tar.gz',
      folder: '/home/alice/.local/state/kubetower/update/install-1',
    };
    const c = console(manual);
    mountApp('/settings/general');
    let open: HTMLButtonElement | null = null;
    await waitFor(() => {
      open = document.querySelector<HTMLButtonElement>('[data-update-banner] [data-update-open-folder]');
      expect(open).not.toBeNull();
      expect(open?.disabled).toBe(false);
    });
    const button = open as unknown as HTMLButtonElement;
    expect(button.textContent).toBe('Open folder');
    expect(button.title).toBe(manual.folder);
    expect(banner()?.querySelector('[data-update-step="manual"]')?.textContent).toBe('Not writable');
    expect(banner()?.querySelector('[data-update-restart], [data-update-download]')).toBeNull();
    fireEvent.click(button);
    await waitFor(() => {
      expect(c.sent).toEqual([{ method: 'POST', path: '/api/settings/update/open-folder', body: undefined }]);
    });
    // The way out (#178): Retry downloads again, and the folder is checked
    // again; by hand, as the one click does, on to the restart.
    const retry = banner()?.querySelector<HTMLButtonElement>('[data-update-retry]');
    expect(retry?.textContent).toBe('Retry');
    fireEvent.click(retry as HTMLButtonElement);
    await waitFor(() => {
      expect(c.sent.map((one) => one.path)).toContain('/api/settings/update/download-and-restart');
    });
  });

  it('offers no Retry while an earlier helper is alive, which only a restart clears (#178)', async () => {
    console({ ...idle, phase: 'failed', reason: 'the update\'s helper could not be stopped', helperAlive: true });
    mountApp('/settings/general');
    await waitFor(() => {
      expect(document.querySelector('[data-update-banner] [data-update-step="failed"]')).not.toBeNull();
    });
    expect(banner()?.querySelector('[data-update-retry]')).toBeNull();
  });

  it('says what a by-hand Retry closes before the click, and nothing when automatic', async () => {
    const ends = { terminals: 2, forwards: 1 };
    const cases = [
      [{ ...idle, phase: 'failed', reason: 'no answer', ends }, 'Closes 2 terminals · 1 forward'],
      [{ ...idle, phase: 'failed', reason: 'no answer', ends, enabled: true }, ''],
      [
        { ...idle, phase: 'manual', version: '0.1.3', asset: 'kubetower.tar.gz', folder: '/tmp/x', ends },
        'Download again and check the folder\nCloses 2 terminals · 1 forward',
      ],
      [
        { ...idle, phase: 'manual', version: '0.1.3', asset: 'kubetower.tar.gz', folder: '/tmp/x', ends, enabled: true },
        'Download again and check the folder',
      ],
    ] as const;
    for (const [install, title] of cases) {
      console(install as UpdateInstall);
      const { view } = mountApp('/settings/general');
      await waitFor(() => {
        expect(banner()?.querySelector<HTMLButtonElement>('[data-update-retry]')?.title).toBe(title);
      });
      view.unmount();
      vi.unstubAllGlobals();
    }
  });

  it("says a refused download in the server's words", async () => {
    console(idle, () => ({
      status: 409,
      body: { type: 'about:blank', title: 'Conflict', status: 409, code: 'conflict', detail: 'conflict: an update is already in progress' },
    }));
    mountApp('/settings/general');
    let download: Element | null = null;
    await waitFor(() => {
      download = document.querySelector('[data-update-banner] [data-update-download]');
      expect(download).not.toBeNull();
    });
    fireEvent.click(download as unknown as Element);
    await waitFor(() => {
      expect(document.querySelector('[data-update-refused]')?.textContent).toContain('an update is already in progress');
    });
  });
});

describe('Settings › About', () => {
  it('says the update beside its step, and "available" where none is under way (#1095)', async () => {
    const at = { ...idle, version: '0.1.3' };
    for (const [install, badge] of [
      [idle, '0.1.3 available'],
      [{ ...at, phase: 'downloading', done: 1, total: 2 }, 'Update 0.1.3'],
      [{ ...at, phase: 'verifying' }, 'Update 0.1.3'],
      [{ ...at, phase: 'installing' }, 'Update 0.1.3'],
      [{ ...at, phase: 'ready' }, '0.1.3 available'],
      [{ ...at, phase: 'failed', reason: 'no answer' }, '0.1.3 available'],
    ] as const) {
      console(install);
      const { view } = mountApp('/settings/about');
      await waitFor(() => {
        expect(document.querySelector('[data-update] [data-pill]')?.textContent, install.phase).toBe(badge);
      });
      view.unmount();
      vi.unstubAllGlobals();
    }
  });

  it('says the release being installed, where a newer one is out since (#1095)', async () => {
    for (const [phase, badge] of [['downloading', 'Update 0.1.3'], ['installing', 'Update 0.1.3'], ['failed', '0.1.4 available']] as const) {
      const install = { ...idle, phase, version: '0.1.3' };
      console(install, undefined, 'newer', { '/api/settings': settings(install, 'newer', '0.1.4') });
      const { view } = mountApp('/settings/about');
      await waitFor(() => {
        expect(document.querySelector('[data-update] [data-pill]')?.textContent, phase).toBe(badge);
      });
      view.unmount();
      vi.unstubAllGlobals();
    }
  });

  it('draws Download and restart beside View release and Check now, and the automatic switch alone, off', async () => {
    console(idle);
    mountApp('/settings/about');
    await waitFor(() => {
      expect(document.querySelector('[data-update-action] [data-update-download]')).not.toBeNull();
    });
    const line = document.querySelector('[data-update="newer"]');
    expect(line?.textContent).toContain('View release');
    // The link stays out of the control, and no banner repeats the button.
    expect(control()?.querySelector('a')).toBeNull();
    expect(banner()).toBeNull();
    expect(document.querySelector('[data-update-check] button')?.textContent).toBe('Check now');
    const setting = document.querySelector<HTMLElement>('[data-install-updates]');
    expect(setting?.dataset['installUpdates']).toBe('off');
    expect(screen.getByRole('switch', { name: 'Install updates automatically' }).getAttribute('aria-checked')).toBe('false');
    // The switch alone (#290): no choice of when it installs.
    expect(setting?.querySelectorAll('button, [role="radio"], [role="radiogroup"]').length).toBe(1);
    expect(setting?.textContent).toBe('Install updates automatically');
  });

  it('turns automatic on: Download and restart goes, the check stays', async () => {
    let hold = false;
    let release: () => void = () => undefined;
    const c = console(idle, (_m, _p, body) => {
      const answer = { status: 200, body: { ...idle, ...(body as Partial<UpdateInstall>) } };
      if (!hold) return answer;
      hold = false;
      return new Promise((resolve) => (release = () => resolve(answer)));
    });
    mountApp('/settings/about');
    const toggle = await screen.findByRole('switch', { name: 'Install updates automatically' });
    await waitFor(() => {
      expect(control()?.querySelector('[data-update-download]') ?? null).not.toBeNull();
    });
    // While the write is in flight the switch is pending, never disabled: a
    // disabled control drops the focus a keyboard press left on it.
    toggle.focus();
    hold = true;
    fireEvent.click(toggle);
    await waitFor(() => {
      expect(toggle.getAttribute('aria-disabled')).toBe('true');
    });
    expect(toggle.hasAttribute('disabled')).toBe(false);
    expect(document.activeElement).toBe(toggle);
    release();
    await waitFor(() => {
      expect(document.querySelector('[data-update-download]')).toBeNull();
    });
    expect(toggle.hasAttribute('aria-disabled')).toBe(false);
    expect(document.activeElement).toBe(toggle);
    expect(document.querySelector('[data-update-download]')).toBeNull();
    expect(document.querySelector('[data-update-check] button')?.textContent).toBe('Check now');
    expect(c.sent).toEqual([{ method: 'PUT', path: '/api/settings/update', body: { enabled: true } }]);
  });

  it('draws no setting where nothing installs', async () => {
    console(undefined);
    mountApp('/settings/about');
    await waitFor(() => {
      expect(document.querySelector('[data-update="newer"]')).not.toBeNull();
    });
    expect(document.querySelector('[data-install-updates]')).toBeNull();
    expect(document.querySelector('[data-update-download]')).toBeNull();
    expect(banner()).toBeNull();
  });
});

describe('the poll', () => {
  it('reads a running download every INSTALL_POLL_MS, stops once it settles, and reads the settings again', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const downloading: UpdateInstall = { ...idle, phase: 'downloading', version: '0.1.3', done: 1, total: 4 };
    const c = console(downloading);
    mountApp('/settings/general');
    await waitFor(() => {
      expect(c.reads.filter((p) => p === '/api/settings/update').length).toBeGreaterThanOrEqual(2);
    });
    expect(control()?.getAttribute('data-update-control')).toBe('downloading');

    c.now.install = { ...downloading, phase: 'ready' };
    await waitFor(() => {
      expect(control()?.getAttribute('data-update-control')).toBe('ready');
    });
    // Settled: the whole settings read again.
    await waitFor(() => {
      expect(c.reads.lastIndexOf('/api/settings')).toBeGreaterThan(c.reads.lastIndexOf('/api/settings/update'));
    });
    const polls = c.reads.filter((p) => p === '/api/settings/update').length;
    await vi.advanceTimersByTimeAsync(INSTALL_POLL_MS * 3);
    expect(c.reads.filter((p) => p === '/api/settings/update').length).toBe(polls);
  });

  it('does not poll while nothing runs', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const c = console(idle);
    mountApp('/settings/general');
    await waitFor(() => {
      expect(control()?.getAttribute('data-update-control')).toBe('idle');
    });
    await vi.advanceTimersByTimeAsync(INSTALL_POLL_MS * 3);
    expect(c.reads).not.toContain('/api/settings/update');
  });

  it('says the release on About once its install has timed out (#1095)', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      console({ ...idle, phase: 'installing', version: '0.1.3' });
      mountApp('/settings/about');
      await waitFor(() => {
        expect(control()?.querySelector('[data-update-step="installing"]') ?? null).not.toBeNull();
      });
      await pastTheTimeout();
      await waitFor(() => {
        expect(control()?.querySelector('[data-update-step="timed-out"]')?.textContent).toBe('Failed');
      });
      expect(document.querySelector('[data-update] [data-pill]')?.textContent).toBe('Update 0.1.3');
    } finally {
      vi.useRealTimers();
    }
  });

  // The timer's own path: three minutes of polls under fake timers, a few
  // seconds of real time, so its time limit says so rather than the default.
  it('draws Installing… as failed once the console has not come back in time, and Retry waits again without installing again', { timeout: 30_000 }, async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const c = console({ ...idle, phase: 'installing', version: '0.1.3' });
      mountApp('/settings/general');
      await waitFor(() => {
        expect(control()?.querySelector('[data-update-step="installing"]') ?? null).not.toBeNull();
      });
      await vi.advanceTimersByTimeAsync(INSTALL_TIMEOUT_MS);
      await waitFor(() => {
        expect(control()?.querySelector('[data-update-step="timed-out"]')?.textContent).toBe('Failed');
      });
      // The install was not seen to end, so nothing on the left says "available".
      expect(banner()?.querySelector('[data-update-title]')?.textContent).toBe('Update');
      expect(banner()?.textContent).toBe('Update0.1.3FailedRetry');
      // The poll stopped with it.
      const polls = c.reads.filter((p) => p === '/api/settings/update').length;
      await vi.advanceTimersByTimeAsync(INSTALL_POLL_MS * 4);
      expect(c.reads.filter((p) => p === '/api/settings/update').length).toBe(polls);

      fireEvent.click(control()?.querySelector('[data-update-wait]') as Element);
      await waitFor(() => {
        expect(control()?.querySelector('[data-update-step="installing"]') ?? null).not.toBeNull();
      });
      // Retry waits again on a fresh clock and reads the settings: no second
      // install, which the server refuses outside ready.
      expect(c.sent).toEqual([]);
      await waitFor(() => {
        expect(c.reads.filter((p) => p === '/api/settings/update').length).toBeGreaterThan(polls);
      });
    } finally {
      vi.useRealTimers();
    }
  });
});

describe('one request at a time', () => {
  it('disables Download while it is asked, and sends one POST for two clicks', async () => {
    let release: (value: { status: number; body: unknown }) => void = () => undefined;
    const c = console(idle, () => new Promise((resolve) => (release = resolve)));
    mountApp('/settings/about');
    const download = (): HTMLButtonElement | null => document.querySelector<HTMLButtonElement>('[data-update-download]');
    await waitFor(() => {
      expect(download()).not.toBeNull();
    });
    fireEvent.click(download() as Element);
    await waitFor(() => {
      expect(download()?.disabled).toBe(true);
    });
    fireEvent.click(download() as Element);
    expect(c.sent.length).toBe(1);
    release({ status: 200, body: { ...idle, phase: 'downloading', done: 0, total: 0 } });
    await waitFor(() => {
      expect(control()?.getAttribute('data-update-control')).toBe('downloading');
    });
  });

  it('disables Restart now while it is asked', async () => {
    const ready: UpdateInstall = { ...idle, phase: 'ready', version: '0.1.3' };
    console(ready, () => new Promise(() => undefined));
    mountApp('/settings/general');
    const restart = (): HTMLButtonElement | null | undefined =>
      banner()?.querySelector<HTMLButtonElement>('[data-update-restart]');
    await waitFor(() => {
      expect(restart()?.disabled).toBe(false);
    });
    fireEvent.click(restart() as Element);
    await waitFor(() => {
      expect(restart()?.disabled).toBe(true);
    });
  });
});

describe('what is drawn for odd states', () => {
  it('draws an indeterminate bar and no "0.0 / 0.0" while the size is unknown', async () => {
    console({ ...idle, phase: 'downloading', version: '0.1.3', done: 0 });
    mountApp('/settings/general');
    await waitFor(() => {
      expect(document.querySelector('[data-update-banner] [role="progressbar"]')).not.toBeNull();
    });
    expect(document.querySelector('[role="progressbar"]')?.hasAttribute('aria-valuenow')).toBe(false);
    expect(document.querySelector('[data-update-size]')).toBeNull();
    expect(banner()?.textContent).not.toContain('0.0');
  });

  it('counts what came while the size is unknown', async () => {
    console({ ...idle, phase: 'downloading', version: '0.1.3', done: 3 * 1024 * 1024 });
    mountApp('/settings/general');
    await waitFor(() => {
      expect(document.querySelector('[data-update-size]')?.textContent).toBe('3.0 MiB');
    });
  });

  it('draws nothing for a phase it does not know', async () => {
    // A newer server's phase, which this page's contract does not name yet.
    console({ ...idle, phase: 'paused' as UpdateInstall['phase'] });
    mountApp('/settings/about');
    await waitFor(() => {
      expect(document.querySelector('[data-update="newer"]')).not.toBeNull();
    });
    expect(document.querySelector('[data-update-control]')).toBeNull();
    expect(banner()).toBeNull();
  });

  it('draws no Install updates setting where this installation cannot be updated', async () => {
    console({ ...idle, supported: false });
    mountApp('/settings/about');
    await waitFor(() => {
      expect(document.querySelector('[data-update="newer"]')).not.toBeNull();
    });
    expect(document.querySelector('[data-install-updates]')).toBeNull();
  });

  it('reads the setting back when the server applied it but could not save it', async () => {
    const on: UpdateInstall = { ...idle, enabled: true };
    console(idle, () => ({
      status: 500,
      body: { type: 'about:blank', title: 'Internal Server Error', status: 500, code: 'not_saved', detail: 'not_saved: read-only state' },
      now: on,
    }));
    mountApp('/settings/about');
    await waitFor(() => {
      expect(switchOf()?.getAttribute('aria-checked')).toBe('false');
    });
    fireEvent.click(switchOf() as Element);
    await waitFor(() => {
      expect(switchOf()?.getAttribute('aria-checked')).toBe('true');
    });
    expect(banner()).toBeNull();
    expect(document.querySelector('[data-update-download]')).toBeNull();
    expect(document.querySelector('[data-install-updates] [role="alert"]')?.textContent).toContain('read-only state');
  });
});

/**
 * Clicks what find returns once it is drawn and enabled. The banner's Restart
 * now is drawn only once the settings, read again when the phase settles, say
 * the install is by hand: a commit after the control the test waited on. Read
 * once, it is still null there, and fireEvent.click refuses it ("please
 * provide a DOM element"), which a loaded machine turns into a test that fails
 * now and then.
 */
async function clickWhenDrawn(find: () => Element | null | undefined): Promise<void> {
  const target = await waitFor(() => {
    const found = find();
    if (found === null || found === undefined) throw new Error('not drawn yet');
    // A switch with a write in flight is aria-disabled and ignores the click.
    const disabled =
      (found instanceof HTMLButtonElement && found.disabled) || found.getAttribute('aria-disabled') === 'true';
    if (disabled) throw new Error('not enabled yet');
    return found;
  });
  fireEvent.click(target);
}

describe('the install timeout', () => {
  const installing: UpdateInstall = { ...idle, phase: 'installing', version: '0.1.3' };
  const ready: UpdateInstall = { ...idle, phase: 'ready', version: '0.1.3' };

  it('is one clock for every surface, kept across a tab switch', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      console(installing);
      const { router } = mountApp('/settings/about');
      const line = (): Element | null => document.querySelector('[data-update-action] [data-update-control]');
      await waitFor(() => {
        expect(line()?.querySelector('[data-update-step="installing"]') ?? null).not.toBeNull();
      });
      await pastTheTimeout();
      await waitFor(() => {
        expect(control()?.querySelector('[data-update-step="timed-out"]') ?? null).not.toBeNull();
        expect(line()?.querySelector('[data-update-step="timed-out"]') ?? null).not.toBeNull();
      });
      await router.navigate('/settings/general');
      await waitFor(() => {
        expect(document.querySelector('[data-about]')).toBeNull();
      });
      expect(banner()?.querySelector('[data-update-step="timed-out"]') ?? null).not.toBeNull();
      await router.navigate('/settings/about');
      // A fresh line, on the same clock: no new Installing…, no new poll.
      await waitFor(() => {
        expect(line()).not.toBeNull();
      });
      expect(line()?.querySelector('[data-update-step="installing"]')).toBeNull();
      expect(line()?.querySelector('[data-update-step="timed-out"]') ?? null).not.toBeNull();
      expect(control()?.querySelector('[data-update-step="timed-out"]') ?? null).not.toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it.each(['about', 'general'])('is said on %s where the settings cannot be read again, with a way out', async (tab) => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const c = console(installing);
      mountApp(`/settings/${tab}`);
      const step = (): string | undefined => control()?.querySelector('[data-update-step]')?.getAttribute('data-update-step') ?? undefined;
      await waitFor(() => {
        expect(step()).toBe('installing');
      });
      // The window takes the focus again once the console has stopped.
      c.down = true;
      await vi.advanceTimersByTimeAsync(6_000);
      document.dispatchEvent(new Event('visibilitychange'));
      window.dispatchEvent(new Event('visibilitychange'));
      await waitFor(
        () => {
          expect(document.body.textContent).toContain('The console could not read its own settings');
        },
        { timeout: 15_000 },
      );
      expect(step()).toBe('installing');
      await pastTheTimeout();
      await waitFor(() => {
        expect(step()).toBe('timed-out');
      });
      expect(control()?.querySelector('[data-update-wait]') ?? null).not.toBeNull();
    } finally {
      vi.useRealTimers();
    }
  }, 20_000);

  it('does not carry over to the next install', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      // After the timeout the console says it is ready again, read on
      // Retry; the next Restart now is a new install.
      const c = console(installing, () => ({ status: 200, body: installing }));
      mountApp('/settings/general');
      await waitFor(() => {
        expect(control()?.querySelector('[data-update-step="installing"]') ?? null).not.toBeNull();
      });
      await pastTheTimeout();
      await waitFor(() => {
        expect(control()?.querySelector('[data-update-wait]') ?? null).not.toBeNull();
      });
      c.now.install = ready;
      await clickWhenDrawn(() => control()?.querySelector('[data-update-wait]'));
      await waitFor(() => {
        expect(control()?.getAttribute('data-update-control')).toBe('ready');
      });
      await clickWhenDrawn(() => banner()?.querySelector('[data-update-restart]'));
      await waitFor(() => {
        expect(control()?.querySelector('[data-update-step="installing"]') ?? null).not.toBeNull();
      });
      const polls = c.reads.filter((p) => p === '/api/settings/update').length;
      await vi.advanceTimersByTimeAsync(INSTALL_POLL_MS * 3);
      // Still followed: no timeout, the poll runs.
      expect(control()?.querySelector('[data-update-step="timed-out"]')).toBeNull();
      expect(c.reads.filter((p) => p === '/api/settings/update').length).toBeGreaterThan(polls);
    } finally {
      vi.useRealTimers();
    }
  });
});

describe('the install timeout, once the console answers', () => {
  it('is cleared when the phase leaves installing, so the next install starts a new clock', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const installing: UpdateInstall = { ...idle, phase: 'installing', version: '0.1.3' };
      const ready: UpdateInstall = { ...idle, phase: 'ready', version: '0.1.3' };
      // The console is back, ready; its answer to the setting's write says so.
      const c = console(installing, (_m, path, body) =>
        path === '/api/settings/update'
          ? { status: 200, body: { ...ready, enabled: (body as { enabled: boolean }).enabled } }
          : { status: 200, body: installing },
      );
      mountApp('/settings/about');
      await waitFor(() => {
        expect(control()?.querySelector('[data-update-step="installing"]') ?? null).not.toBeNull();
      });
      await pastTheTimeout();
      await waitFor(() => {
        expect(control()?.querySelector('[data-update-step="timed-out"]') ?? null).not.toBeNull();
      });
      // On, then off again: by hand, Restart now is offered.
      const box = switchOf;
      await clickWhenDrawn(box);
      await waitFor(() => {
        expect(box()?.getAttribute('aria-checked')).toBe('true');
      });
      await clickWhenDrawn(box);
      // Not the control's ready, which the first write already drew: the
      // second write has landed, or a click during it would be ignored.
      await waitFor(() => {
        expect(box()?.getAttribute('aria-checked')).toBe('false');
      });
      await clickWhenDrawn(() => control()?.querySelector('[data-update-restart]'));
      await waitFor(() => {
        expect(control()?.querySelector('[data-update-step="installing"]') ?? null).not.toBeNull();
      });
      await vi.advanceTimersByTimeAsync(INSTALL_POLL_MS * 2);
      expect(control()?.querySelector('[data-update-step="timed-out"]')).toBeNull();
      expect(c.sent.map((one) => one.path)).toEqual([
        '/api/settings/update',
        '/api/settings/update',
        '/api/settings/update/install',
      ]);
    } finally {
      vi.useRealTimers();
    }
  });
});

describe('a refusal', () => {
  it.each(['general', 'about'])('is drawn beside the control: %s', async (tab) => {
    console(idle, () => ({
      status: 409,
      body: { type: 'about:blank', title: 'Conflict', status: 409, code: 'conflict', detail: 'conflict: an update is already in progress' },
    }));
    mountApp(`/settings/${tab}`);
    await waitFor(() => {
      expect(control()?.querySelector('[data-update-download]') ?? null).not.toBeNull();
    });
    fireEvent.click(control()?.querySelector('[data-update-download]') as Element);
    await waitFor(() => {
      expect(document.querySelectorAll('[data-update-refused]').length).toBe(1);
    });
  });

  it.each([
    ['about', 'general'],
    ['general', 'about'],
  ])('is forgotten on another Settings tab: from %s to %s', async (from, to) => {
    console(idle, () => ({
      status: 409,
      body: { type: 'about:blank', title: 'Conflict', status: 409, code: 'conflict', detail: 'conflict: an update is already in progress' },
    }));
    const { router } = mountApp(`/settings/${from}`);
    await waitFor(() => {
      expect(control()?.querySelector<HTMLButtonElement>('[data-update-download]')?.disabled).toBe(false);
    });
    fireEvent.click(control()?.querySelector('[data-update-download]') as Element);
    await waitFor(() => {
      expect(document.querySelector('[data-update-refused]')).not.toBeNull();
    });
    await router.navigate(`/settings/${to}`);
    await waitFor(() => {
      expect(document.querySelector('[data-about]') === null).toBe(to !== 'about');
    });
    // Cleared by the effect's cleanup, one render after the page change, and
    // well before REFUSED_MS, whose timer would clear it too.
    await waitFor(
      () => {
        expect(document.querySelector('[data-update-refused]')).toBeNull();
      },
      { timeout: REFUSED_MS / 2 },
    );
  });

  it('is forgotten after REFUSED_MS', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      console(idle, () => ({
        status: 409,
        body: { type: 'about:blank', title: 'Conflict', status: 409, code: 'conflict', detail: 'conflict: an update is already in progress' },
      }));
      mountApp('/settings/general');
      await waitFor(() => {
        expect(banner()?.querySelector<HTMLButtonElement>('[data-update-download]')?.disabled).toBe(false);
      });
      fireEvent.click(banner()?.querySelector('[data-update-download]') as Element);
      await waitFor(() => {
        expect(document.querySelector('[data-update-refused]')).not.toBeNull();
      });
      await vi.advanceTimersByTimeAsync(REFUSED_MS / 2);
      expect(document.querySelector('[data-update-refused]')).not.toBeNull();
      await vi.advanceTimersByTimeAsync(REFUSED_MS);
      await waitFor(() => {
        expect(document.querySelector('[data-update-refused]')).toBeNull();
      });
    } finally {
      vi.useRealTimers();
    }
  });
});

describe('the account menu trigger', () => {
  it('keeps the account as its name and describes the update', async () => {
    // One cluster and a way to sign back in: Settings is in the account menu.
    console(idle, undefined, 'newer', {
      '/api/clusters': { state: 'ok', items: [{ name: 'prod', label: 'prod', state: 'ok' }] },
      '/api/auth/methods': { password: false, sso: { state: 'ready' } },
    });
    mountApp('/c/prod/x/nope');
    let trigger: HTMLElement | undefined;
    await waitFor(() => {
      trigger = screen.getByRole('button', { name: 'alice' });
      expect(trigger.getAttribute('aria-describedby')).not.toBeNull();
    });
    expect(document.getElementById(trigger?.getAttribute('aria-describedby') ?? '')?.textContent).toBe('Update available');
    // Its hover says the update too, under the account's line.
    expect(trigger?.getAttribute('title')).toBe('Signed in as alice\nUpdate available\nRunning: kubetower 0.1.2\nNew: 0.1.3');
  });

  it('says the update alone while it is installed (#1095)', async () => {
    console({ ...idle, phase: 'installing', version: '0.1.3' }, undefined, 'newer', {
      '/api/clusters': { state: 'ok', items: [{ name: 'prod', label: 'prod', state: 'ok' }] },
      '/api/auth/methods': { password: false, sso: { state: 'ready' } },
    });
    mountApp('/c/prod/x/nope');
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'alice' }).getAttribute('title')).toBe('Signed in as alice\nUpdate\nRunning: kubetower 0.1.2\nNew: 0.1.3');
    });
    const trigger = screen.getByRole('button', { name: 'alice' });
    expect(document.getElementById(trigger.getAttribute('aria-describedby') ?? '')?.textContent).toBe('Update');
  });
});

describe('the update through Check now (#96)', () => {
  /** About's action line, where the buttons are. */
  const action = (): HTMLElement | null => document.querySelector<HTMLElement>('[data-update-action]');
  const checkNow = (): void => {
    const button = [...document.querySelectorAll<HTMLButtonElement>('[data-update-check] button')].find((b) => b.textContent === 'Check now');
    if (button === undefined) throw new Error('no Check now');
    fireEvent.click(button);
  };
  const ready: UpdateInstall = { ...idle, installation: 'windows-setup', phase: 'ready', version: '0.1.3', asset: 'kubetower-0.1.3-setup.exe' };

  it('keeps Install across download, ready, install, Check now and install again', async () => {
    let checks = 0;
    const c = console({ ...idle, installation: 'windows-setup' }, (_method, path) => {
      // An install that did not go through lands ready, as the server's
      // backToReady does.
      if (path === '/api/settings/update/download-and-restart') {
        return { status: 200, body: { ...ready, phase: 'downloading' }, now: ready };
      }
      if (path === '/api/settings/update/install') {
        return { status: 200, body: { ...ready, phase: 'installing' }, now: { ...ready, phase: 'installing' } };
      }
      if (path === '/api/settings/update-check') {
        checks++;
        // The first answer as an older server wrote it, with no install; the
        // second as this one does, with the install as it stands.
        const install = checks === 1 ? {} : { install: c.now.install };
        return { status: 200, body: { state: 'newer', latest: '0.1.3', releaseUrl: 'https://github.com/thonicdev/kubetower/releases/tag/0.1.3', checking: false, ...install }, now: c.now.install };
      }
      return { status: 404, body: {} };
    });
    mountApp('/settings/about');

    // idle: Download and restart, on its own line, the setting beside the check.
    await waitFor(() => {
      expect(action()?.querySelector('[data-update-download]') ?? null).not.toBeNull();
    });
    expect(switchOf()).not.toBeNull();
    fireEvent.click(action()?.querySelector('[data-update-download]') as Element);

    // downloading, then ready: Restart now.
    await waitFor(() => {
      expect(action()?.querySelector('[data-update-restart]') ?? null).not.toBeNull();
    });

    // Check now, answered without install: Install and the setting stay.
    checkNow();
    await waitFor(() => {
      expect(c.sent.filter((s) => s.path === '/api/settings/update-check')).toHaveLength(1);
    });
    await waitFor(() => {
      expect(document.querySelector('[data-update-check] [data-update-checking]')).toBeNull();
    });
    expect(action()?.querySelector('[data-update-restart]') ?? null).not.toBeNull();
    expect(banner()).toBeNull();
    expect(switchOf()).not.toBeNull();

    // install: Installing….
    fireEvent.click(action()?.querySelector('[data-update-restart]') as Element);
    await waitFor(() => {
      expect(action()?.querySelector('[data-update-step="installing"]') ?? null).not.toBeNull();
    });

    // Check now while installing, answered with the install: still installing.
    checkNow();
    await waitFor(() => {
      expect(c.sent.filter((s) => s.path === '/api/settings/update-check')).toHaveLength(2);
    });
    expect(action()?.querySelector('[data-update-step="installing"]') ?? null).not.toBeNull();
    expect(switchOf()).not.toBeNull();

    // The console did not stop: back to ready, the reason drawn, Install again.
    c.now.install = { ...ready, reason: 'KubeTower did not stop to install the update; nothing was installed' };
    await waitFor(
      () => {
        expect(action()?.querySelector('[data-update-restart]') ?? null).not.toBeNull();
      },
      { timeout: 3000 },
    );
    expect(action()?.querySelector('[data-update-reason]')?.textContent).toContain('did not stop');
    fireEvent.click(action()?.querySelector('[data-update-restart]') as Element);
    await waitFor(() => {
      expect(c.sent.filter((s) => s.path === '/api/settings/update/install')).toHaveLength(2);
    });
    expect(c.sent.filter((s) => s.path === '/api/settings/update/download-and-restart')).toHaveLength(1);
  });
});

describe('automatic updates (#122, #290)', () => {
  const ready: UpdateInstall = { ...idle, phase: 'ready', enabled: true, version: '0.1.3', asset: 'kubetower-0.1.3-x86_64.AppImage' };
  const aboutControl = (): HTMLElement | null => document.querySelector<HTMLElement>('[data-update-action] [data-update-control]');

  it('ready: the banner says so and the version once on its left, with one Restart now that names what it closes', async () => {
    const c = console({ ...ready, ends: { terminals: 2, forwards: 1 } });
    mountApp('/settings/general');
    await waitFor(() => {
      expect(banner()?.textContent).toBe('Update ready0.1.3Restart now');
    });
    const buttons = [...(banner()?.querySelectorAll<HTMLButtonElement>('button') ?? [])];
    expect(buttons.map((one) => one.textContent)).toEqual(['Restart now']);
    expect(buttons[0]?.title).toBe('Closes 2 terminals · 1 forward');
    expect(banner()?.querySelector('[data-update-ends], [data-update-on-quit]')).toBeNull();
    expect(document.querySelector('a[href^="/settings"] [data-count-badge]')).not.toBeNull();
    fireEvent.click(buttons[0] as Element);
    await waitFor(() => {
      expect(c.sent).toEqual([{ method: 'POST', path: '/api/settings/update/install', body: undefined }]);
    });
  });

  it('ready: the version is the one downloaded, in green, with its file on hover, where a newer one has come out since', async () => {
    console({ ...ready, version: '0.1.2-rc.1', asset: 'kubetower-0.1.2-rc.1-x86_64.AppImage' });
    mountApp('/settings/general');
    await waitFor(() => {
      expect(banner()?.textContent).toBe('Update ready0.1.2-rc.1Restart now');
    });
    const version = banner()?.querySelector<HTMLElement>('[data-pill]');
    expect(version?.textContent).toBe('0.1.2-rc.1');
    expect(version?.dataset.tone).toBe('ok');
    expect(version?.title).toBe('kubetower-0.1.2-rc.1-x86_64.AppImage');
  });

  it('ready with nothing open: Restart now, no tooltip to say', async () => {
    console(ready);
    mountApp('/settings/general');
    await waitFor(() => {
      expect(banner()?.querySelector('[data-update-restart]')?.textContent).toBe('Restart now');
    });
    expect(banner()?.querySelector('[data-update-restart]')?.hasAttribute('title')).toBe(false);
  });

  it('a password: Restart now in the banner, the password as a badge', async () => {
    console({ ...ready, installation: 'linux-deb', password: true });
    mountApp('/settings/general');
    await waitFor(() => {
      expect(control()?.querySelector('[data-update-password]')?.textContent).toBe('Password');
    });
    expect(control()?.querySelector('[data-update-restart]')?.textContent).toBe('Restart now');
  });

  it('failed on quit: the reason and Retry in the banner, which downloads again', async () => {
    const c = console({
      ...idle,
      enabled: true,
      phase: 'failed',
      version: '0.1.3',
      reason: 'the update handed over at the last quit was not installed; see update-install.log',
    });
    mountApp('/settings/general');
    await waitFor(() => {
      expect(banner()?.querySelector('[data-update-step="failed"]')?.textContent).toContain('was not installed');
    });
    fireEvent.click(banner()?.querySelector('[data-update-retry]') as Element);
    await waitFor(() => {
      expect(c.sent).toEqual([{ method: 'POST', path: '/api/settings/update/download', body: undefined }]);
    });
  });

  it('on quit, ready again with a reason: said in the banner', async () => {
    console({ ...ready, reason: 'KubeTower did not stop to install the update; nothing was installed' });
    mountApp('/settings/general');
    await waitFor(() => {
      expect(control()?.querySelector('[data-update-reason]')?.textContent).toContain('did not stop');
    });
  });

  it('ready, in About: the line says Ready and the version', async () => {
    console(ready);
    mountApp('/settings/about');
    await waitFor(() => {
      expect(aboutControl()?.querySelector('[data-update-step="ready"]')?.textContent).toBe('Ready 0.1.3');
    });
    expect(banner()).toBeNull();
  });

  it('a running automatic download is drawn in About and not in a banner', async () => {
    console({ ...ready, phase: 'downloading', done: 1024 * 1024, total: 4 * 1024 * 1024 });
    mountApp('/settings/about');
    await waitFor(() => {
      expect(aboutControl()?.querySelector('[role="progressbar"]') ?? null).not.toBeNull();
    });
    expect(banner()).toBeNull();
  });
});
