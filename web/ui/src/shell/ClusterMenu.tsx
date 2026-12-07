import { useQueryClient } from '@tanstack/react-query';
import { useLayoutEffect, useRef, useState, type ReactNode } from 'react';

import { queryKeys, setClusterConnection, setRailHide, type Cluster } from '../api';
import { btnDanger, btnSecondary } from '../components/buttons';
import { Dialog, dialogFoot } from '../components/Dialog';
import { KeyLayer } from '../keyboard/layers';
import { MenuPanel, OverflowMenuItem, OverflowMenuSeparator } from '../components/OverflowMenu';
import { announce } from './announce';
import { connectionActs, stateSentence } from './clusterState';

/** What the rail's menu asks of a cluster's connection. */
export type ConnectionAct = 'disconnect' | 'connect' | 'reconnect';

export interface ClusterMenuProps {
  cluster: Cluster;
  /** Where it was opened: the pointer, or the tile's corner from the keyboard. */
  at: { x: number; y: number };
  /** The tile, which takes the focus back when the menu closes. */
  from: HTMLElement;
  /** The connection acts are offered (the local profile). */
  connects: boolean;
  /** The preference writes are offered (Change, Remove). */
  keeps: boolean;
  /** Opens the nameplate editor on this tile. */
  onEdit: () => void;
  onAct: (act: ConnectionAct) => void;
  onRemove: () => void;
  onClose: () => void;
  /** An act on this cluster is running: the acts are drawn, not offered. */
  busy?: boolean;
}

const ACT_LABEL: Readonly<Record<ConnectionAct, string>> = {
  disconnect: 'Disconnect',
  connect: 'Connect',
  reconnect: 'Reconnect',
};

const ACT_TITLE: Readonly<Record<ConnectionAct, string>> = {
  disconnect: 'Close every connection to this cluster; nothing reconnects on its own',
  connect: 'Open a fresh connection, with the kubeconfig read again',
  reconnect: 'Disconnect, then connect from scratch',
};

/**
 * A rail tile's menu: a right-click, a long press, the menu key or Shift+F10
 * on the tile.
 *
 * What it holds depends on what this console offers. **The connection acts**
 * (Disconnect, Connect, Reconnect) are the local profile's: under the server
 * profile they would cut every person's connection, and the routes do not
 * exist there. **Change and Remove** are preference writes, offered where the
 * server keeps preferences. Of the connection acts, only those that would
 * change something are drawn (`connectionActs`).
 *
 * **Remove** hides the tile and marks it removed, in one preference write
 * (`/api/preferences/rail/hide` with `removed`), and on the local profile
 * disconnects the cluster. The mark is what a Hide lacks: the next start leaves
 * a marked cluster disconnected. Arrange's Reveal clears the hide and the mark
 * together; a Connect or a Reconnect clears the mark alone, unless a Remove
 * landed after that act began. The kubeconfig is never touched. It asks first,
 * in the page.
 *
 * The menu is `MenuPanel`, drawn at the point it was opened from, so its keys,
 * scrim and Escape are the list row menu's.
 */
export function ClusterMenu({
  cluster,
  at,
  from,
  connects,
  keeps,
  onEdit,
  onAct,
  onRemove,
  onClose,
  busy = false,
}: ClusterMenuProps): ReactNode {
  const panel = useRef<HTMLDivElement>(null);
  const [place, setPlace] = useState({ left: at.x, top: at.y });
  useLayoutEffect(() => {
    const box = panel.current?.getBoundingClientRect();
    if (box === undefined) return;
    const room = 8;
    const fit = (point: number, size: number, window: number): number => {
      const flipped = point + size + room > window ? point - size : point;
      return Math.min(Math.max(room, flipped), Math.max(room, window - size - room));
    };
    const left = fit(at.x, box.width, window.innerWidth);
    const top = fit(at.y, box.height, window.innerHeight);
    setPlace((was) => (was.left === left && was.top === top ? was : { left, top }));
  }, [at.x, at.y]);

  const close = (): void => {
    onClose();
    from.focus();
  };
  const offered = connects ? connectionActs(cluster) : [];

  return (
    <MenuPanel
      label={`${cluster.label} menu`}
      close={close}
      onDismiss={onClose}
      panelRef={panel}
      style={{ left: place.left, top: place.top }}
      className="fixed max-w-72"
    >
      <p className="truncate px-1.5 py-1 text-2xs text-muted" title={cluster.name}>
        {cluster.label}
      </p>
      {offered.map((act) => (
        <OverflowMenuItem
          key={act}
          label={ACT_LABEL[act]}
          title={ACT_TITLE[act]}
          disabled={busy}
          onSelect={() => {
            onAct(act);
          }}
        />
      ))}
      {keeps ? (
        <>
          {offered.length > 0 ? <OverflowMenuSeparator /> : null}
          <OverflowMenuItem label="Change color and icon" onSelect={onEdit} />
          <OverflowMenuItem
            label="Remove"
            title="Take it off the rail; Arrange brings it back. The kubeconfig is not changed"
            destructive
            disabled={busy}
            onSelect={onRemove}
          />
        </>
      ) : null}
    </MenuPanel>
  );
}

/**
 * The connection acts and Remove: each answers the cluster's entry, and the
 * list, the menu and the overview are read again once it has. Acts on two
 * clusters run side by side; a second act on a cluster whose act is running is
 * not sent. An answer that is not `ok` is a failure, said as one.
 */
