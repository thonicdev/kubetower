import { afterEach, describe, expect, it, vi } from 'vitest';

import type { Home as Postgres } from './cnpg/data';
import { figureOf as postgres, homeFigure as postgresHome } from './cnpg/home';
import { figureOf as events, homeFigure as eventsHome } from './events/home';
import type { Home as Kafka } from './kafka/data';
import { figureOf as kafka, homeFigure as kafkaHome } from './kafka/home';

/** What each extra says of itself on the extras' home (`Extension.home`). A list refused or failed rejects: the tile says so. */

const kafkas = (of: Partial<Kafka>): Kafka => ({ notReady: 0, unknown: 0, paused: 0, ready: 0, warned: 0, complete: true, ...of });
const postgreses = (of: Partial<Postgres>): Postgres => ({ clusters: 3, degraded: 0, switchover: 0, progressing: 0, healthy: 0, archiveFailing: 0, backupFailed: 0, backupLate: 0, certsExpired: 0, certsExpiring: 0, complete: true, ...of });

describe("an extra's figure on the home", () => {
  it('is the worst state of the Kafka clusters', () => {
    expect(kafka(kafkas({ ready: 1, notReady: 1, paused: 1 }))).toEqual({ level: 'bad', figure: '1', label: 'not ready' });
    expect(kafka(kafkas({ ready: 2, paused: 1, warned: 2 }))).toEqual({ level: 'warn', figure: '2', label: 'with warnings' });
    expect(kafka(kafkas({ ready: 2, paused: 1 }))).toEqual({ level: 'ok', figure: '2', label: 'ready' });
    expect(kafka(kafkas({ paused: 1 }))).toEqual({ level: 'off', figure: '1', label: 'paused' });
  });

  it('is what fails on Postgres, before what is merely healthy', () => {
    expect(postgres(postgreses({ healthy: 1, degraded: 2 }))).toEqual({ level: 'bad', figure: '2', label: 'degraded' });
    expect(postgres(postgreses({ healthy: 3, archiveFailing: 1 }))).toEqual({ level: 'bad', figure: '1', label: 'archive failing' });
    expect(postgres(postgreses({ healthy: 3, backupFailed: 1, backupLate: 1 }))).toEqual({ level: 'bad', figure: '1', label: 'backup failed' });
    expect(postgres(postgreses({ healthy: 3, certsExpired: 1 }))).toEqual({ level: 'bad', figure: '1', label: 'cert expired' });
    expect(postgres(postgreses({ healthy: 3, backupLate: 1 }))).toEqual({ level: 'warn', figure: '1', label: 'late backup' });
    expect(postgres(postgreses({ healthy: 2, switchover: 1 }))).toEqual({ level: 'busy', figure: '1', label: 'switchover' });
    expect(postgres(postgreses({ healthy: 3 }))).toEqual({ level: 'ok', figure: '3', label: 'healthy' });
  });

  it('is the Warnings of the hour', () => {
    expect(events({ warnings: 502, complete: true })).toEqual({ level: 'warn', figure: '502', label: 'warnings, 1 h' });
    expect(events({ warnings: 1, complete: true })).toEqual({ level: 'warn', figure: '1', label: 'warning, 1 h' });
  });

  it('is a floor over a partial read, which is never fine', () => {
    expect(kafka(kafkas({ ready: 1, complete: false }))).toEqual({ level: 'unknown', figure: '≥ 1', label: 'ready', partial: true });
    expect(kafka(kafkas({ complete: false }))).toEqual({ level: 'unknown', figure: '≥ 0', label: 'clusters', partial: true });
    expect(postgres(postgreses({ healthy: 1, complete: false }))).toEqual({ level: 'unknown', figure: '≥ 1', label: 'healthy', partial: true });
    expect(events({ warnings: 0, complete: false })).toEqual({ level: 'unknown', figure: '≥ 0', label: 'warnings, 1 h', partial: true });
    // What was read and is wrong stays wrong.
    expect(kafka(kafkas({ notReady: 1, complete: false }))).toEqual({ level: 'bad', figure: '≥ 1', label: 'not ready', partial: true });
    expect(events({ warnings: 500, complete: false })).toEqual({ level: 'warn', figure: '≥ 500', label: 'warnings, 1 h', partial: true });
  });

  it('is whole, and says where, for a person who may read one namespace', () => {
    expect(kafka(kafkas({ ready: 2, namespace: 'shop' }))).toEqual({ level: 'ok', figure: '2', label: 'ready', within: 'shop' });
    expect(postgres(postgreses({ healthy: 3, namespace: 'shop' }))).toEqual({ level: 'ok', figure: '3', label: 'healthy', within: 'shop' });
    expect(events({ warnings: 4, complete: true, namespace: 'shop' })).toEqual({ level: 'warn', figure: '4', label: 'warnings, 1 h', within: 'shop' });
    expect(events({ warnings: 0, complete: false, namespace: 'shop' })).toEqual({ level: 'unknown', figure: '≥ 0', label: 'warnings, 1 h', partial: true, within: 'shop' });
  });

  it('is no figure at all where the rows of others could be told from it', () => {
    const none = { level: 'unknown', partial: true };
    expect(kafka(kafkas({ complete: false, uncounted: true }))).toEqual(none);
    expect(postgres(postgreses({ complete: false, uncounted: true }))).toEqual(none);
    expect(events({ warnings: 0, complete: false, uncounted: true })).toEqual(none);
  });

  it('calls nothing a failure, nor fine, where there is nothing yet', () => {
    expect(events({ warnings: 0, complete: true })).toEqual({ level: 'off', figure: '0', label: 'warnings, 1 h' });
    expect(kafka(kafkas({}))).toEqual({ level: 'off', figure: '0', label: 'clusters' });
    expect(postgres(postgreses({ clusters: 0 }))).toEqual({ level: 'off', figure: '0', label: 'clusters' });
    expect(kafka(kafkas({ unknown: 1, ready: 1 }))).toEqual({ level: 'unknown', figure: '1', label: 'no status' });
    expect(postgres(postgreses({ progressing: 1 }))).toEqual({ level: 'busy', figure: '1', label: 'in progress' });
  });
});

describe("an extra's read for the home", () => {
  afterEach(() => vi.unstubAllGlobals());
  const answers = (status: number, code: string) =>
    vi.stubGlobal('fetch', () => Promise.resolve(new Response(JSON.stringify({ code, message: 'The cluster answered no.' }), { status, headers: { 'Content-Type': 'application/json' } })));

  // The home says "Refused" from these two, whatever error the extra makes of the answer.
  it.each([['Kafka', kafkaHome], ['Postgres', postgresHome], ['Event Intelligence', eventsHome]])('%s keeps the status and the code of a refusal, and of a failure', async (_, read) => {
    answers(403, 'list_forbidden');
    await expect(read('prod')).rejects.toMatchObject({ status: 403, code: 'list_forbidden' });
    answers(502, 'list_failed');
    await expect(read('prod')).rejects.toMatchObject({ status: 502, code: 'list_failed' });
  });
});
