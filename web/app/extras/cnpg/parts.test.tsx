import { cleanup, render } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';

import { Bar } from './parts';

afterEach(cleanup);

describe('a used-over-capacity bar', () => {
  it.each([
    [79, 'var(--color-ok)'],
    [80, 'var(--color-warn)'],
    [90, 'var(--color-bad)'],
  ])('at %i%% is %s', (used, color) => {
    const { container } = render(<Bar used={used} total={100} label="data" />);
    expect(container.querySelector<HTMLElement>('[role="img"] > div')?.style.background).toBe(color);
  });
});
