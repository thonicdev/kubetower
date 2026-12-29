import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useId, useState, type ReactNode } from 'react';

import { btnPrimary } from '../../components/buttons';
import { smallTouch } from '../../components/smallTouch';
import { focusRingTight } from '../../focus';
import { Refused } from './ArchiveCard';
import { saveNodeShell, settingsKey, useMCPSettings, type Settings } from './data';
import { McpLine } from './McpLine';
import { CARD, CARD_TITLE, FIELD, FieldRoom, SettingLine } from './SettingLine';

/**
 * Settings › General's Tools: `kubetower mcp` and the node shell's image.
 *
 * Each is absent, not refusing, where this console has none: `mcp` is the
 * profile's word on the first, `available` the server's on both. With neither
 * there is no card.
 */
export function ToolsCard({ settings, mcp }: { settings: Settings; mcp: boolean }): ReactNode {
  const server = useMCPSettings(mcp).data;
  const serves = mcp && server?.available === true;
  const shell = settings.nodeShell.available === true;
  if (!serves && !shell) return null;
  return (
    <section data-settings="tools" className={CARD}>
      <h2 className={CARD_TITLE}>Tools</h2>
      {serves ? <McpLine on={server.enabled} info={settings.info} /> : null}
      {shell ? <NodeShellLine settings={settings} /> : null}
    </section>
  );
}

/** The image of a node shell's pod. Emptied, it goes back to the default,
 *  which the placeholder and the tip name. */
function NodeShellLine({ settings }: { settings: Settings }): ReactNode {
  const cache = useQueryClient();
  const field = useId();
  const shell = settings.nodeShell;
  const kept = shell.image ?? '';
  const [typed, setTyped] = useState<string | undefined>(undefined);
  const save = useMutation({
    mutationFn: (next: string) => saveNodeShell({ enabled: shell.enabled, image: next }),
    onSuccess: (next) => {
      cache.setQueryData(settingsKey, { ...settings, nodeShell: next });
      setTyped(undefined);
    },
  });
  const changed = typed !== undefined && typed.trim() !== kept;
  return (
    <SettingLine
      name="Node shell image"
      tip={`${shell.defaultImage === undefined ? '' : `Default ${shell.defaultImage}. `}It needs /bin/sh, and the node pulls it`}
      wide
      below={save.isError ? <Refused error={save.error} /> : null}
      data-setting="nodeShell"
    >
      <form
        className="flex w-full min-w-0 items-center justify-end gap-2"
        onSubmit={(event) => {
          event.preventDefault();
          if (changed && !save.isPending) save.mutate(typed.trim());
        }}
      >
        <FieldRoom label="Node shell image" field={field} className="max-sm:flex-1">
          <input
            id={field}
            name="image"
            value={typed ?? kept}
            onChange={(event) => {
              setTyped(event.target.value);
            }}
            placeholder={shell.defaultImage}
            autoComplete="off"
            spellCheck={false}
            className={`${FIELD} w-56 font-mono text-xs max-sm:w-full ${focusRingTight}`}
          />
        </FieldRoom>
        {changed ? (
          <button type="submit" disabled={save.isPending} className={`${btnPrimary} ${smallTouch}`}>
            {save.isPending ? 'Saving…' : 'Save'}
          </button>
        ) : (
          <span role="status" className={save.isSuccess ? 'text-xs text-muted' : 'sr-only'}>
            {save.isSuccess ? 'Saved' : ''}
          </span>
        )}
      </form>
    </SettingLine>
  );
}
