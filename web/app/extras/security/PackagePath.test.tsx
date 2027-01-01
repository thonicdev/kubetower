import { render } from '@testing-library/react';
import { expect, it } from 'vitest';

import { PackagePath } from './parts';

it('lets a line end after each slash of a long package, and leaves a short one as it is', () => {
  const { container, rerender } = render(<PackagePath path="github.com/example/storefront" whole={20} />);
  expect(container.textContent).toBe('github.com/example/storefront');
  expect(container.innerHTML).toBe('github.com/<wbr>example/<wbr>storefront');
  rerender(<PackagePath path="github.com/example/storefront" />);
  expect(container.innerHTML).toBe('github.com/example/storefront');
});
