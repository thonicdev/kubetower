import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative } from 'node:path';
import ts from 'typescript';
import { describe, expect, it } from 'vitest';

// The title of an extra's page is drawn with `pageTitle` from `@kubetower/ui`,
// by the page or by `ListHead` and `PageHeader`. Read from the source, so a
// title with a size, a weight or a color of its own fails here, whatever the
// state of the page it stands in.

const ROOT = __dirname;

/** What may stand beside `pageTitle`: a name in a fixed-width font. */
const LOOKS = ['{pageTitle}', '{`${pageTitle} font-mono`}'];
/** Also drawn in a pod's panel, where it is smaller than the panel's name. */
const TWO_PLACES = "{compact ? 'min-w-0 text-base font-medium wrap-anywhere text-fg' : pageTitle}";

function sources(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) return sources(path);
    return name.endsWith('.tsx') && !name.includes('.test.') ? [path] : [];
  });
}

/** Every title of the first level: the look it is given, and whether it is the shared one. */
function titles(name: string, text: string): { at: string; shared: boolean }[] {
  const file = ts.createSourceFile(name, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  const found: { at: string; shared: boolean }[] = [];
  const visit = (node: ts.Node): void => {
    if (ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) {
      const tag = node.tagName.getText();
      const given = new Map(node.attributes.properties.flatMap((p) => (ts.isJsxAttribute(p) ? [[p.name.getText(), p.initializer?.getText() ?? 'true'] as const] : [])));
      const at = `${name}:${String(file.getLineAndCharacterOfPosition(node.getStart()).line + 1)}`;
      const look = given.get('className') ?? '';
      if (tag === 'h1') found.push({ at, shared: LOOKS.includes(look) || (name === 'cnpg/ClusterPage.tsx' && look === TWO_PLACES) });
      if (tag === 'PageHeader' && given.get('heading') === '"h1"') found.push({ at, shared: given.get('extra') === 'true' });
    }
    ts.forEachChild(node, visit);
  };
  visit(file);
  return found;
}

describe("the title of an extra's page", () => {
  it('has the shared look', () => {
    const all = sources(ROOT).flatMap((path) => titles(relative(ROOT, path).split('\\').join('/'), readFileSync(path, 'utf8')));
    expect(all.length).toBeGreaterThan(25);
    expect(all.filter((one) => !one.shared).map((one) => one.at)).toEqual([]);
  });

  it('is found with a look of its own, wherever its attributes stand', () => {
    const own = (text: string) => titles('own.tsx', `const A = () => ${text};`).map((one) => one.shared);
    expect(own('<h1 title="a" className="text-sm">a</h1>')).toEqual([false]);
    expect(own('<h1 className={`${pageTitle} text-muted`}>a</h1>')).toEqual([false]);
    expect(own('<h1>a</h1>')).toEqual([false]);
    expect(own('<PageHeader kind="a" name="a" heading="h1" />')).toEqual([false]);
    expect(own('<h1 title="a" className={pageTitle}>a</h1>')).toEqual([true]);
    expect(own('<PageHeader kind="a" name="a" extra heading="h1" />')).toEqual([true]);
  });
});
