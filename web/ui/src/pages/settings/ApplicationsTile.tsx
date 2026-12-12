import type { ReactNode } from 'react';

import { Pill } from '../../components/Pill';
import { useAppsSwitch, useSetAppsSwitch } from '../apps/data';
import { ExtraGlyph, ExtraSwitch, WriteFailure } from './extraParts';
import { useSettingsCluster } from './data';

/**
 * Settings › General's Applications tile: the Applications page's switch on
 * the cluster Settings is about, drawn like an extension's card - a glyph, a
 * name, the cluster, an On/Off badge and a switch. Off until it is turned on.
 *
 * The switch is disabled where the console keeps no choice (`writable`
 * false). Pressing it reads the switch and the cluster's menu again, so the
 * entry follows without a reload.
 */
export function ApplicationsTile(): ReactNode {
  const cluster = useSettingsCluster();
  if (cluster === undefined) return null;
  return <Tile key={cluster.name} cluster={cluster.name} label={cluster.label} />;
}

function Tile({ cluster, label }: { cluster: string; label: string }): ReactNode {
  const setting = useAppsSwitch(cluster);
  const toggle = useSetAppsSwitch(cluster);
  const current = setting.data;
  if (current === undefined) return null;
  const on = current.enabled;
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
        <ExtraSwitch
          on={on}
          label="Applications"
          disabled={!current.writable}
          pending={toggle.isPending}
          onToggle={() => {
            toggle.mutate(!on);
          }}
        />
      </div>
      {toggle.isError ? <WriteFailure error={toggle.error} /> : null}
    </section>
  );
}
