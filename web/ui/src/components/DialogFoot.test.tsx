import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative } from 'node:path';
import { fireEvent, render, screen } from '@testing-library/react';
import ts from 'typescript';
import { describe, expect, it, vi } from 'vitest';

import { btnDanger, btnPrimary } from './buttons';
import { DialogFoot } from './DialogFoot';

const words = () => screen.getAllByRole('button').map((button) => button.textContent);

describe('DialogFoot', () => {
  it('draws the way back before the act', () => {
    const onClick = vi.fn();
    render(
      <DialogFoot cancel={{ onClick }}>
        <button type="button" className={btnDanger}>
          Delete
        </button>
      </DialogFoot>,
    );
    expect(words()).toEqual(['Cancel', 'Delete']);
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(onClick).toHaveBeenCalledOnce();
  });

  it('takes another word for the way back, and keeps the rest of the row before both', () => {
    render(
      <DialogFoot cancel={{ label: 'Keep editing', onClick: () => undefined, focus: true }} start={<button type="button">Remove</button>}>
        <button type="button" className={btnPrimary}>
          Save
        </button>
      </DialogFoot>,
    );
    expect(words()).toEqual(['Remove', 'Keep editing', 'Save']);
    const back = screen.getByRole('button', { name: 'Keep editing' });
    expect(back.hasAttribute('data-dialog-focus')).toBe(true);
    // The two buttons go to the next line together, without the rest.
    expect(back.parentElement?.contains(screen.getByRole('button', { name: 'Save' }))).toBe(true);
    expect(back.parentElement?.contains(screen.getByRole('button', { name: 'Remove' }))).toBe(false);
  });
});

// Read from the source: the act of every dialog, in the console and in its
// extras, is inside a `DialogFoot`, which is what puts the way back before it.

const ROOT = join(__dirname, '..');
const EXTRAS = join(__dirname, '..', '..', '..', 'app', 'extras');

/** What's new has one button, which is no act and has no way back. */
const ONE_BUTTON = ['whatsnew/WhatsNew.tsx'];

function sources(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) return sources(path);
    return name.endsWith('.tsx') && !name.includes('.test.') ? [path] : [];
  });
}

/** The lines where an act stands in a dialog's own markup and outside its foot,
 *  or in the foot's `start`, which is before the way back. A red button may be
 *  there beside an act of the foot, such as About's Remove beside Open. */
export function actsOutsideTheFoot(name: string, text: string): number[] {
  const file = ts.createSourceFile(name, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  const found: number[] = [];
  const visit = (node: ts.Node, inDialog: boolean): void => {
    let inside = inDialog;
    if (ts.isJsxElement(node) || ts.isJsxSelfClosingElement(node)) {
      const opening = ts.isJsxElement(node) ? node.openingElement : node;
      const tag = opening.tagName.getText();
      if (tag === 'Dialog') inside = true;
      if (tag === 'DialogFoot') {
        const start = opening.attributes.properties.find((p) => ts.isJsxAttribute(p) && p.name.getText() === 'start');
        const act = ts.isJsxElement(node) && node.children.some((child) => !ts.isJsxText(child) || child.getText().trim() !== '');
        if (start !== undefined && (act ? /\bbtnPrimary\b/ : /\bbtn(Primary|Danger)\b/).test(start.getText())) {
          found.push(file.getLineAndCharacterOfPosition(start.getStart()).line + 1);
        }
        return;
      }
      const look = opening.attributes.properties.find((p) => ts.isJsxAttribute(p) && p.name.getText() === 'className');
      if (inside && /\bbtn(Primary|Danger)\b/.test(look?.getText() ?? '')) {
        found.push(file.getLineAndCharacterOfPosition(node.getStart()).line + 1);
      }
    }
    ts.forEachChild(node, (child) => visit(child, inside));
  };
  visit(file, false);
  return found;
}

describe("every dialog's act", () => {
  it('is in its foot, after the way back', () => {
    const files = [...sources(ROOT), ...sources(EXTRAS)];
    expect(files.length).toBeGreaterThan(100);
    const wrong = files.flatMap((path) => {
      const name = relative(ROOT, path).split('\\').join('/');
      return ONE_BUTTON.includes(name) ? [] : actsOutsideTheFoot(name, readFileSync(path, 'utf8')).map((line) => `${name}:${String(line)}`);
    });
    expect(wrong).toEqual([]);
  });

  it('is found where a dialog draws its own foot', () => {
    const own = `const A = () => (
      <Dialog title="a" onClose={b}>
        <div>
          <button className={btnDanger}>Delete</button>
          <button className={btnSecondary}>Cancel</button>
        </div>
        <DialogFoot cancel={{ onClick: b }}><button className={btnPrimary}>Save</button></DialogFoot>
      </Dialog>
    );`;
    expect(actsOutsideTheFoot('own.tsx', own)).toEqual([4]);
  });

  it('is found where a foot has it before the way back', () => {
    const foot = (start: string, act: string) => `const A = () => <DialogFoot cancel={{ onClick: b }} start={<button className={${start}}>x</button>}>${act}</DialogFoot>;`;
    const open = '<a className={btnPrimary}>Open</a>';
    expect(actsOutsideTheFoot('a.tsx', foot('btnPrimary', ''))).toEqual([1]);
    expect(actsOutsideTheFoot('a.tsx', foot('btnDanger', ''))).toEqual([1]);
    expect(actsOutsideTheFoot('a.tsx', foot('btnPrimary', open))).toEqual([1]);
    expect(actsOutsideTheFoot('a.tsx', foot('btnDanger', open))).toEqual([]);
    expect(actsOutsideTheFoot('a.tsx', foot('btnSecondary', open))).toEqual([]);
  });
});
