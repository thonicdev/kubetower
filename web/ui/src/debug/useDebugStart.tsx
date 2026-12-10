import { useRef, useState, type ReactNode } from 'react';
import { useMutation } from '@tanstack/react-query';

import { previewDebug, type ConfirmationPlan } from '../api';
import { PlanDialog } from '../components/PlanDialog';
import { useDockIfPresent } from '../dock/DockContext';
import { debugRequest, type DebugChoice } from './debug';

/** The pod a Start is about. */
export interface DebugOn {
  readonly cluster: string;
  readonly namespace: string;
  readonly pod: string;
}

/**
 * Start, through the console's plan and confirmation, for every entry to a
 * debug container: the drawer's form, a pane's Debug and a dormant tab's Start
 * again.
 *
 * **Adding one cannot be undone**, so Start previews (`previewDebug`) and the
 * dialog the plan draws is the only thing that opens the dock tab, carrying
 * the plan's token. The socket reads the pod, the image and the target out of
 * the plan, so the tab opened is the container the person read about.
 *
 * The plan is held **with the pod and the choice it was made for**, as the
 * node shell's is: whatever the caller shows by the time the dialog is agreed
 * to, the tab names what the token adds.
 *
 * **One plan at a time**: while a preview is asked, `pending` is true and a
 * second Start is ignored, so a double press mints one plan.
 */
// `replaces`: the tab the opened one takes the place of (`ShellRequest.replaces`).
export function useDebugStart(onOpened?: (opened: boolean) => void, replaces?: string): {
  start: (on: DebugOn, choice: DebugChoice) => void;
  pending: boolean;
  dialog: ReactNode;
  failure: string | null;
} {
  const dock = useDockIfPresent();
  // `arrived` is when the plan reached this browser, by its clock: with the
  // plan's `expiresIn`, the moment it is surely spent (`Tab.planLapses`).
  const [held, setHeld] = useState<
    { on: DebugOn; choice: DebugChoice; plan: ConfirmationPlan; arrived: number } | undefined
  >(undefined);
  const [failure, setFailure] = useState<string | null>(null);
  // Set at the press itself, not at the next render: two presses in one
  // frame would both read a mutation not yet pending.
  const asking = useRef(false);

  const review = useMutation({
    mutationFn: (asked: { on: DebugOn; choice: DebugChoice }) =>
      previewDebug(asked.on.cluster, {
        namespace: asked.on.namespace,
        pod: asked.on.pod,
        image: asked.choice.image,
        ...(asked.choice.target === undefined || asked.choice.target === '' ? {} : { target: asked.choice.target }),
      }),
    onSuccess: (plan, asked) => {
      setHeld({ ...asked, plan, arrived: Date.now() });
      setFailure(null);
    },
    onError: (error: Error) => setFailure(error.message),
    onSettled: () => {
      asking.current = false;
    },
  });

  const start = (on: DebugOn, choice: DebugChoice): void => {
    if (asking.current) return;
    asking.current = true;
    setFailure(null);
    review.mutate({ on, choice });
  };

  const apply = (): void => {
    if (held === undefined) return;
    setHeld(undefined);
    const lapses = held.plan.expiresIn === undefined ? undefined : held.arrived + held.plan.expiresIn * 1000;
    const request = debugRequest(held.on, held.choice, held.plan.token, lapses);
    const opened = dock?.openShell(replaces === undefined ? request : { ...request, replaces }) ?? false;
    onOpened?.(opened);
  };

  const dialog =
    held === undefined ? null : (
      <PlanDialog
        title={`Add a debug container to ${held.on.pod}?`}
        plan={held.plan}
        pending={false}
        error={failure}
        onCancel={() => setHeld(undefined)}
        onApply={apply}
        onRenew={() => {
          setHeld(undefined);
          start(held.on, held.choice);
        }}
      />
    );

  return { start, pending: review.isPending, dialog, failure };
}
