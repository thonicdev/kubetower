import { useId, useRef, useState, type ReactNode } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';

import { ApiError, type ActOutcome, type ConfirmationPlan } from '../../api';
import { btnDanger, btnPrimary } from '../../components/buttons';
import { PlanDialog } from '../../components/PlanDialog';
import { previewApp, runApp, type AppAction, type AppKey, type AppSwitch } from './data';

/**
 * An application's Stop and Start, in its page's header: the verbs the
 * server offered (`AppDetail.actions`), each through its plan and its
 * confirmation - every object with its before and after - and the outcome
 * per object.
 *
 * A verb the server refused is drawn disabled, its reason in a bubble on
 * hover, focus or tap. The server refuses the plan and the act for the same
 * reasons whatever is drawn here.
 */
export function AppActions({
  cluster,
  appKey,
  namespaces,
  actions,
}: {
  cluster: string;
  appKey: AppKey;
  namespaces: readonly string[];
  actions: readonly AppAction[];
}): ReactNode {
  const client = useQueryClient();
  const [plan, setPlan] = useState<ConfirmationPlan | undefined>(undefined);
  const [label, setLabel] = useState('');
  const [round, setRound] = useState(0);
  const [outcome, setOutcome] = useState<ActOutcome | undefined>(undefined);
  const [failure, setFailure] = useState<string | null>(null);
  const asking = useRef(false);

  const reread = (): Promise<unknown> =>
    Promise.all([
      client.invalidateQueries({ queryKey: ['app', cluster] }),
      client.invalidateQueries({ queryKey: ['apps', cluster] }),
    ]);

  const review = useMutation({
    mutationFn: (verb: AppSwitch) => previewApp(cluster, appKey, verb, namespaces),
    onSuccess: (made) => {
      setPlan(made);
      setRound((n) => n + 1);
      setFailure(null);
    },
    onError: (error: Error) => setFailure(error.message),
    onSettled: () => {
      asking.current = false;
    },
  });

  const commit = useMutation({
    mutationFn: () => runApp(cluster, appKey, plan?.token ?? ''),
    onSuccess: (result) => {
      setFailure(null);
      setOutcome(result);
      void reread();
    },
    onError: (error: Error) => {
      setFailure(error.message);
      if (error instanceof ApiError && error.plan !== undefined) setPlan(error.plan);
    },
  });

  const start = (action: AppAction): void => {
    if (asking.current || plan !== undefined) return;
    asking.current = true;
    setLabel(action.label);
    setFailure(null);
    review.mutate(action.verb);
  };

  // Start before Stop, as a toggle's halves are ordered by the flag.
  const shown = [...actions].sort(
    (left, right) => Number(left.destructive === true) - Number(right.destructive === true),
  );

  return (
    <span className="flex flex-wrap items-center gap-2" data-app-actions="">
      {failure === null || plan !== undefined ? null : (
        <span role="alert" className="max-w-64 truncate text-xs text-bad" title={failure}>
          {failure}
        </span>
      )}
      {shown.map((action) => (
        <SwitchButton
          key={action.verb}
          action={action}
          busy={review.isPending || plan !== undefined}
          onPress={() => start(action)}
        />
      ))}
      {plan === undefined ? null : (
        <PlanDialog
          key={round}
          title={`${label} ${appKey.name}?`}
          plan={plan}
          pending={commit.isPending}
          error={failure}
          outcome={outcome}
          onCancel={() => {
            setPlan(undefined);
            setOutcome(undefined);
            setFailure(null);
          }}
          onApply={() => commit.mutate()}
          onRenew={() => {
            const verb = plan.facts.verb === 'start' ? 'start' : 'stop';
            setPlan(undefined);
            asking.current = true;
            review.mutate(verb);
          }}
        />
      )}
    </span>
  );
}

function SwitchButton({
  action,
  busy,
  onPress,
}: {
  action: AppAction;
  busy: boolean;
  onPress: () => void;
}): ReactNode {
  const reasonId = useId();
  const [told, setTold] = useState(false);
  const refused = action.permitted ? undefined : (action.reason?.message ?? 'not permitted here');
  return (
    <span className="relative" data-app-switch={action.verb}>
      {refused === undefined ? null : (
        <span
          id={reasonId}
          role="tooltip"
          data-app-reason=""
          className={
            told
              ? 'absolute right-0 top-full z-10 mt-2 w-max max-w-72 rounded-md border border-line bg-panel-2 px-2 py-1 text-xs text-muted shadow-lg'
              : 'sr-only'
          }
        >
          {refused}
        </span>
      )}
      <button
        type="button"
        aria-disabled={refused === undefined && !busy ? undefined : true}
        aria-describedby={refused === undefined ? undefined : reasonId}
        onFocus={() => setTold(refused !== undefined)}
        onBlur={() => setTold(false)}
        onMouseEnter={() => setTold(refused !== undefined)}
        onMouseLeave={() => setTold(false)}
        onClick={() => {
          if (refused !== undefined) {
            setTold(true);
            return;
          }
          if (!busy) onPress();
        }}
        className={`${action.destructive === true ? btnDanger : btnPrimary} ${
          refused === undefined ? '' : 'cursor-not-allowed opacity-50'
        }`}
      >
        {action.label}
      </button>
    </span>
  );
}
