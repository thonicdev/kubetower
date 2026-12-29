import type { ReactNode } from 'react';

import { useCapabilities, useKeepsPreferences, useSettingsNotKept } from '../../api';
import { DetailTip } from '../../components/DetailTip';
import { Pill } from '../../components/Pill';
import { ArchiveCard } from './ArchiveCard';
import { ColumnsCard } from './ColumnsCard';
import type { Settings } from './data';
import { ToolsCard } from './ToolsCard';

/**
 * General: the archive, the tools and the columns.
 *
 * **A switch acts at once; what is typed or picked has a Save, drawn only once
 * it has changed.** Each card holds that rule for its own settings.
 */
export function GeneralTab({ settings, cluster }: { settings: Settings; cluster?: string | undefined }): ReactNode {
  const notKept = useSettingsNotKept();
  const mode = useCapabilities().data?.mode;
  const keeps = notKept === null;
  // Only where the console keeps preferences: in a browser's own column memory
  // there is no shared layout to review, reset or move (#283).
  const columns = useKeepsPreferences() ? <ColumnsCard cluster={cluster} /> : null;
  // **No archive at all where the state directory does not survive a restart**,
  // as the deployment says - not the "this build has no archive" notice, which
  // is a different fact, and not a form: seven days of retention on a disk
  // wiped at the next start is a control that lies. The Empty control goes
  // with it, whatever the archive envelope says: its address is not
  // registered there. Strictly `false`, so a server that predates the member
  // draws what it always drew. Checked first: it is the broader fact, and
  // what the chart deploys with several replicas.
  if (settings.info.statePersistent === false) {
    return (
      <div className="grid grid-cols-1 items-start gap-4 xl:grid-cols-2">
        <NothingKept />
        <Stack>
          {keeps ? <ToolsCard settings={settings} mcp={false} /> : null}
          {columns}
        </Stack>
      </div>
    );
  }
  // **Where several replicas share one address, none of these writes exists**:
  // the archive's settings, the node-shell image and the clear are files in one
  // pod's state directory, so `PUT /api/settings`, `PUT /api/settings/nodeshell`
  // and `POST /api/settings/clear` are not registered, and
  // `Capabilities.replicated` is the member the contract says so in - not
  // `preferences`, which the server profile also turns off on one replica. A form
  // that posted to one would answer 404 with nothing saying why - so the forms
  // are absent and one sentence says why, and what is only read stays.
  if (!keeps) {
    return (
      <div className="grid grid-cols-1 items-start gap-4 xl:grid-cols-2">
        <section data-settings="not-kept" className="rounded-lg border border-line bg-panel p-3 text-sm xl:col-span-2">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-base font-medium">Settings are not kept here</h2>
            {notKept === 'shared' ? (
              <DetailTip text="Shared by everybody who signs in: the deployment sets the archive">
                <Pill>shared console</Pill>
              </DetailTip>
            ) : (
              <DetailTip text="Each setting is a file in one replica: the deployment sets them">
                <Pill>replicated</Pill>
              </DetailTip>
            )}
            <DetailTip text="Set by the deployment">
              <Pill>read-only</Pill>
            </DetailTip>
          </div>
        </section>
        <ArchiveCard settings={settings} keeps={false} />
        {columns}
      </div>
    );
  }
  return (
    <div className="grid grid-cols-1 items-start gap-4 xl:grid-cols-2">
      <ArchiveCard settings={settings} keeps />
      <Stack>
        <ToolsCard settings={settings} mcp={mode !== 'shared'} />
        {columns}
      </Stack>
    </div>
  );
}

/** The cards of the second column, one under the other. */
function Stack({ children }: { children: ReactNode }): ReactNode {
  return <div className="flex min-w-0 flex-col gap-4">{children}</div>;
}

/**
 * What this tab says when there is nothing it could keep.
 *
 * One sentence rather than an empty tab: under the server profile the node-shell
 * section is absent too, and a tab with nothing on it reads as a page that
 * failed to load - an empty answer drawn as a failed one. It names no archive
 * and draws no control: the absence is the point.
 */
function NothingKept(): ReactNode {
  return (
    <section
      data-state-persistent="false"
      className="rounded-lg border border-line bg-panel-2 p-3 text-sm"
    >
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="text-base font-medium text-muted">Nothing here is kept</h2>
        <DetailTip text="The state directory does not survive a restart">
          <Pill>not persistent</Pill>
        </DetailTip>
      </div>
    </section>
  );
}
