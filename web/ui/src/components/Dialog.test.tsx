import { fireEvent, render } from '@testing-library/react';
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

  it('goes to the list, not back to the body, when nothing had the keyboard as it opened', () => {
    render(
      <div id="page">
        <table>
          <tbody>
            <tr tabIndex={0} aria-label="first row" />
          </tbody>
        </table>
      </div>,
    );
    expect(document.activeElement).toBe(document.body);

    const { unmount } = render(
      <Dialog title="Delete it?" onClose={vi.fn()}>
        <button type="button">Close it</button>
      </Dialog>,
    );
    expect(box().contains(document.activeElement)).toBe(true);

    unmount();
    expect(document.activeElement).toBe(document.querySelector('#page tbody > tr'));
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
