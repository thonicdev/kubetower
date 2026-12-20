import { act, cleanup, render } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { useMedia, useWindowHeight } from './useWindowFacts';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

/** A media query list whose answer the test sets, counting its listeners. */
function stubMedia(): { lists: number; added: number; set: (matches: boolean) => void } {
  const state = { lists: 0, added: 0, set: (_: boolean): void => undefined };
  let matches = false;
  const listeners = new Set<() => void>();
  vi.stubGlobal('matchMedia', (query: string) => {
    state.lists += 1;
    return {
      media: query,
      get matches() {
        return matches;
      },
      addEventListener: (_: string, listener: () => void) => {
        state.added += 1;
        listeners.add(listener);
      },
      removeEventListener: (_: string, listener: () => void) => {
        listeners.delete(listener);
      },
    };
  });
  state.set = (next) => {
    matches = next;
    for (const listener of listeners) listener();
  };
  return state;
}

/** A component the test renders again by changing `round`. */
function Probe({ round = 0 }: { round?: number }): ReactNode {
  const coarse = useMedia('(pointer: coarse)');
  const height = useWindowHeight();
  return <p data-testid="probe" data-round={round}>{`${String(coarse)} ${String(height)}`}</p>;
}

describe('useMedia and useWindowHeight', () => {
  it('subscribe once across renders that change nothing', () => {
    const media = stubMedia();
    const added = vi.spyOn(window, 'addEventListener');
    const view = render(<Probe />);
    const resizes = (): number => added.mock.calls.filter(([type]) => type === 'resize').length;
    const before = { lists: media.lists, added: media.added, resizes: resizes() };
    for (let round = 1; round <= 5; round += 1) view.rerender(<Probe round={round} />);
    expect({ lists: media.lists, added: media.added, resizes: resizes() }).toEqual(before);
    expect(before).toEqual({ lists: 1, added: 1, resizes: 1 });
    view.unmount();
  });

  it('still follow a change of the query and of the height', () => {
    const media = stubMedia();
    const view = render(<Probe />);
    expect(view.getByTestId('probe').textContent).toBe(`false ${String(window.innerHeight)}`);
    act(() => {
      media.set(true);
    });
    act(() => {
      vi.stubGlobal('innerHeight', 500);
      window.dispatchEvent(new Event('resize'));
    });
    expect(view.getByTestId('probe').textContent).toBe('true 500');
  });
});
