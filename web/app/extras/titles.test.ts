import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative } from 'node:path';
import { describe, expect, it } from 'vitest';

// The title of an extra's page is drawn with `pageTitle` from `@kubetower/ui`,
// by the page or by `ListHead` and `PageHeader`. Read from the source, so a
// title with a size or a weight of its own fails here.

const ROOT = __dirname;

/** Also drawn in a pod's panel, where it is smaller than the panel's name. */
const TWO_PLACES = 'cnpg/ClusterPage.tsx';

function sources(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) return sources(path);
    return name.endsWith('.tsx') && !name.includes('.test.') ? [path] : [];
  });
}

describe("the title of an extra's page", () => {
  it('has the shared look', () => {
    const titles = sources(ROOT).flatMap((path) => {
      const name = relative(ROOT, path).split('\\').join('/');
      return [...readFileSync(path, 'utf8').matchAll(/<h1\s+className=(\S+)/g)].map((found) => ({ name, look: found[1] ?? '' }));
    });
    expect(titles.length).toBeGreaterThan(20);
    const own = titles.filter((one) => !/^\{(`\$\{)?pageTitle\b/.test(one.look)).map((one) => one.name);
    expect(own).toEqual([TWO_PLACES]);
  });
});
