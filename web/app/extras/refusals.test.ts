import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';

import { describe, expect, it } from 'vitest';

import { REFUSED_CODES } from '../../ui/src/state/StateNotice';

/**
 * Every code the server answers 403 with is classed: a refusal the shared
 * failure notice draws as one (`REFUSED_CODES`), or one named here. A new code
 * fails this test until somebody decides, since the notice draws it as an
 * outage until then.
 */
const NOT_SHARED: Readonly<Record<string, string>> = {
  acls_forbidden: "Kafka's own notice",
  user_refused: "Kafka's own notice",
  users_forbidden: "Kafka's own notice",
  internal_topic: "Kafka's own notice",
  messages_off: "Kafka's own notice",
  secret_unusable: 'a failure: the Secret is not one of a KafkaUser',
  secret_denied: "the own notices of Kafka, Postgres and Redis",
  tunnel_refused: "Postgres's own notice",
  database_denied: "Postgres's own notice",
  superuser_refused: "Postgres's own notice",
  not_owner: "Postgres's own notice",
  foreign_code: "Postgres's own notice",
  apply_denied: "KubeAdjust's Apply",
  apply_read_only: "KubeAdjust's Apply",
  refresh_denied: "Argo CD's Refresh button",
  ptrace_denied: "py-spy's own line",
  origin_rejected: 'a failure: the request was taken for another site\'s',
  plan_expired: 'a failure: what was confirmed has to be asked again',
  plan_changed: 'a failure: what was confirmed has to be asked again',
};

// The walk to go.mod, as changelog.test.ts does.
let root = resolve(process.cwd());
while (!existsSync(join(root, 'go.mod')) && dirname(root) !== root) root = dirname(root);

const goFiles = (dir: string) =>
  readdirSync(join(root, dir)).flatMap((name) => (name.endsWith('.go') && !name.endsWith('_test.go') ? [join(dir, name)] : []));
const text = (file: string) => readFileSync(join(root, file), 'utf8');

/** A package's code constants, by name. One spelled as another package's is
 *  read there. */
function constants(files: readonly string[], shared: ReadonlyMap<string, string>): Map<string, string> {
  const out = new Map<string, string>();
  for (const file of files) {
    for (const [, name = '', value, other] of text(file).matchAll(/^\s*(?:const\s+)?((?:Code|Problem)\w+)(?:\s+\w+)?\s*=\s*(?:"(\w+)"|extension\.(\w+))/gm)) {
      const code = value ?? shared.get(other ?? '');
      if (code !== undefined) out.set(name, code);
    }
  }
  return out;
}

/** The console's API writes its 403 through this one, whose code is its
 *  caller's. */
const HELPER = /^func refused\(w http\.ResponseWriter, code ProblemCode, .*\n.*\n}/m;

/** The code each 403 of a file is written with: the first one named after the
 *  status, or after the helper's name. A status compared, not written, is
 *  none. */
function refusals(file: string, codes: ReadonlyMap<string, string>): { at: string; code: string | undefined }[] {
  const source = text(file).replace(HELPER, (body) => body.replace(/[^\n]/g, ' '));
  return [...source.matchAll(/http\.StatusForbidden\b|\brefused\(w,/g)].flatMap((match) => {
    const line = source.slice(source.lastIndexOf('\n', match.index) + 1, source.indexOf('\n', match.index));
    if (/[=!]= http\.StatusForbidden|^\s*case |^\s*\/\//.test(line)) return [];
    const name = /\b(?:Code|Problem)[A-Z]\w*/.exec(source.slice(match.index, match.index + 300))?.[0];
    return [{ at: `${file}:${String(source.slice(0, match.index).split('\n').length)}`, code: name === undefined ? undefined : codes.get(name) }];
  });
}

const shared = constants(goFiles('extension'), new Map());
const own = constants(goFiles(join('internal', 'api')), shared);
const extras = readdirSync(join(root, 'extras'), { withFileTypes: true }).flatMap((entry) => (entry.isDirectory() ? [join('extras', entry.name)] : []));
const written = [
  ...goFiles('extension').flatMap((file) => refusals(file, shared)),
  ...extras.flatMap((dir) => {
    const files = goFiles(dir);
    const codes = constants(files, shared);
    return files.flatMap((file) => refusals(file, codes));
  }),
  // The console's own API, and its gate in front of every extra.
  ...[...goFiles(join('internal', 'api')), ...goFiles(join('internal', 'web'))].flatMap((file) => refusals(file, own)),
];

describe('the codes the server refuses with', () => {
  it('are read, each 403 with its code', () => {
    expect(written.length).toBeGreaterThan(50);
    expect(written.filter((one) => one.at.startsWith(join('internal', 'api'))).length).toBeGreaterThan(15);
    expect(written.filter((one) => one.code === undefined).map((one) => one.at)).toEqual([]);
  });

  it('are each classed: a refusal, or named above', () => {
    const unclassed = written.filter(({ code = '' }) => !REFUSED_CODES.has(code) && !(code in NOT_SHARED));
    expect(unclassed.map(({ at, code }) => `${at} ${String(code)}`)).toEqual([]);
  });

  it('are classed once, and none is a code no longer written', () => {
    const codes = new Set(written.map((one) => one.code));
    const classed = [...REFUSED_CODES, ...Object.keys(NOT_SHARED)];
    expect(classed.filter((code) => !codes.has(code))).toEqual([]);
    expect(new Set(classed).size).toBe(classed.length);
  });
});
