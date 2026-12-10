import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { Contained } from './Contained';

function Broken(): never {
  throw new Error('the tab broke');
}

afterEach(() => {
  vi.restoreAllMocks();
});

describe('Contained', () => {
  it('draws one line in place of what failed, with the reason on hover, and keeps its siblings', () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined);
    render(
      <div>
        <p>beside it</p>
        <Contained what="Argo CD">
          <Broken />
        </Contained>
      </div>,
    );
    const line = screen.getByRole('alert');
    expect(line.textContent).toBe('Argo CD failed to render.');
    expect(line.getAttribute('title')).toBe('the tab broke');
    expect(screen.getByText('beside it')).toBeDefined();
  });

  it('draws nothing when quiet', () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const { container } = render(
      <Contained what="What's new" quiet>
        <Broken />
      </Contained>,
    );
    expect(container.innerHTML).toBe('');
  });

  it('draws its children when nothing fails', () => {
    render(
      <Contained what="Argo CD">
        <p>the tab</p>
      </Contained>,
    );
    expect(screen.getByText('the tab')).toBeDefined();
  });

  it('draws the next subject after a failure, once its reset key changes', () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const { rerender } = render(
      <Contained what="This panel" resetKey="one">
        <Broken />
      </Contained>,
    );
    expect(screen.getByRole('alert').textContent).toBe('This panel failed to render.');
    rerender(
      <Contained what="This panel" resetKey="two">
        <p>the next one</p>
      </Contained>,
    );
    expect(screen.getByText('the next one')).toBeDefined();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('carries a × where it is given a way to close what failed, and none otherwise', () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const onClose = vi.fn();
    const { unmount } = render(
      <Contained what="This panel" onClose={onClose}>
        <Broken />
      </Contained>,
    );
    expect(screen.getByRole('alert').textContent).toBe('This panel failed to render.');
    // No Escape named where the caller does not close it with Escape.
    expect(screen.getByRole('button', { name: 'Close' }).getAttribute('title')).toBe('Close');
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    expect(onClose).toHaveBeenCalledTimes(1);
    unmount();
    const escaped = render(
      <Contained what="This panel" onClose={onClose} closesOnEscape>
        <Broken />
      </Contained>,
    );
    expect(screen.getByRole('button', { name: 'Close' }).getAttribute('title')).toBe('Close (Escape)');
    escaped.unmount();
    render(
      <Contained what="Argo CD">
        <Broken />
      </Contained>,
    );
    expect(screen.queryByRole('button')).toBeNull();
  });
});
