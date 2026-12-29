import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ExternalLink } from './ExternalLink';

describe('ExternalLink', () => {
  it('opens a new tab that cannot reach back, says so, and hides its icon', () => {
    render(<ExternalLink href="https://docs.example.com/a">The docs</ExternalLink>);
    const link = screen.getByRole('link', { name: 'The docs (opens a new tab)' });
    expect(link.getAttribute('href')).toBe('https://docs.example.com/a');
    expect(link.getAttribute('target')).toBe('_blank');
    expect(link.getAttribute('rel')).toBe('noopener noreferrer');
    expect(link.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
    // In one unbroken piece with the last letters of the last word, and in the line: an svg is a block by default.
    const end = link.querySelector('[data-external-end]');
    expect(end?.className).toBe('whitespace-nowrap');
    expect(end?.textContent).toBe('ocs');
    expect(link.textContent).toBe('The docs');
    expect(end?.querySelector('svg')?.classList.contains('inline')).toBe(true);
    expect(link.querySelector('use')?.getAttribute('href')).toBe('#i-external');
  });

  it('takes a longer name, and still says that it opens a new tab', () => {
    render(
      <ExternalLink href="http://argo.example.com" label="Open web in Argo CD">
        Open in Argo CD
      </ExternalLink>,
    );
    const link = screen.getByRole('link', { name: 'Open web in Argo CD (opens a new tab)' });
    expect(link.getAttribute('title')).toBe('Open web in Argo CD');
  });

  it.each(['javascript:alert(1)', 'data:text/html,x', '//host.example.com', 'git@example.com:a/b.git', 'oci://registry.example.com/a', '', undefined])(
    'draws %s as text, never as a link',
    (href) => {
      const { container } = render(<ExternalLink href={href}>somewhere</ExternalLink>);
      expect(container.textContent).toBe('somewhere');
      expect(container.querySelector('a, svg')).toBeNull();
    },
  );

  it('keeps no more than the last word with its icon', () => {
    render(<ExternalLink href="https://argo.example.com">Open in Argo CD</ExternalLink>);
    expect(document.querySelector('[data-external-end]')?.textContent).toBe('CD');
  });

  it.each(['', ' '])('draws nothing for the words "%s"', (words) => {
    const { container } = render(<ExternalLink href="https://docs.example.com/a">{words}</ExternalLink>);
    expect(container.childElementCount).toBe(0);
  });

  it('hands over its anchor and its press to whoever asks', () => {
    const [ref, onClick] = [vi.fn(), vi.fn((event: { preventDefault: () => void }) => event.preventDefault())];
    render(
      <ExternalLink href="https://ui.example.com" ref={ref} onClick={onClick}>
        Hubble UI
      </ExternalLink>,
    );
    const link = screen.getByRole('link');
    expect(ref).toHaveBeenCalledWith(link);
    fireEvent.click(link);
    expect(onClick).toHaveBeenCalledOnce();
  });

  it('keeps the look of a button among buttons', () => {
    render(
      <ExternalLink href="https://ui.example.com" look="button">
        Hubble UI
      </ExternalLink>,
    );
    const link = screen.getByRole('link', { name: 'Hubble UI (opens a new tab)' });
    expect(link.className).toContain('border-line');
    expect(link.querySelector('svg')).not.toBeNull();
  });
});
