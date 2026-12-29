import { cleanup, render } from '@testing-library/react';
import { useLayoutEffect, type ReactNode } from 'react';
import { afterEach, expect, it } from 'vitest';

import { KeyLayer } from './layers';
import { installKeyboardStack, resetKeyboardStack } from './stack';
import { useEscape } from './useKeyLayer';

afterEach(() => {
  cleanup();
  resetKeyboardStack();
});

function Claimant({ onEscape }: { onEscape: () => void }): ReactNode {
  useEscape(KeyLayer.Dialog, onEscape);
  return null;
}

/** Presses Escape as soon as the screen has changed, before anything an effect does later. */
function Screen({ step, heard }: { step: string; heard: string[] }): ReactNode {
  useLayoutEffect(() => {
    if (step === 'after') window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
  }, [step]);
  return <Claimant onEscape={() => heard.push(step)} />;
}

it('gives a key pressed as the screen changes to the handler of the new screen', () => {
  const release = installKeyboardStack();
  const heard: string[] = [];
  const { rerender } = render(<Screen step="before" heard={heard} />);
  rerender(<Screen step="after" heard={heard} />);
  expect(heard).toEqual(['after']);
  release();
});

/** The same press, as a dialog appears over a drawer that is already there. */
function Over({ open, heard }: { open: boolean; heard: string[] }): ReactNode {
  useLayoutEffect(() => {
    if (open) window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
  }, [open]);
  return (
    <>
      <Layer at={KeyLayer.Drawer} onEscape={() => heard.push('drawer')} />
      {open ? <Layer at={KeyLayer.Dialog} onEscape={() => heard.push('dialog')} /> : null}
    </>
  );
}

function Layer({ at, onEscape }: { at: number; onEscape: () => void }): ReactNode {
  useEscape(at, onEscape);
  return null;
}

it('gives a key pressed as a dialog appears to the dialog, not to the drawer under it', () => {
  const release = installKeyboardStack();
  const heard: string[] = [];
  const { rerender } = render(<Over open={false} heard={heard} />);
  rerender(<Over open heard={heard} />);
  expect(heard).toEqual(['dialog']);
  release();
});
