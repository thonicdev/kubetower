import { fireEvent, render } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { KeyboardStack } from '../keyboard/KeyboardStack';
import { KeyLayer } from '../keyboard/layers';
import { resetKeyboardStack } from '../keyboard/stack';
import { Dialog } from './Dialog';

afterEach(() => {
  resetKeyboardStack();
});

function veil(): HTMLElement {
  const box = document.querySelector('[role="dialog"]');
  const element = box?.parentElement;
  if (!(element instanceof HTMLElement)) throw new Error('no veil');
  return element;
}

function box(): HTMLElement {
  const element = document.querySelector('[role="dialog"]');
  if (!(element instanceof HTMLElement)) throw new Error('no dialog');
  return element;
}

describe('Escape, claimed from the one keyboard stack', () => {
  it('closes the dialog', () => {
    const onClose = vi.fn();
    render(
      <KeyboardStack>
        <Dialog title="Arrange" onClose={onClose}>
          nothing
        </Dialog>
      </KeyboardStack>,
    );

    fireEvent.keyDown(window, { key: 'Escape' });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('leaves a dialog underneath alone when something above it claims the key', () => {
    const under = vi.fn();
    const over = vi.fn();
    render(
      <KeyboardStack>
        <Dialog title="Arrange" onClose={under}>
          nothing
        </Dialog>
        <Dialog title="Really?" onClose={over} layer={KeyLayer.Overlay}>
          nothing
        </Dialog>
      </KeyboardStack>,
    );

    fireEvent.keyDown(window, { key: 'Escape' });

    // An order kept as a CSS z-index read by hand is how one keystroke ends up
    // doing the opposite of what it looks like. Here it is a number in
    // `keyboard/layers.ts`.
    expect(over).toHaveBeenCalledTimes(1);
    expect(under).not.toHaveBeenCalled();
  });

  it('ignores every other key, so typing still reaches the page', () => {
    const onClose = vi.fn();
    render(
      <KeyboardStack>
        <Dialog title="Arrange" onClose={onClose}>
          nothing
        </Dialog>
      </KeyboardStack>,
    );

    fireEvent.keyDown(window, { key: 'a' });
    expect(onClose).not.toHaveBeenCalled();
  });
});

describe('a click on the veil, and not on the box', () => {
  it('closes when the press and the release are both on the veil', () => {
    const onClose = vi.fn();
    render(
      <Dialog title="Arrange" onClose={onClose}>
        nothing
      </Dialog>,
    );

    fireEvent.mouseDown(veil());
    fireEvent.click(veil());
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('does not close on a click inside the dialog', () => {
    const onClose = vi.fn();
    render(
      <Dialog title="Arrange" onClose={onClose}>
        nothing
      </Dialog>,
    );

    fireEvent.mouseDown(box());
    fireEvent.click(box());
    // "A modal that closes when you miss a button by four pixels is a modal
    // people stop reading."
    expect(onClose).not.toHaveBeenCalled();
  });

  it('does not close when a drag began inside the dialog and ended outside it', () => {
    const onClose = vi.fn();
    render(
      <Dialog title="Arrange" onClose={onClose}>
        nothing
      </Dialog>,
    );

    // Selecting text in the dialog and releasing beyond its edge. The click
    // event's target is then the common ancestor, which IS the veil here - so
    // without the mousedown guard this is indistinguishable from a dismissal.
    fireEvent.mouseDown(box());
    fireEvent.click(veil());
    expect(onClose).not.toHaveBeenCalled();
  });
});

describe('the keyboard is handed in and given back', () => {
  it('focuses the field the dialog names', () => {
    render(
      <Dialog title="Arrange" onClose={vi.fn()}>
        <button type="button">first</button>
        <input data-dialog-focus aria-label="type the name" />
      </Dialog>,
    );

    expect(document.activeElement?.getAttribute('aria-label')).toBe('type the name');
  });

  it('falls back to the first field, then to a button', () => {
    const { unmount } = render(
      <Dialog title="Arrange" onClose={vi.fn()}>
        <input aria-label="nameplate" />
      </Dialog>,
    );
    expect(document.activeElement?.getAttribute('aria-label')).toBe('nameplate');
    unmount();

    render(
      <Dialog title="Arrange" onClose={vi.fn()}>
        <p>nothing to type</p>
      </Dialog>,
    );
    // The Close control, which is both the commit and the way out.
    expect(document.activeElement?.getAttribute('aria-label')).toBe('Close');
  });

  it('gives the keyboard back to whatever opened it', () => {
    const opener = document.createElement('button');
    opener.textContent = 'Arrange';
    document.body.appendChild(opener);
    opener.focus();

    const { unmount } = render(
      <Dialog title="Arrange" onClose={vi.fn()}>
        <input aria-label="nameplate" />
      </Dialog>,
    );
    expect(document.activeElement).not.toBe(opener);

    unmount();
    // "So dismissing a confirmation returns the operator to the icon they
    // clicked rather than to the top of the document."
    expect(document.activeElement).toBe(opener);
    opener.remove();
  });

  it('does not chase an opener that has left the document', () => {
    const opener = document.createElement('button');
    document.body.appendChild(opener);
    opener.focus();

    const { unmount } = render(
      <Dialog title="Arrange" onClose={vi.fn()}>
        <input aria-label="nameplate" />
      </Dialog>,
    );

    // The row it sat in was refreshed away while the dialog was up. Focusing a
    // detached node moves the keyboard to <body> without saying so.
    opener.remove();
    expect(() => {
      unmount();
    }).not.toThrow();
  });
});

describe('Tab stays inside', () => {
  it('cycles from the last control to the first and back, and pulls nothing back by itself', () => {
    const outside = document.createElement('button');
    document.body.appendChild(outside);

    render(
      <Dialog title="Delete pod web-0?" onClose={vi.fn()}>
        <input aria-label="name" />
        <button type="button">Cancel</button>
        <button type="button" disabled>
          Delete
        </button>
      </Dialog>,
    );
    const stops = [...box().querySelectorAll<HTMLElement>('button:not([disabled]), input')];
    const first = stops[0] as HTMLElement;
    const last = stops[stops.length - 1] as HTMLElement;
    expect(last.textContent).toBe('Cancel');

    last.focus();
    fireEvent.keyDown(last, { key: 'Tab' });
    expect(document.activeElement).toBe(first);
    fireEvent.keyDown(first, { key: 'Tab', shiftKey: true });
    expect(document.activeElement).toBe(last);

    // Escape and the veil are the ways out; focus put outside by a script is
    // not pulled back.
    outside.focus();
    expect(document.activeElement).toBe(outside);
    outside.remove();
  });
});

describe('where it is drawn', () => {
  it('is drawn on the body, not inside what opened it, and its events still reach the opener', () => {
    const clicked = vi.fn();
    const { container } = render(
      <KeyboardStack>
        <div className="relative z-20" onClick={clicked}>
          <Dialog title="Delete pod web-0?" onClose={() => undefined}>
            <button type="button">Delete</button>
          </Dialog>
        </div>
      </KeyboardStack>,
    );

    expect(veil().parentElement).toBe(document.body);
    expect(container.querySelector('[role="dialog"]')).toBeNull();
    fireEvent.click(box().querySelector('button:not([aria-label])') as HTMLElement);
    expect(clicked).toHaveBeenCalledTimes(1);
  });

  it('keeps a dialog opened inside another one inside it, over it, even when both open at once', () => {
    render(
      <KeyboardStack>
        <Dialog title="Edit the manifest" onClose={() => undefined}>
          <Dialog title="Apply?" onClose={() => undefined} layer={KeyLayer.Confirm}>
            nothing
          </Dialog>
        </Dialog>
      </KeyboardStack>,
    );

    const [outer, inner] = [...document.querySelectorAll('[role="dialog"]')];
    expect(outer?.getAttribute('aria-labelledby')).toBe(
      [...document.querySelectorAll('h2')].find((h) => h.textContent === 'Edit the manifest')?.id,
    );
    expect(outer?.parentElement?.parentElement).toBe(document.body);
    expect(inner !== undefined && outer?.contains(inner)).toBe(true);
  });
});

/** A list, a verb that goes disabled while its preview is read, and the
 *  confirmation it opens - the way every verb of the console works. */
describe('a verb whose button lost the keyboard before its confirmation opened', () => {
  const LIST = (
    <div id="page">
      <table>
        <tbody>
          <tr aria-hidden="true" />
          <tr tabIndex={0} data-rowid="a" aria-label="first row" />
        </tbody>
      </table>
    </div>
  );

  function Verb({ open, reading, gone = false, outcome = false }: { open: boolean; reading: boolean; gone?: boolean; outcome?: boolean }): ReactNode {
    return (
      <>
        {gone ? null : (
          <button type="button" disabled={reading}>
            Delete
          </button>
        )}
        {open ? (
          <Dialog title="Delete it?" onClose={() => undefined} layer={KeyLayer.Confirm}>
            <button type="button">Cancel</button>
          </Dialog>
        ) : null}
        {outcome ? (
          <Dialog key="outcome" title="Deleted" onClose={() => undefined} layer={KeyLayer.Confirm}>
            nothing
          </Dialog>
        ) : null}
      </>
    );
  }

  const named = (text: string): HTMLButtonElement => {
    const found = [...document.querySelectorAll('button')].find((one) => one.textContent === text);
    if (found === undefined) throw new Error(`no button ${text}`);
    return found;
  };
  const row = (): Element | null => document.querySelector('[data-rowid]');

  /** Press the verb, let the browser drop its focus as it goes disabled, and
   *  open the confirmation. jsdom keeps the focus on a disabled button. */
  function open(draw: (verb: ReactNode) => ReactNode): (verb: ReactNode) => void {
    const { rerender } = render(draw(<Verb open={false} reading={false} />));
    named('Delete').focus();
    fireEvent.click(named('Delete'));
    named('Delete').blur();
    rerender(draw(<Verb open={false} reading />));
    expect(document.activeElement).toBe(document.body);
    rerender(draw(<Verb open reading={false} />));
    expect(document.activeElement?.closest('[role="dialog"]')).not.toBeNull();
    return (verb) => rerender(draw(verb));
  }

  const onPage = (verb: ReactNode): ReactNode => (
    <KeyboardStack>
      {LIST}
      {verb}
    </KeyboardStack>
  );
  const inEditor = (verb: ReactNode): ReactNode => (
    <KeyboardStack>
      {LIST}
      <Dialog title="Edit the manifest" onClose={() => undefined}>
        {verb}
        <button type="button">Reset</button>
      </Dialog>
    </KeyboardStack>
  );
  const inDrawer = (verb: ReactNode): ReactNode => (
    <KeyboardStack>
      {LIST}
      <aside id="drawer">
        <button type="button">Copy name</button>
        {verb}
      </aside>
    </KeyboardStack>
  );

  it.each([
    ['on the page', onPage],
    ['in another dialog', inEditor],
    ['in the drawer', inDrawer],
  ])('gets it back once it is enabled again, %s', (_, draw) => {
    const show = open(draw);
    show(<Verb open={false} reading={false} />);
    expect(document.activeElement).toBe(named('Delete'));
  });

  it.each([
    ['on the page', onPage],
    ['in another dialog', inEditor],
    ['in the drawer', inDrawer],
  ])('gets it back after the outcome that followed the plan, disabled until then, %s', (_, draw) => {
    const show = open(draw);
    show(<Verb open reading />);
    // The plan closes and the outcome opens in one commit, the verb still busy.
    show(<Verb open={false} reading outcome />);
    expect(document.activeElement?.closest('[role="dialog"]')?.querySelector('h2')?.textContent).toBe('Deleted');
    show(<Verb open={false} reading={false} />);
    expect(document.activeElement).toBe(named('Delete'));
  });

  it.each([
    ['in another dialog', inEditor, '[role="dialog"]'],
    ['in the drawer', inDrawer, '#drawer'],
  ])('is gone %s: the keyboard stays in there, not in the list behind', (_, draw, layer) => {
    const show = open(draw);
    show(<Verb open={false} reading={false} gone />);
    expect(document.activeElement?.closest(layer)).not.toBeNull();
    expect(document.activeElement?.closest('#page')).toBeNull();
  });

  it('is gone with nothing else open: the first row of the list, past a spacer', () => {
    const show = open(onPage);
    show(<Verb open={false} reading={false} gone />);
    expect(document.activeElement).toBe(row());
  });

  it('is behind a dialog still open: the keyboard stays in that dialog', () => {
    const two = (inner: boolean, outer: boolean): ReactNode => (
      <KeyboardStack>
        {LIST}
        <button type="button">Delete</button>
        {outer ? (
          <Dialog title="Under" onClose={() => undefined}>
            <button type="button">Stay</button>
          </Dialog>
        ) : null}
        {inner ? (
          <Dialog title="Over" onClose={() => undefined} layer={KeyLayer.Overlay}>
            nothing
          </Dialog>
        ) : null}
      </KeyboardStack>
    );
    const { rerender } = render(two(false, false));
    rerender(two(false, true));
    named('Delete').focus();
    rerender(two(true, true));
    rerender(two(false, true));
    expect(document.activeElement?.closest('[role="dialog"]')?.querySelector('h2')?.textContent).toBe('Under');
  });

  it('leaves the keyboard where it was when nothing opened the dialog', () => {
    const { rerender } = render(onPage(null));
    rerender(
      onPage(
        <Dialog title="New here" onClose={() => undefined}>
          nothing
        </Dialog>,
      ),
    );
    rerender(onPage(null));
    expect(document.activeElement).toBe(document.body);
  });

  it('that opened by itself goes to the list where the control that had the keyboard has gone', () => {
    const { rerender } = render(onPage(<button type="button">Refresh</button>));
    named('Refresh').focus();
    const alone = (
      <Dialog title="New here" onClose={() => undefined}>
        nothing
      </Dialog>
    );
    rerender(onPage(<>{alone}</>));
    // Gone in the commit that opened the dialog, it is nobody's to go back to.
    rerender(onPage(null));
    expect(document.activeElement).toBe(document.body);

    const beside = (dialog: ReactNode, refresh: boolean): ReactNode => (
      <>
        {refresh ? <button type="button">Refresh</button> : null}
        {dialog}
      </>
    );
    rerender(onPage(beside(null, true)));
    named('Refresh').focus();
    rerender(onPage(beside(alone, true)));
    rerender(onPage(beside(alone, false)));
    rerender(onPage(beside(null, false)));
    expect(document.activeElement).toBe(row());
  });

  it('forgets the last control once the person clicks beside every control', () => {
    const page = (dialog: ReactNode): ReactNode => (
      <>
        <button type="button">Refresh</button>
        {dialog}
      </>
    );
    const { rerender } = render(onPage(page(null)));
    named('Refresh').focus();
    named('Refresh').blur();
    fireEvent.click(document.body);
    rerender(
      onPage(
        page(
          <Dialog title="New here" onClose={() => undefined}>
            nothing
          </Dialog>,
        ),
      ),
    );
    rerender(onPage(page(null)));
    expect(document.activeElement).toBe(document.body);
  });

  it.each(['Enter', ' '])('the key that closed it (%j) does nothing where the keyboard goes next, until it is up', (key) => {
    const show = open(onPage);
    const heard = vi.fn();
    const hear = (event: Event): void => {
      heard(event.type);
    };
    fireEvent.keyDown(named('Cancel'), { key });
    show(<Verb open={false} reading={false} />);
    const back = named('Delete');
    for (const type of ['keydown', 'keypress', 'keyup']) back.addEventListener(type, hear);

    // Held: its repeats, then its release. A prevented press clicks nothing.
    expect(fireEvent.keyDown(back, { key, repeat: true })).toBe(false);
    expect(fireEvent.keyPress(back, { key, charCode: 13 })).toBe(false);
    expect(fireEvent.keyUp(back, { key })).toBe(false);
    expect(heard).not.toHaveBeenCalled();

    // The next press is the person's own.
    expect(fireEvent.keyDown(back, { key })).toBe(true);
    expect(fireEvent.keyUp(back, { key })).toBe(true);
    expect(heard.mock.calls.flat()).toEqual(['keydown', 'keyup']);
  });

  it('a key released in another window does not take the next press with it', () => {
    const show = open(onPage);
    fireEvent.keyDown(named('Cancel'), { key: 'Enter' });
    fireEvent.blur(window);
    show(<Verb open={false} reading={false} />);
    expect(fireEvent.keyUp(named('Delete'), { key: 'Enter' })).toBe(true);
  });

  it.each(['Enter', ' '])('a press of its own is heard after a release (%j) that never was', (key) => {
    const show = open(onPage);
    fireEvent.keyDown(named('Cancel'), { key });
    show(<Verb open={false} reading={false} />);
    // No keyup: the system took it. The next press is not a repeat.
    expect(fireEvent.keyDown(named('Delete'), { key })).toBe(true);
    expect(fireEvent.keyUp(named('Delete'), { key })).toBe(true);
  });

  it('leaves the keyboard with what took it while the dialog closed', () => {
    const show = open(onPage);
    /** Takes the keyboard as it is drawn, in the commit that closes the dialog. */
    const Field = (): ReactNode => <input autoFocus aria-label="Rename" />;
    show(
      <>
        <button type="button">Delete</button>
        <Field />
      </>,
    );
    expect(document.activeElement?.getAttribute('aria-label')).toBe('Rename');
  });
});
