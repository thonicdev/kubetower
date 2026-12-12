import type { ReactNode } from 'react';

import { Pill } from '../../components/Pill';
import { type AppsSetting, useAppsSwitch, useSetAppsSwitch } from '../apps/data';
import { ExtraGlyph, ExtraSwitch, WriteFailure, failure } from './extraParts';
import { useSettingsCluster } from './data';

/**
 * Settings › General's Applications tile: the Applications page's switch on
 * the cluster Settings is about, drawn like an extension's card - a glyph, a
 * name, the cluster, an On/Off badge and a switch. Off until it is turned on.
 *
 * The switch is disabled where the person asking may not press it
 * (`writable` false), with why on hover. A read that failed draws the tile
 * with one line and the reason on hover, never nothing. Pressing it reads the
 * switch and the cluster's menu again, so the entry follows without a reload.
 */
export function ApplicationsTile(): ReactNode {
  const cluster = useSettingsCluster();
  if (cluster === undefined) return null;
  return <Tile key={cluster.name} cluster={cluster.name} label={cluster.label} />;
}

/** Why the switch cannot be pressed, on hover, one phrase per `locked`. */
const LOCKED: Record<NonNullable<AppsSetting['locked']>, string> = {
  replicas: 'Several replicas',
  ephemeral: 'No state volume',
  forbidden: 'No permission',
};

function Tile({ cluster, label }: { cluster: string; label: string }): ReactNode {
  const setting = useAppsSwitch(cluster);
  const toggle = useSetAppsSwitch(cluster);
  const current = setting.data;
  if (current === undefined) {
    if (!setting.isError) return null;
    return (
      <section
        data-settings="applications"
        data-applications-cluster={cluster}
        className="flex min-w-0 flex-col gap-2.5 rounded-lg border border-line bg-panel p-3"
      >
        <div className="flex items-start gap-3">
          <ExtraGlyph name="layers" on={false} />
          <div className="min-w-0 flex-1">
            <h2 className="truncate text-sm font-medium text-fg">Applications</h2>
            <span className="block truncate text-xs text-muted" title={cluster}>
              {label}
            </span>
          </div>
        </div>
        <p role="alert" className="text-xs text-bad" data-applications-failure="" title={failure(setting.error)}>
          Could not read
        </p>
      </section>
    );
  }
  const on = current.enabled;
  const locked = current.writable ? undefined : current.locked === undefined ? 'Locked' : LOCKED[current.locked];
  return (
    <section
      data-settings="applications"
      data-applications-cluster={cluster}
      data-on={on ? 'true' : 'false'}
      className={`flex min-w-0 flex-col gap-2.5 rounded-lg border p-3 ${on ? 'border-ok/40 bg-panel' : 'border-line bg-panel'}`}
    >
      <div className="flex items-start gap-3">
        <ExtraGlyph name="layers" on={on} />
        <div className="min-w-0 flex-1">
          <h2 className="truncate text-sm font-medium text-fg">Applications</h2>
          <span className="block truncate text-xs text-muted" title={cluster}>
            {label}
          </span>
          <div className="mt-2 flex min-w-0 flex-wrap items-center gap-1">
            <span data-applications-state={on ? 'on' : 'off'}>
              {on ? <Pill tone="ok">On</Pill> : <Pill neutral="muted">Off</Pill>}
            </span>
          </div>
        </div>
        <span className="inline-flex shrink-0" data-applications-locked={current.locked} title={locked}>
          <ExtraSwitch
            on={on}
            label="Applications"
            disabled={!current.writable}
            pending={toggle.isPending}
            onToggle={() => {
              toggle.mutate(!on);
            }}
          />
        </span>
      </div>
      {toggle.isError ? <WriteFailure error={toggle.error} /> : null}
    </section>
  );
}
