import type { Release } from '../ui/src/whatsnew/changelog';

/**
 * What's new (#80), for the `console-whats-new-<state>` scenes: fake releases
 * and the desktop's answers for a first visit, an upgrade across two releases
 * with highlights, and a release with nothing notable. The release seen is
 * never kept: `/api/preferences/seen-version` has no answer here, so it fails.
 */

export const WHATS_NEW_RELEASES: readonly Release[] = [
  {
    version: '0.3.0',
    highlights: [
      { title: 'Storage Inspector', kind: 'added', extra: 'storage' },
      { title: 'Mark an extra as a favorite', kind: 'added' },
      { title: 'An image’s version is always visible', kind: 'added' },
      { title: 'Installing from Windows finishes', kind: 'fixed' },
      { title: 'Updates on Linux and macOS say what happened', kind: 'fixed' },
    ],
  },
  { version: '0.2.1', highlights: [] },
  { version: '0.2.0', highlights: [{ title: "What's new after an upgrade", kind: 'added' }, { title: 'Install updates from the console', kind: 'fixed' }] },
  { version: '0.1.2', highlights: [] },
];

/** A release to come over the real changelog: extras drawn anew, news and fixes. */
export const NEXT_RELEASE: Release = {
  version: '99.0.0',
  name: 'Extras you read at a glance',
  highlights: [
    { title: 'Kafka Explorer draws each cluster, its brokers and its topics', kind: 'changed', extra: 'kafka' },
    { title: 'Postgres (CNPG) draws each cluster, its disks and its backups', kind: 'changed', extra: 'cnpg' },
    { title: 'Each extra has an emblem in Settings → Extra, drawn as what it does', kind: 'added' },
    { title: 'Links are easier to read', kind: 'fixed' },
    { title: 'Cert Manager and KubeCron read better on a narrow screen', kind: 'fixed' },
  ],
};

const PREFERENCES = { rail: { barCount: 9, activeBar: 1, bars: [[]] }, columns: { density: 'comfortable', kinds: {} } };

/** The answers that put the desktop on `release`, having seen `seen`. */
function on(capabilities: Readonly<Record<string, unknown>>, release: string, seen?: string): Readonly<Record<string, unknown>> {
  return {
    '/api/capabilities': { ...capabilities, mode: 'desktop', preferences: true, release },
    '/api/preferences': { ...PREFERENCES, ...(seen === undefined ? {} : { seenVersion: seen }) },
  };
}

export function whatsNewAnswers(capabilities: Readonly<Record<string, unknown>>): Readonly<Record<string, Readonly<Record<string, unknown>>>> {
  return {
    welcome: on(capabilities, '0.3.0'),
    // The changelog link is drawn from the settings' repository address.
    news: { ...on(capabilities, '0.3.0', '0.1.2'), '/api/settings': { info: { repositoryUrl: 'https://github.com/thonicdev/kubetower' } } },
    tour: on(capabilities, '0.2.1', '0.2.0'),
  };
}

/**
 * The desktop whose preferences never answer, on Settings › About: What's new
 * opened from there and closed is not kept, and comes back saying so (#183).
 */
export function whatsNewFailedAnswers(capabilities: Readonly<Record<string, unknown>>): Readonly<Record<string, unknown>> {
  return {
    '/api/capabilities': { ...capabilities, mode: 'desktop', preferences: true, release: '0.3.0' },
    '/api/preferences': undefined,
    '/api/settings': { info: { version: '0.3.0', repositoryUrl: 'https://github.com/thonicdev/kubetower' } },
  };
}

/** The real changelog on the desktop, the extras named in `enabled` on: a release seen, then a newer one. */
export function whatsNewRealAnswers(capabilities: Readonly<Record<string, unknown>>, release: string, seen: string, enabled: readonly string[] = [], cluster = ''): Readonly<Record<string, unknown>> {
  return {
    ...on(capabilities, release, seen),
    // Kept, unlike in the scenes above: closing it closes it.
    '/api/preferences/seen-version': {},
    '/api/settings': { info: { repositoryUrl: 'https://github.com/thonicdev/kubetower' } },
    ...(enabled.length === 0 ? {} : { [`/api/c/${cluster}/extensions`]: { state: 'ok', items: enabled.map((key) => ({ key, enabled: true, writable: true })) } }),
  };
}
