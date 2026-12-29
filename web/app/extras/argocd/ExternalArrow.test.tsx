import { render, screen } from '@testing-library/react';
import { expect, it } from 'vitest';
import { ExternalArrow } from './ExternalArrow';

it('opens a web address in a new tab that cannot reach back, and says so', () => {
  render(<ExternalArrow href="https://argo.example.com/a" label="Open web in Argo CD" />);
  const link = screen.getByRole('link', { name: 'Open web in Argo CD (opens a new tab)' });
  expect(link.getAttribute('href')).toBe('https://argo.example.com/a');
  expect(link.getAttribute('rel')).toBe('noopener noreferrer');
});

it('is not drawn for an address that is not http or https', () => {
  const { container } = render(<ExternalArrow href="javascript:alert(1)" label="Open web in Argo CD" />);
  expect(container.innerHTML).toBe('');
});
