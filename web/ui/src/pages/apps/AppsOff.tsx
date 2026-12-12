import type { ReactNode } from 'react';

/** Applications off on this cluster (`useAppsSwitch`): the heading and one
 *  line, the list's and each application's page alike. */
export function AppsOff(): ReactNode {
  return (
    <div className="flex h-full min-h-0 flex-col">
      <header className="flex flex-wrap items-center gap-3 border-b border-line px-3 py-2">
        <h1 className="text-lg font-medium">Applications</h1>
      </header>
      <p data-apps-off="" className="p-3 text-sm text-muted">
        Not enabled
      </p>
    </div>
  );
}
