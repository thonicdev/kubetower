// @vitest-environment jsdom
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';

import { ApiError } from '../api';
import { WriteRefused } from './WriteRefused';

afterEach(cleanup);

const SAID = 'pods "web-0" is forbidden: exceeded quota: team, requested: pods=1, used: pods=10, limited: pods=10';
const refusal = (code: string, status = 403): ApiError => new ApiError(status, SAID, { title: 'Refused', status, code, detail: SAID });

describe('a write that was not made', () => {
  it.each([
    ['quota_exceeded', 'Quota'],
    ['admission_denied', 'Policy'],
    ['pod_security', 'Pod Security'],
    ['disruption_budget', 'Disruption budget'],
    ['rbac_denied', 'Missing right'],
    ['rbac_not_in_profile', 'Not in this profile'],
    ['write_refused', 'Refused'],
    ['not_found', 'Refused'],
    ['conflict', 'Refused'],
  ])('says who refused it: %s is %s, in orange', (code, word) => {
    render(<WriteRefused error={refusal(code)} />);
    const badge = screen.getByText(word);
    expect(badge.closest('[data-tone]')?.getAttribute('data-tone')).toBe('warn');
    // The cluster's own sentence, whole, and not in the color of a failure.
    expect(screen.getByText(SAID).className).toContain('text-muted');
    expect(screen.getByRole('alert').textContent).toBe(`${word}${SAID}`);
  });

  it('draws a cluster that failed in red: nobody said no', () => {
    render(<WriteRefused error={refusal('cluster_error', 502)} />);
    expect(screen.getByText('Cluster error').closest('[data-tone]')?.getAttribute('data-tone')).toBe('bad');
  });

  it('draws any other failure as its message alone, with no word', () => {
    for (const error of [refusal('plan_expired', 410), refusal('constructor'), new Error(SAID), SAID]) {
      const { container } = render(<WriteRefused error={error} />);
      expect(container.querySelector('[data-pill], [data-tone]')).toBeNull();
      expect(screen.getByRole('alert').textContent).toBe(SAID);
      expect(screen.getByRole('alert').className).toContain('text-bad');
      cleanup();
    }
  });
});
