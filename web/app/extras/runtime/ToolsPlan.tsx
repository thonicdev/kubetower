import type { ReactNode } from 'react';
import { Pill, btnPrimary, btnSecondary } from '@kubetower/ui';

import type { ToolboxPlan } from './data';

/**
 * The plan of a tool container beside a container with no shell: what would
 * run, as whom, until when, against which memory. Nothing is added before the
 * click; a running one is reused.
 */
export function ToolsPlan({ plan, onAdd, onCancel }: { plan: ToolboxPlan; onAdd: () => void; onCancel: () => void }): ReactNode {
  const digest = plan.image.split('@')[1] ?? plan.image;
  const until = new Date(plan.until);
  return (
    <div data-jvm-tools-plan="" className="flex flex-col gap-3 rounded border border-line bg-panel p-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">Tool container</span>
        {plan.reused ? (
          <Pill tone="info" title={plan.name}>
            running
          </Pill>
        ) : null}
        {plan.stays ? (
          <Pill tone="warn" title="An ephemeral container stays in the pod's spec until the pod is recreated">
            stays in the pod spec
          </Pill>
        ) : null}
      </div>
      <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-xs">
        <dt className="text-muted">Image</dt>
        <dd className="truncate font-mono" title={plan.image}>
          {plan.image.split('@')[0]}@{digest.slice(0, 19)}…
        </dd>
        <dt className="text-muted">Runs as</dt>
        <dd className="flex items-center gap-2">
          {plan.user === null || plan.group === null ? 'the container’s user' : `${String(plan.user)}:${String(plan.group)}`}
          {plan.user === 0 ? (
            <Pill tone="warn" title="uid 0">
              root
            </Pill>
          ) : null}
        </dd>
        <dt className="text-muted">Capabilities</dt>
        <dd>{plan.capabilities.length === 0 ? 'none' : plan.capabilities.join(', ')}</dd>
        <dt className="text-muted">Until</dt>
        <dd>{Number.isNaN(until.getTime()) ? plan.until : until.toLocaleTimeString()}</dd>
        <dt className="text-muted">Memory</dt>
        <dd>
          {String(plan.budgetMiB)} MiB · {plan.headroomMiB === null ? 'headroom unknown' : `${String(plan.headroomMiB)} MiB left`}
        </dd>
      </dl>
      <div className="flex justify-end gap-2">
        <button type="button" className={btnSecondary} onClick={onCancel}>
          Cancel
        </button>
        <button
          type="button"
          data-jvm-tools-add=""
          className={btnPrimary}
          title="patch pods/ephemeralcontainers, then pods/exec in it (recorded in the audit log)"
          onClick={onAdd}
        >
          {plan.reused ? 'Read' : 'Add and read'}
        </button>
      </div>
    </div>
  );
}
