import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { ReactNode } from 'react';

import { Icon } from '../../components/Icon';
import { Pill } from '../../components/Pill';
import { externalHref } from '../../externalHref';
import { focusRing } from '../../focus';
import { ExtraGlyph, ExtraSwitch, WriteFailure } from './extraParts';
import { mcpSettingsKey, saveMCPEnabled, useMCPSettings, useSettings } from './data';

/**
 * Settings › General's `kubetower mcp` tile, drawn like an extension's card:
 * a glyph, a name, an On/Off badge and a switch. Off by default.
 *
 * Drawn only where the console says the switch exists (`available`): the
 * loopback desktop. Under the server profile, and on a desktop reached beyond
 * loopback, there is no handoff for `kubetower mcp` to sign in through, so
 * nothing is drawn.
 */
export function McpTile(): ReactNode {
  const settings = useMCPSettings();
  const repository = externalHref(useSettings().data?.info.repositoryUrl);
  const cache = useQueryClient();
  const toggle = useMutation({
    mutationFn: saveMCPEnabled,
    onSuccess: (next) => {
      cache.setQueryData(mcpSettingsKey, next);
    },
    onSettled: () => cache.invalidateQueries({ queryKey: mcpSettingsKey }),
  });
  const current = settings.data;
  if (current?.available !== true) return null;
  const on = current.enabled;
  return (
    <section
      data-settings="mcp"
      data-on={on ? 'true' : 'false'}
      className={`flex min-w-0 flex-col gap-2.5 rounded-lg border p-3 ${on ? 'border-ok/40 bg-panel' : 'border-line bg-panel'}`}
    >
      <div className="flex items-start gap-3">
        <ExtraGlyph name="network" on={on} />
        <div className="min-w-0 flex-1">
          <h2 className="truncate text-sm font-medium text-fg">MCP server</h2>
          <code className="block truncate font-mono text-xs text-muted">kubetower mcp</code>
          <div className="mt-2 flex min-w-0 flex-wrap items-center gap-1">
            <span data-mcp-state={on ? 'on' : 'off'}>
              {on ? <Pill tone="ok">On</Pill> : <Pill neutral="muted">Off</Pill>}
            </span>
            <Pill neutral="muted" title="Writes, terminals and revealed values are refused">
              read-only
            </Pill>
            {repository === undefined ? null : (
              <a
                href={`${repository.replace(/\/+$/, '')}/blob/main/docs/MCP.md`}
                target="_blank"
                rel="noopener noreferrer"
                className={`inline-flex items-center gap-1 text-xs text-accent underline underline-offset-2 ${focusRing}`}
                data-mcp-guide=""
              >
                Guide
                <Icon name="external" />
              </a>
            )}
          </div>
        </div>
        <ExtraSwitch
          on={on}
          label="MCP server"
          disabled={false}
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
