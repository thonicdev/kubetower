import { useState, type ReactNode } from 'react';
import { useLocation, useNavigate, type LinkProps } from 'react-router';

import { BackArrow } from './PageHeader';

/**
 * The way back of a page that shows one thing out of a list: the step back in
 * this tab when the page was opened from the console, so the list comes back
 * with its filter, and a link to `fallback` when the page was the tab's first.
 *
 * Decided once, on arrival. The page's own moves replace the address, and a
 * replace gets a fresh key: read on every render, a page opened from a pasted
 * link would turn its arrow into a Back out of the console after one click.
 *
 * From the entry's position where there is one: a redirect that replaces before
 * the page mounts, as signing in does, also arrives with a fresh key and nothing
 * of the console behind it. A memory router has no position, and the key decides
 * there.
 *
 * What the page itself pushed since is stepped over: Back leaves the page, and
 * does not walk through its tabs.
 */
export function WayBack({ fallback }: { fallback: LinkProps['to'] }): ReactNode {
  const navigate = useNavigate();
  const { key } = useLocation();
  const [arrival] = useState(() => ({ position: position(), first: key === 'default' }));
  const behind = arrival.position === undefined ? !arrival.first : arrival.position > 0;
  if (!behind) return <BackArrow to={fallback} data-back="" />;
  const leave = (): void => {
    const now = position();
    const pushed = arrival.position === undefined || now === undefined ? 0 : Math.max(0, now - arrival.position);
    void navigate(-1 - pushed);
  };
  return <BackArrow onClick={leave} data-back="" />;
}

/** The entry's place in this tab's history, which the browser router keeps. */
function position(): number | undefined {
  const idx: unknown = (window.history.state as { idx?: unknown } | null)?.idx;
  return typeof idx === 'number' ? idx : undefined;
}
