import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';

import { ApiError, EnvelopeError, NotJsonError } from '../api';
import { Failure, PANEL_BOX, Pending, REFUSED_CODES, StateNotice } from './StateNotice';

afterEach(cleanup);

describe('Failure', () => {
  it("shows a plain-text body's sentence, where the server sent one", () => {
    // The extension gate's refusal is a sentence for the operator; the failure
    // draws it under its own title rather than only "expected JSON".
    const sentence = 'Alfa Center is not turned on for this cluster.';
    render(<Failure error={new NotJsonError(404, 'text/plain; charset=utf-8', sentence)} />);

    expect(screen.getByText('The answer was not JSON')).toBeDefined();
    expect(screen.getByText(sentence).hasAttribute('data-excerpt')).toBe(true);
  });

  it('draws the excerpt as text, never as markup', () => {
    const excerpt = '<b>bold</b><img src=x onerror=alert(1)>';
    const { container } = render(<Failure error={new NotJsonError(500, 'text/plain', excerpt)} />);

    expect(container.querySelector('[data-excerpt]')?.textContent).toBe(excerpt);
    expect(container.querySelector('b, img')).toBeNull();
  });

  it('draws nothing extra when there is no excerpt', () => {
    const { container } = render(<Failure error={new NotJsonError(401, 'text/html')} />);

    expect(container.querySelector('[data-excerpt]')).toBeNull();
  });

  it.each([...REFUSED_CODES])('says a 403 %s as a refusal, in the words of the server', (code) => {
    render(<Failure error={new ApiError(403, 'You may not list pods here.', { code })} onRetry={() => undefined} />);

    const notice = screen.getByRole('alert');
    expect(notice.getAttribute('data-refused')).toBe(code);
    expect(notice.textContent).toBe('RefusedYou may not list pods here.Try again');
    expect(screen.getByText('Refused').className).toContain('text-warn');
  });

  // An error an extra makes of its own carries the same two facts.
  const own = (status: number, code: string) => Object.assign(new Error('said by the route'), { status, code });

  it("says an extra's own error as a refusal too", () => {
    render(<Failure error={own(403, 'tunnel_forbidden')} />);

    expect(screen.getByText('Refused')).toBeDefined();
  });

  it.each([
    ['a 403 with a code nobody classed', new ApiError(403, 'no', { code: 'brand_new' }), 'The request failed (403)'],
    ['a 403 with no code', new ApiError(403, 'Forbidden'), 'The request failed (403)'],
    ["a request taken for another site's", new ApiError(403, 'no', { code: 'origin_rejected' }), 'The request failed (403)'],
    ['a Secret that is not the one expected', own(403, 'secret_unusable'), 'The request failed (403)'],
    ["a proxy's page answered 403", new NotJsonError(403, 'text/html'), 'The answer was not JSON'],
    ['a review that could not be made', new ApiError(503, 'no', { code: 'list_unreviewed' }), 'The request failed (503)'],
    ["the console's own account not granted", new ApiError(503, 'no', { code: 'console_not_granted' }), 'The request failed (503)'],
    ['a refusal code on another status', new ApiError(502, 'no', { code: 'list_forbidden' }), 'The request failed (502)'],
    ["a failure in an extra's own error", own(502, 'exec_failed'), 'The request failed (502)'],
    ['an answer out of contract', new EnvelopeError('no items'), "The console's own API answered out of contract"],
    ['a console that did not answer', new ApiError(0, 'network error'), 'The console could not be reached'],
    ['an error with no status', new Error('boom'), 'Something failed'],
  ])('keeps %s a failure', (_, error, title) => {
    render(<Failure error={error} />);

    expect(screen.getByRole('alert').hasAttribute('data-refused')).toBe(false);
    expect(screen.getByText(title).className).toContain('text-bad');
  });
});

describe('StateNotice', () => {
  it('draws an empty state as its title alone, with no sentence about it', () => {
    const { container } = render(<StateNotice state="empty" />);

    expect(container.textContent).toBe('Nothing here');
    expect(container.textContent).not.toContain('succeeded');
    expect(container.querySelectorAll('p')).toHaveLength(1);
  });

  it('asks again about something not installed, rather than offering to retry a failure', () => {
    // "Not installed" over "Try again": nothing failed.
    const reason = { code: 'unclassified' as const, message: 'No such kind here.', retryable: true };
    const { rerender } = render(<StateNotice state="absent" reason={reason} onRetry={() => {}} />);
    expect(screen.getByRole('button').textContent).toBe('Refresh');

    rerender(<StateNotice state="unreachable" reason={reason} onRetry={() => {}} />);
    expect(screen.getByRole('button').textContent).toBe('Try again');
  });

  it("uses the state's own word unless a title names a different subject, and keeps the state", () => {
    const { container, rerender } = render(<StateNotice state="absent" />);
    expect(container.textContent).toContain('Not installed');

    rerender(<StateNotice state="absent" title="No such page in this console" />);
    expect(container.textContent).toContain('No such page in this console');
    expect(container.textContent).not.toContain('Not installed');
    expect(container.querySelector('[data-state]')?.getAttribute('data-state')).toBe('absent');
  });
});

// The list panel has no padding, so a boxed notice drawn in
// the table's place takes its margin from `PANEL_BOX`, keyed on `data-box`. The
// pending line keeps its own padding and is not boxed.
describe('a notice in the list panel', () => {
  it('marks the two boxes, and only them, for the panel to set apart', () => {
    const { container } = render(
      <div id="panel" className={PANEL_BOX}>
        <Failure error={new Error('boom')} />
        <StateNotice state="unreachable" reason={undefined} />
        <StateNotice state="unreachable" reason={undefined} compact />
        <Pending what="the pods" />
      </div>,
    );
    const boxed = [...container.querySelectorAll('#panel > [data-box]')].map((box) => box.getAttribute('role'));
    expect(boxed).toStrictEqual(['alert', 'status']);
    expect(PANEL_BOX).toBe('[&>[data-box]]:m-3');
  });
});

// An object not there any more, on a cluster that serves its kind, is gone -
// never "Not installed", whose next move is to install something.
describe('an object that is gone', () => {
  it('reads as gone, and a kind nothing serves still reads as not installed', () => {
    const { container, unmount } = render(
      <StateNotice state="absent" reason={{ code: 'no_such_object', message: 'configmaps "web" not found' }} />,
    );
    expect(container.textContent).toContain('No longer exists');
    expect(container.textContent).not.toContain('Not installed');
    unmount();
    render(<StateNotice state="absent" reason={{ code: 'no_such_kind', message: 'no kind called widgets' }} />);
    expect(document.body.textContent).toContain('Not installed');
  });
});
