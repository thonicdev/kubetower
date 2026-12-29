import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative } from 'node:path';
import { expect, it } from 'vitest';

// The box that filters a page is `FilterBox` from `@kubetower/ui`. Read from
// the source, so an extra that draws its own fails here.

/** Not filters of what is on the page: each asks the server for a search. */
const SEARCHES = ['kafka/Messages.tsx', 'redis/InstancePage.tsx'];

function sources(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) return sources(path);
    return name.endsWith('.tsx') && !name.includes('.test.') ? [path] : [];
  });
}

it('no extra draws a filter box of its own', () => {
  const own = sources(__dirname).filter((path) => readFileSync(path, 'utf8').includes('type="search"'));
  expect(own.map((path) => relative(__dirname, path).split('\\').join('/')).sort()).toEqual(SEARCHES);
});
