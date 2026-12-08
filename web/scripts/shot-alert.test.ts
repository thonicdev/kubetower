/// <reference lib="dom" />
import { describe, expect, it } from 'vitest';

import { drawnWrong } from '../measure/shot-alert.mjs';

/** A page's markup, detached: the check reads it as it reads the document. */
function page(html: string): HTMLElement {
  return new DOMParser().parseFromString(html, 'text/html').body;
}

const EXPECTED = '[data-sql-error="statement_failed"]';

describe('what a shot refuses on its page', () => {
  let root: HTMLElement;

  it('lets the expected alert through, and nothing else', () => {
    root = page('<div role="alert" data-sql-error="statement_failed">column "totl" does not exist</div>');
    expect(drawnWrong(EXPECTED, root)).toBeUndefined();
    expect(drawnWrong(null, root)).toBe('a failure is drawn: column "totl" does not exist');
  });

  it('fails on one alert more than the expected one, even inside it', () => {
    root = page('<div role="alert" data-sql-error="statement_failed">refused<p role="alert">The request failed (500)</p></div>');
    expect(drawnWrong(EXPECTED, root)).toBe('a failure is drawn: The request failed (500)');
  });

  it('fails on the expected error drawn with another code', () => {
    root = page('<div role="alert" data-sql-error="internal">The request failed (500)</div>');
    expect(drawnWrong(EXPECTED, root)).toBe('a failure is drawn: The request failed (500)');
  });

  it('fails when the expected alert is missing, or drawn without role="alert"', () => {
    root = page('<table><tr><td>paid</td></tr></table>');
    expect(drawnWrong(EXPECTED, root)).toBe(`the expected alert ${EXPECTED} is not drawn`);
    root = page('<div data-sql-error="statement_failed">column "totl" does not exist</div>');
    expect(drawnWrong(EXPECTED, root)).toBe(`the expected alert ${EXPECTED} is not drawn`);
  });

  it('fails on a route the fixture does not answer', () => {
    root = page('<p>no fixture for /x/kind/cnpg/clusters</p>');
    expect(drawnWrong(null, root)).toBe('no fixture for /x/kind/cnpg/clusters');
  });
});
