import { render, screen } from '@testing-library/react';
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
});
