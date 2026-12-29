import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { ReactNode } from 'react';

import { DetailTip } from '../../components/DetailTip';
import { ExternalLink } from '../../components/ExternalLink';
import { Pill } from '../../components/Pill';
import { externalHref } from '../../externalHref';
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
          <DetailTip text="Custom extras it proposes are installed only after your review">
            <Pill neutral="muted">proposals</Pill>
          </DetailTip>
        </>
      }
      below={toggle.isError ? <WriteFailure error={toggle.error} /> : null}
      data-settings="mcp"
      data-on={on ? 'true' : 'false'}
    >
      {repository === undefined ? null : (
        <ExternalLink
          href={`${repository.replace(/\/+$/, '')}/blob/${releaseOf(info.version) ?? 'main'}/docs/MCP.md`}
          className="inline-flex items-center pointer-coarse:min-h-11"
          data-mcp-guide=""
        >
          Guide
        </ExternalLink>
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
