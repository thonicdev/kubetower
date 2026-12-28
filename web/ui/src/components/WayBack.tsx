import { useState, type ReactNode } from 'react';
import { useLocation, useNavigate, type LinkProps, type Location } from 'react-router';

import { BackArrow } from './PageHeader';

/**
 * The way back of a page that shows one thing out of a list: the step back in
 * this tab when the page was opened from the console, so the list comes back
 * with its filter, and a link to `fallback` when the page was the tab's first.
 *
 * Decided once per entry shown, on arrival. The page's own moves replace the
 * address, and a replace gets a fresh key: read on every render, a page opened
 * from a pasted link would turn its arrow into a Back out of the console after
 * one click.
 *
 * From the entry's position where there is one: a redirect that replaces before
 * the page mounts, as signing in does, also arrives with a fresh key and nothing
 * of the console behind it. A memory router has no position, and the key decides
 * there.
 *
 * What the page itself pushed since is stepped over: Back leaves the page, and
 * does not walk through its tabs. Another entry of the same page is another
 * path, and Back from it gives the entry before: the router keeps the component
 * between the two, so each arrival is kept here. A page that names its entry
 * elsewhere than in the path gives this a `key`.
 *
 * All of it is forgotten when the page is left or read again. One that pushes its
 * own moves gives each `keepArrival`, so that coming back to it still knows where
 * it was opened from.
 */
export function WayBack({ fallback }: { fallback: LinkProps['to'] }): ReactNode {
  const navigate = useNavigate();
  const { key, pathname, state } = useLocation();
  const [seen, setSeen] = useState(() => ({ key, arrivals: arrived([], pathname, key, state) }));
  // Once per move: between two, the tab's position may already be the next one's.
  if (seen.key !== key) setSeen({ key, arrivals: arrived(seen.arrivals, pathname, key, state) });
  const arrival = seen.arrivals[0];
  const behind = arrival.position === undefined ? !arrival.first : arrival.position > 0;
  if (!behind) return <BackArrow to={fallback} data-back="" />;
  const leave = (): void => {
    const now = position();
    const pushed = arrival.position === undefined || now === undefined ? 0 : Math.max(0, now - arrival.position);
    void navigate(-1 - pushed);
  };
  return <BackArrow onClick={leave} data-back="" />;
}

interface Arrival {
  readonly path: string;
  readonly position: number | undefined;
  readonly first: boolean;
}

/** The arrivals still behind this one, the entry on screen first. */
function arrived(before: readonly Arrival[], path: string, key: string, state: unknown): readonly [Arrival, ...Arrival[]] {
  const now = position();
  const [last, ...rest] = before.filter((one) => now === undefined || one.position === undefined || one.position <= now);
  if (last?.path === path) return [last, ...rest];
  return [{ path, position: kept(state, path, now) ?? now, first: key === 'default' }, ...(last === undefined ? [] : [last, ...rest])];
}

const ARRIVAL = 'kubetower.arrival';

/** The state of an entry a page pushes over its own: what the one on screen holds,
 *  and where in the tab's history the page was opened. */
export function keepArrival({ pathname, state }: Pick<Location, 'pathname' | 'state'>): Readonly<Record<string, unknown>> {
  const now = position();
  const held = typeof state === 'object' && state !== null ? (state as Record<string, unknown>) : {};
  const at = kept(state, pathname, now) ?? now;
  return at === undefined ? held : { ...held, [ARRIVAL]: { path: pathname, position: at } };
}

/** The arrival an entry was given, where it is this page's and behind it. */
function kept(state: unknown, path: string, now: number | undefined): number | undefined {
  const one = (state as Record<string, unknown> | null | undefined)?.[ARRIVAL] as { path?: unknown; position?: unknown } | undefined;
  return one?.path === path && typeof one.position === 'number' && now !== undefined && one.position <= now ? one.position : undefined;
}

/** The entry's place in this tab's history, which the browser router keeps. */
function position(): number | undefined {
  const idx: unknown = (window.history.state as { idx?: unknown } | null)?.idx;
  return typeof idx === 'number' ? idx : undefined;
}
