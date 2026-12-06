import type { ReactNode } from 'react';
import { Outlet, useLocation } from 'react-router';

import { useExtensions } from '../api';
import { useShellIfPresent } from '../shell/ShellContext';
import { Pending, StateNotice } from '../state/StateNotice';

/**
 * The cluster scope's pages, except an extension's page on a cluster where it
 * cannot run: there the listing's `unavailable` is drawn instead, in the
 * state it is - `absent` where what it requires is not served, `forbidden`
 * where the person may not use it - and never as the error its routes would
 * answer. The page waits for the listing, so it never draws first and is
 * replaced; a listing that fails lets the page answer for itself. The
 * server's gate is the control, this is the courtesy.
 */
export function ExtensionGate({ cluster }: { cluster: string }): ReactNode {
  const { pathname } = useLocation();
  const extensions = useShellIfPresent()?.extensions;
  const key = extensionKeyOf(pathname);
  const known = key !== undefined && extensions?.some((one) => one.key === key) === true;
  const listing = useExtensions(cluster, known);
  if (!known) return <Outlet />;
  if (listing.isPending && listing.fetchStatus !== 'idle') return <Pending what="this extension" />;
  if (listing.data?.state !== 'ok') return <Outlet />;
  const why = listing.data.items.find((item) => item.key === key)?.unavailable;
  if (why === undefined) return <Outlet />;
  const row = listing.data.items.find((item) => item.key === key);
  return (
    <div data-extension-unavailable={why.code}>
      <StateNotice
        state={why.code === 'not_served' ? 'absent' : 'forbidden'}
        title={`${row?.label ?? key} is unavailable on this cluster`}
        reason={{ code: why.code === 'not_served' ? 'not_installed' : why.code === 'permission' ? 'verb_denied' : 'access_unreviewable', message: why.reason }}
      />
    </div>
  );
}

/** The extension key an address under `/c/<cluster>/x/<key>` names, or none. */
export function extensionKeyOf(pathname: string): string | undefined {
  const match = /^\/c\/[^/]+\/x\/([^/]+)/.exec(pathname);
  return match?.[1];
}
