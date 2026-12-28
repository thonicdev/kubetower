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
