import { execFileSync } from 'node:child_process';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { afterAll, expect, it } from 'vitest';

/**
 * No picture of the console is a `data:` address. Its policy is
 * `default-src 'self'` with no `img-src` (internal/web/headers.go), so the
 * browser blocks one and draws a broken image, and Vite makes one of every
 * asset under 4 KB unless told not to: a 3 KB SVG reached a release that way.
 *
 * A one-picture build under the console's own build options, in a process of
 * its own: Vite does not run under jsdom.
 */
const web = resolve(import.meta.dirname, '..');
const dir = mkdtempSync(join(tmpdir(), 'kubetower-assets-'));
afterAll(() => {
  rmSync(dir, { recursive: true, force: true });
});

const BUILD = `
import { build, loadConfigFromFile } from 'vite';
const [web, dir] = process.argv.slice(1);
const found = await loadConfigFromFile({ command: 'build', mode: 'production' }, web + '/vite.config.ts');
const { assetsInlineLimit } = found.config.build;
const built = await build({
  root: dir,
  configFile: false,
  logLevel: 'silent',
  build: {
    write: false,
    ...(assetsInlineLimit === undefined ? {} : { assetsInlineLimit }),
    rolldownOptions: { input: dir + '/entry.js', preserveEntrySignatures: 'strict' },
  },
});
console.log(JSON.stringify(built.output.map((one) => ({ name: one.fileName, code: one.code ?? '' }))));
`;

it('builds the smallest picture as a file of its own', () => {
  writeFileSync(join(dir, 'dot.svg'), '<svg xmlns="http://www.w3.org/2000/svg"/>');
  writeFileSync(join(dir, 'entry.js'), "import dot from './dot.svg';\nexport default dot;\n");
  const printed = execFileSync(process.execPath, ['--input-type=module', '-e', BUILD, web, dir], { cwd: web, encoding: 'utf8' });
  const output = JSON.parse(printed) as { name: string; code: string }[];
  expect(output.map((one) => one.name).filter((name) => name.endsWith('.svg'))).toHaveLength(1);
  expect(output.filter((one) => one.code.includes('data:image'))).toEqual([]);
});
