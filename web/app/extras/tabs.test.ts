import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative } from 'node:path';
import { expect, it } from 'vitest';

// A row of tabs in an extra is `Tabs` from `@kubetower/ui`. Read from the
// source, so an extra that draws its own fails here.

function sources(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) return sources(path);
    return name.endsWith('.tsx') && !name.includes('.test.') ? [path] : [];
  });
}

it('no extra draws a row of tabs of its own', () => {
  const files = sources(__dirname).map((path) => ({ name: relative(__dirname, path).split('\\').join('/'), text: readFileSync(path, 'utf8') }));
  expect(files.filter((f) => /role=["{']+(tab|tablist)\b/.test(f.text)).map((f) => f.name)).toEqual([]);
  expect(files.filter((f) => f.text.includes('<Tabs')).map((f) => f.name).sort()).toEqual([
    'argocd/ApplicationPage.tsx',
    'cnpg/TableWindow.tsx',
    'kafka/ClusterPage.tsx',
    'kafka/GroupPage.tsx',
    'kafka/TopicPage.tsx',
    'security/SecurityPage.tsx',
    'security/WorkloadPage.tsx',
  ]);
});
