import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useId, useState, type ReactNode } from 'react';

import { btnPrimary, btnSecondary } from '../../components/buttons';
import { Dialog, dialogFoot } from '../../components/Dialog';
import { focusRingTight } from '../../focus';
import { KeyLayer } from '../../keyboard/layers';
import { Refused } from './ArchiveCard';
import { metricsSourceKey, saveMetricsSource, useMetricsSource } from './data';
import { SourceBadge } from './MetricsSource';
import { FIELD, SettingLine } from './SettingLine';

const PLACEHOLDER = 'namespace/service:port/path';

/**
 * One cluster of Settings › Clusters: its file, its server, and where its
 * charts read their history from, which is set here.
 *
 * Emptied, the source is found by discovery again. A refused one is said under
 * the field, and what was typed stays.
 */
export function ClusterWindow({
  name,
  file,
  server,
  asked,
  onClose,
}: {
  name: string;
  file?: string | undefined;
  server?: string | undefined;
  /** Whether this cluster can be asked for its metrics at all. */
  asked: boolean;
  onClose: () => void;
}): ReactNode {
  const cache = useQueryClient();
  const field = useId();
  const read = useMetricsSource(name, asked);
  const [typed, setTyped] = useState<string | undefined>(undefined);
  // A cluster that stops answering does not take the field from under what is
  // being typed.
  const current = asked || typed !== undefined ? read.data : undefined;
  const save = useMutation({
    mutationFn: (next: string) => saveMetricsSource(name, next),
    onSuccess: (next) => {
      cache.setQueryData(metricsSourceKey(name), next);
      setTyped(undefined);
      // Not written down: said, so the window stays.
      if (next.persisted !== false) onClose();
    },
  });
  const editable = current?.editable === true;
  const changed = current !== undefined && typed !== undefined && typed.trim() !== current.source;
  return (
    <Dialog title={name} onClose={onClose} layer={KeyLayer.Dialog}>
      <form
        data-cluster-window={name}
        onSubmit={(event) => {
          event.preventDefault();
          if (changed && !save.isPending) save.mutate(typed.trim());
        }}
      >
        {file === undefined ? null : (
          <SettingLine name="File" wide>
            <Mono>{file}</Mono>
          </SettingLine>
        )}
        {server === undefined ? null : (
          <SettingLine name="Server" wide>
            <Mono>{server}</Mono>
          </SettingLine>
        )}
        <SettingLine
          name="Metrics"
          badge={asked ? <SourceBadge source={current} failed={read.error} /> : null}
          wide={editable}
          below={
            save.isError ? (
              <Refused error={save.error} />
            ) : save.data?.persisted === false ? (
              <p role="status" className="pb-1 text-xs wrap-anywhere text-warn">
                {save.data.note ?? 'Not kept after a restart'}
              </p>
            ) : null
          }
        >
          {!asked && !editable ? (
            <span className="text-muted">—</span>
          ) : editable ? (
            // Drawn 32 px tall under a finger too: its label takes the press
            // 6 px above and below it, in room of its own.
            <span className="relative flex min-w-0 max-sm:w-full pointer-coarse:my-1.5">
              <label htmlFor={field} className="absolute inset-0 pointer-coarse:-inset-y-1.5">
                <span className="sr-only">Metrics service</span>
              </label>
              <input
                id={field}
                name="source"
                value={typed ?? current.source}
                onChange={(event) => {
                  setTyped(event.target.value);
                }}
                placeholder={PLACEHOLDER}
                autoComplete="off"
                spellCheck={false}
                className={`${FIELD} relative w-72 max-w-full font-mono text-xs max-sm:w-full pointer-coarse:h-8! ${focusRingTight}`}
              />
            </span>
          ) : null}
        </SettingLine>
        {editable ? (
          <div className={`flex items-center justify-end gap-2 ${dialogFoot}`}>
            <button type="button" className={btnSecondary} onClick={onClose}>
              Cancel
            </button>
            <button type="submit" className={btnPrimary} disabled={!changed || save.isPending}>
              {save.isPending ? 'Saving…' : 'Save'}
            </button>
          </div>
        ) : null}
      </form>
    </Dialog>
  );
}

function Mono({ children }: { children: string }): ReactNode {
  return <span className="min-w-0 font-mono text-xs wrap-anywhere">{children}</span>;
}
