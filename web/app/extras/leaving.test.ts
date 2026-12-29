import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative } from 'node:path';
import { describe, expect, it } from 'vitest';

// A link of an extra that leaves the console is `ExternalLink` from
// `@kubetower/ui`, which checks its address and draws its icon. Read from the
// source, so an anchor written by hand on any extra's page fails here.

const ROOT = __dirname;

/** The arrow alone in a tile's corner, and a table in a window of the console. */
const OWN = ['argocd/ExternalArrow.tsx', 'cnpg/TableWindow.tsx'];

/** A new tab asked for by hand, however the attribute is written. */
const NEW_TAB = /\btarget\s*[=:]\s*\{?\s*["'`]_blank["'`]/;

function sources(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) return sources(path);
    return name.endsWith('.tsx') && !name.includes('.test.') ? [path] : [];
  });
}

describe("the extras' links that leave the console", () => {
  it('are the shared one', () => {
    const files = sources(ROOT);
    expect(files.length).toBeGreaterThan(20);
    const byHand = files.filter((path) => NEW_TAB.test(readFileSync(path, 'utf8')));
    expect(byHand.map((path) => relative(ROOT, path).split('\\').join('/')).sort()).toEqual(OWN);
  });

  it.each(['target="_blank"', "target={'_blank'}", 'target={`_blank`}', "{...{ target: '_blank' }}"])('are found by hand as %s', (written) => {
    expect(NEW_TAB.test(`<a href={to} ${written}>x</a>`)).toBe(true);
  });
});