export function useClusterActs(connects: boolean): {
  act: (cluster: Cluster, act: ConnectionAct) => void;
  remove: (cluster: Cluster) => Promise<void>;
  busy: ReadonlySet<string>;
} {
  const client = useQueryClient();
  const [busy, setBusy] = useState<ReadonlySet<string>>(new Set());
  const running = useRef(new Set<string>());
  const refresh = (name: string): Promise<unknown> =>
    Promise.all([
      client.invalidateQueries({ queryKey: queryKeys.clusters }),
      client.invalidateQueries({ queryKey: queryKeys.nav(name) }),
      client.invalidateQueries({ queryKey: ['overview', name] }),
    ]);
  const mark = (name: string, on: boolean): void => {
    if (on) running.current.add(name);
    else running.current.delete(name);
    setBusy(new Set(running.current));
  };
  return {
    act: (cluster, act) => {
      if (running.current.has(cluster.name)) return;
      mark(cluster.name, true);
      void connection(cluster.name, act)
        .then(
          (entry) => {
            announce(
              act === 'disconnect'
                ? `${cluster.label} disconnected.`
                : entry.state === 'ok'
                  ? `${cluster.label} connected.`
                  : `${cluster.label} ${stateSentence(entry)}.`,
            );
          },
          (error: unknown) => {
            announce(`${cluster.label}: ${error instanceof Error ? error.message : String(error)}`);
          },
        )
        .finally(() => {
          mark(cluster.name, false);
          void refresh(cluster.name);
        });
    },
    remove: async (cluster) => {
      // Removed, not only hidden: it stays disconnected across a restart.
      await setRailHide(cluster.name, true);
      // The hide is stored: the rail is read again whatever the disconnect
      // answers, or the tile stays drawn while the server holds it hidden.
      let refused: unknown;
      if (connects) {
        try {
          await connection(cluster.name, 'disconnect');
        } catch (error: unknown) {
          refused = error;
        }
      }
      await Promise.all([client.invalidateQueries({ queryKey: queryKeys.preferences }), refresh(cluster.name)]);
      if (refused !== undefined) {
        throw new HiddenNotDisconnected(refused instanceof Error ? refused.message : String(refused));
      }
      announce(`${cluster.label} removed from the rail.`);
    },
    busy,
  };
}

/** Remove's half failure: the tile is hidden, the disconnect was refused. */
class HiddenNotDisconnected extends Error {
  constructor(reason: string) {
    super(`Hidden, not disconnected: ${reason}`);
  }
}

/** One act, its answer's entry; a failure envelope is thrown with its reason. */
async function connection(name: string, act: ConnectionAct): Promise<Cluster> {
  const answer = await setClusterConnection(name, act);
  if (answer.state !== 'ok') throw new Error(answer.reason.message);
  return answer.data;
}

/** Remove's question, in the page: the cluster's name, and the two answers. */
export function RemoveCluster({
  cluster,
  onRemove,
  onClose,
}: {
  cluster: Cluster;
  onRemove: () => Promise<void>;
  onClose: () => void;
}): ReactNode {
  const [failed, setFailed] = useState<string | undefined>(undefined);
  const [removing, setRemoving] = useState(false);
  // The tile is already hidden: Remove has nothing left to do, only Close.
  const [hidden, setHidden] = useState(false);
  // Turning to the hidden state unmounts Remove, which held the focus: left
  // alone, the focus would drop to <body> and Close would need a Tab to reach.
  // Close is the one control left, so it takes the focus in the same frame,
  // before a keystroke can land on the page behind the dialog.
  const close = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    if (hidden) close.current?.focus();
  }, [hidden]);
  // Remove is disabled while its request runs, and a browser drops the focus
  // of a control that turns disabled. When the hide is refused and Remove is
  // offered again, it takes the focus back, so a second Enter tries again.
  const remove = useRef<HTMLButtonElement>(null);
  const [refused, setRefused] = useState(0);
  useLayoutEffect(() => {
    if (refused > 0) remove.current?.focus();
  }, [refused]);
  return (
    // On the dialog layer: it is raised from the rail, over the page, and the
    // menu that asked for it has already closed.
    <Dialog
      title={`Remove ${cluster.label}?`}
      onClose={onClose}
      layer={KeyLayer.Dialog}
      tone="danger"
      showClose={false}
    >
      {failed === undefined ? null : (
        <p role="status" className="text-xs text-bad">
          {failed}
        </p>
      )}
      <div className={`flex justify-end gap-2 ${dialogFoot}`}>
        <button ref={close} type="button" className={btnSecondary} onClick={onClose}>
          {hidden ? 'Close' : 'Cancel'}
        </button>
        {hidden ? null : (
          <button
            ref={remove}
            type="button"
            className={btnDanger}
            disabled={removing}
            aria-busy={removing}
            title="The kubeconfig is not changed; Arrange brings it back"
            onClick={() => {
              setRemoving(true);
              setFailed(undefined);
              onRemove().then(onClose, (error: unknown) => {
                setRemoving(false);
                setHidden(error instanceof HiddenNotDisconnected);
                if (!(error instanceof HiddenNotDisconnected)) setRefused((n) => n + 1);
                setFailed(error instanceof Error ? error.message : String(error));
              });
            }}
          >
            Remove
          </button>
        )}
      </div>
    </Dialog>
  );
}
