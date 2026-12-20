import type { ReactNode } from 'react';

import { Pill } from '../../components/Pill';
import type { AppsSetting } from './data';

/** Why Applications cannot be switched on here, one badge per `locked`. */
export const APPS_LOCKED: Record<NonNullable<AppsSetting['locked']>, string> = {
  replicas: 'Several replicas',
  ephemeral: 'No state volume',
  forbidden: 'No permission',
};

/** Applications off on this cluster (`useAppsSwitch`): the heading and one
 *  badge, the list's and each application's page alike - why it cannot be
 *  turned on where the person may not, "Not enabled" otherwise. */
export function AppsOff({ setting }: { setting?: AppsSetting | undefined }): ReactNode {
  const locked = setting?.writable === false && setting.locked !== undefined ? setting.locked : undefined;
  return (
    <div className="flex h-full min-h-0 flex-col">
      <header className="flex flex-wrap items-center gap-3 border-b border-line px-3 py-2">
        <h1 className="text-lg font-medium">Applications</h1>
      </header>
      <p data-apps-off={locked ?? ''} className="p-3 text-sm text-muted">
        {locked === undefined ? 'Not enabled' : <Pill tone="warn">{APPS_LOCKED[locked]}</Pill>}
      </p>
    </div>
  );
}
