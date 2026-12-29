import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { ReactNode } from 'react';

import { DetailTip } from '../../components/DetailTip';
import { Icon } from '../../components/Icon';
import { Pill } from '../../components/Pill';
import { externalHref } from '../../externalHref';
import { focusRing } from '../../focus';
import { mcpSettingsKey, saveMCPEnabled, type Settings } from './data';
import { ExtraSwitch, WriteFailure } from './extraParts';
import { SettingLine } from './SettingLine';

/**
 * The release a `--version` line names (`kubetower 0.6.0 (…)`), whose tag holds
 * the guide that matches this console; none for a development build.
 */
export function releaseOf(version: string | undefined): string | undefined {
  return /^kubetower (\d+\.\d+\.\d+(?:-[0-9A-Za-z.]+)?)(?:\s|$)/.exec(version ?? '')?.[1];
}

/**
 * The `kubetower mcp` switch, off by default. Drawn only where the console says
 * it exists (`ToolsCard`): under the server profile, and on a desktop reached
 * beyond loopback, there is no handoff for it to sign in through.
 */
export function McpLine({ on, info }: { on: boolean; info: Settings['info'] }): ReactNode {
  const repository = externalHref(info.repositoryUrl);
  const cache = useQueryClient();
  const toggle = useMutation({
    mutationFn: saveMCPEnabled,
    onSuccess: (next) => {
      cache.setQueryData(mcpSettingsKey, next);
    },
    onSettled: () => cache.invalidateQueries({ queryKey: mcpSettingsKey }),
  });
  return (
    <SettingLine
      name="MCP server"
      badge={
        <>
          <DetailTip text="Writes, terminals and revealed values are refused. Custom extras it proposes wait for your review">
            <Pill neutral="muted">read-only</Pill>
          </DetailTip>
          <span className="contents max-sm:hidden">
            <DetailTip text="Custom extras it proposes are installed only after your review">
              <Pill neutral="muted">proposals</Pill>
            </DetailTip>
          </span>
        </>
      }
      below={toggle.isError ? <WriteFailure error={toggle.error} /> : null}
      data-settings="mcp"
      data-on={on ? 'true' : 'false'}
    >
      {repository === undefined ? null : (
        <a
          href={`${repository.replace(/\/+$/, '')}/blob/${releaseOf(info.version) ?? 'main'}/docs/MCP.md`}
          target="_blank"
          rel="noopener noreferrer"
          className={`inline-flex items-center gap-1 text-accent hover:underline pointer-coarse:min-h-11 ${focusRing}`}
          data-mcp-guide=""
        >
          Guide
          <Icon name="external" />
        </a>
      )}
      <ExtraSwitch
        finger
        on={on}
        label="MCP server"
        disabled={false}
        pending={toggle.isPending}
        onToggle={() => {
          toggle.mutate(!on);
        }}
      />
    </SettingLine>
  );
}
