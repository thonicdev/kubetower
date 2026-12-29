import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Fragment, useEffect, useRef, useState, type ReactNode } from 'react';

import { ApiError, previewClear, runClear, type ActOutcome, type ConfirmationPlan } from '../../api';
import { btnDanger, btnPrimary } from '../../components/buttons';
import { formatDay } from '../../components/instant';
import { Pill } from '../../components/Pill';
import { PlanDialog } from '../../components/PlanDialog';
import { smallTouch } from '../../components/smallTouch';
import { saveSettings, settingsKey, type Settings, type SettingsWrite } from './data';
import { ExtraSwitch } from './extraParts';
import { CARD, CARD_TITLE, SettingLine } from './SettingLine';

/**
 * Settings › General's Archive: what it keeps, what that costs on disk, and
 * the way to empty it.
 *
 * ## A switch acts at once, a value has a Save
 *
 * Each write carries the one member it changes: `false` and "not said" are
 * different instructions about keeping events. What is drawn is what the
 * console holds, never what was pressed, so a refused write moves no switch.
 *
 * ## Days are deleted only once somebody agreed
 *
 * A write that has the next cleanup delete days comes back as a 409 with the
 * plan - how many days, and which - and changes nothing. The dialog draws that
 * plan, and the same write goes again with its token. The page never works out
 * the number, nor whether to ask.
 *
 * ## `persisted: false` is not a failure
 *
 * The value is in effect and will not survive a restart, which is what the
 * server's sentence says beside it.
 */
export function ArchiveCard({ settings, keeps }: { settings: Settings; keeps: boolean }): ReactNode {
  const envelope = settings.archive;
  const general = settings.general;
  const choices = settings.retentionChoices;
  const facts = envelope?.state === 'ok' ? envelope.data : undefined;

  if (envelope !== undefined && facts === undefined) {
    return (
      <section data-archive={envelope.state} className={CARD}>
        <h2 className={CARD_TITLE}>
          Archive <Pill neutral="muted">nothing is kept</Pill>
        </h2>
        <p className="py-1.5 text-sm text-muted">{envelope.reason?.message ?? 'The archive did not answer.'}</p>
      </section>
    );
  }
  const on = general.archiveEnabled === true;
  return (
    <section data-archive="ok" className={CARD}>
      <h2 className={CARD_TITLE}>
        Archive
        {facts?.writesRefused === true ? (
          <Pill tone="bad">writes refused</Pill>
        ) : on ? (
          <Pill tone="ok">writing</Pill>
        ) : (
          <Pill neutral="muted">off</Pill>
        )}
      </h2>
      {choices === undefined || general.retentionDays === undefined ? null : keeps ? (
        <ArchiveControls general={general} days={general.retentionDays} choices={choices} />
      ) : (
        <>
          <SettingLine name="Keep cluster events">{on ? 'On' : 'Off'}</SettingLine>
          <SettingLine name="Capture pod output">{general.captureLogs === true ? 'On' : 'Off'}</SettingLine>
          <SettingLine name="Keep them for">
            {choices.find((one) => one.days === general.retentionDays)?.label ?? `${String(general.retentionDays)} days`}
          </SettingLine>
        </>
      )}
      {facts === undefined ? null : (
        <dl className="flex flex-wrap gap-x-4 gap-y-1.5 border-t border-line/50 py-2 text-xs">
          <Fact label="On disk">{bytes(facts.bytes)}</Fact>
          {/* The day folders on disk, not the span since the oldest: a day
              nothing was written has none. */}
          <Fact label="Days with data">{facts.days === undefined ? '—' : String(facts.days)}</Fact>
          <Fact label="Oldest">{facts.oldestAt === undefined ? '—' : formatDay(facts.oldestAt)}</Fact>
          <Fact label="Where" whole>
            {facts.path === undefined ? '—' : <Path value={facts.path} />}
          </Fact>
          {facts.note === undefined || facts.note === '' ? null : (
            <dd data-archive-note="" className="w-full wrap-anywhere text-muted">
              {facts.note}
            </dd>
          )}
        </dl>
      )}
      {keeps && facts !== undefined ? <EmptyArchive /> : null}
    </section>
  );
}

type Choices = NonNullable<Settings['retentionChoices']>;

/**
 * One setting's write: what is under way, what the last one has to say, and the
 * dialog where the server wants its deletions agreed to. One per setting, so an
 * answer is said beside the setting it is for; they share a scope, so two
 * pressed in a row go one after the other and the last answer is the last state.
 */
function useSave(onSaved?: () => void): {
  send: (write: SettingsWrite) => void;
  pending: boolean;
  saved: boolean;
  /** Takes a refusal off the screen, once what it refused is no longer asked. */
  forget: () => void;
  below: ReactNode;
} {
  const cache = useQueryClient();
  // The write the server wants agreed to, and the plan of what it deletes.
  const [asked, setAsked] = useState<{ write: SettingsWrite; plan: ConfirmationPlan } | undefined>(undefined);
  const save = useMutation({
    scope: { id: 'archive-settings' },
    mutationFn: ({ write, token }: { write: SettingsWrite; token?: string }) => saveSettings(write, token),
    onSuccess: (next) => {
      cache.setQueryData(settingsKey, next);
      setAsked(undefined);
      onSaved?.();
    },
    onError: (error, { write }) => {
      const plan = planOf(error);
      if (plan !== undefined) setAsked({ write, plan });
    },
  });
  const applied = save.data?.applied;
  // The first answer that carries a plan is the question, not a failure; a
  // second one is, and its line is the dialog's.
  const failed = save.isError && planOf(save.error) === undefined;
  return {
    send: (write) => {
      if (!save.isPending) save.mutate({ write });
    },
    pending: save.isPending,
    saved: save.isSuccess && applied?.persisted !== false,
    forget: () => {
      if (save.isError) save.reset();
    },
    below: (
      <>
        {failed && asked === undefined ? <Refused error={save.error} /> : null}
        {applied?.persisted === false ? (
          <p role="status" data-persisted="false" className="pb-1 text-xs wrap-anywhere text-warn">
            {applied.note ?? 'In effect, and not written down.'}
          </p>
        ) : null}
        {asked === undefined ? null : (
          <PlanDialog
            title="Delete older days?"
            plan={asked.plan}
            pending={save.isPending}
            binding
            error={failed || (save.isError && save.variables.token !== undefined) ? reason(save.error) : null}
            onCancel={() => {
              setAsked(undefined);
              save.reset();
            }}
            onApply={() => {
              save.mutate({ write: asked.write, token: asked.plan.token });
            }}
            onRenew={() => {
              save.mutate({ write: asked.write });
            }}
          />
        )}
      </>
    ),
  };
}

function planOf(error: unknown): ConfirmationPlan | undefined {
  return error instanceof ApiError ? error.plan : undefined;
}

function ArchiveControls({
  general,
  days,
  choices,
}: {
  general: Settings['general'];
  days: number;
  choices: Choices;
}): ReactNode {
  const [picked, setPicked] = useState<number | undefined>(undefined);
  const events = useSave();
  const capture = useSave();
  const [kept, setKept] = useState(0);
  const field = useRef<HTMLSelectElement>(null);
  const retention = useSave(() => {
    setPicked(undefined);
    setKept((times) => times + 1);
  });
  // Save goes once its value is kept, and the keyboard was on it.
  useEffect(() => {
    if (kept > 0 && document.activeElement === document.body) field.current?.focus({ preventScroll: true });
  }, [kept]);
  const on = general.archiveEnabled === true;
  const logs = general.captureLogs === true;
  return (
    <>
      <SettingLine
        name="Keep cluster events"
        tip="Turning it off also turns off Capture pod output, and deletes nothing"
        below={events.below}
        data-setting="archiveEnabled"
      >
        <ExtraSwitch
          finger
          on={on}
          label="Keep cluster events"
          disabled={false}
          pending={events.pending}
          onToggle={() => {
            events.send({ archiveEnabled: !on });
          }}
        />
      </SettingLine>
      <SettingLine
        name="Capture pod output"
        tip={on ? 'Writes the output of applications to this disk' : 'Only while cluster events are kept'}
        badge={<Pill tone="warn">costly</Pill>}
        below={capture.below}
        data-setting="captureLogs"
      >
        <ExtraSwitch
          finger
          on={logs}
          label="Capture pod output"
          disabled={!on}
          pending={capture.pending}
          onToggle={() => {
            capture.send({ captureLogs: !logs });
          }}
        />
      </SettingLine>
      <SettingLine name="Keep them for" below={retention.below} data-setting="retentionDays">
        {picked !== undefined && picked !== days ? (
          <button
            type="button"
            disabled={retention.pending}
            className={`${btnPrimary} ${smallTouch}`}
            onClick={() => {
              retention.send({ retentionDays: picked });
            }}
          >
            {retention.pending ? 'Saving…' : 'Save'}
          </button>
        ) : (
          <span role="status" className="text-xs text-muted">
            {retention.saved ? 'Saved' : ''}
          </span>
        )}
        {/* The list always holds the value in force (the server inserts it): a
            select that cannot show what is set would send another one. */}
        {/* A press on a list's label focuses it and does not open it. So under a
            finger the list itself is 44 px tall, and the 32 px drawn are a
            frame behind it. */}
        <span className="relative flex">
          <select
            ref={field}
            name="retentionDays"
            aria-label="Keep them for"
            value={picked ?? days}
            onChange={(event) => {
              setPicked(Number(event.target.value));
              retention.forget();
            }}
            className="peer relative z-1 h-8 min-w-0 px-2 outline-none pointer-coarse:h-11"
          >
            {choices.map((choice) => (
              <option key={choice.days} value={choice.days}>
                {choice.label}
              </option>
            ))}
          </select>
          <span
            aria-hidden="true"
            className="absolute inset-0 rounded-md border border-line bg-panel-2 outline-accent peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2 pointer-coarse:inset-y-1.5"
          />
        </span>
      </SettingLine>
    </>
  );
}

function reason(error: unknown): string {
  return error instanceof Error && error.message !== '' ? error.message : 'The save was refused.';
}

/** A write that was refused, under the setting it was for. */
export function Refused({ error }: { error: unknown }): ReactNode {
  return (
    <p role="alert" className="pb-1 text-xs wrap-anywhere text-bad">
      {reason(error)}
    </p>
  );
}

/**
 * Empty the archive.
 *
 * Pressing it previews: the server walks the disk and answers with a plan -
 * what is there, what is lost, and the number of days to type. The dialog
 * draws that plan, and nothing here composes a figure or picks the gesture.
 */
function EmptyArchive(): ReactNode {
  const [plan, setPlan] = useState<ConfirmationPlan | undefined>(undefined);
  const [outcome, setOutcome] = useState<ActOutcome | undefined>(undefined);
  const [failure, setFailure] = useState<string | null>(null);
  const cache = useQueryClient();

  const review = useMutation({
    mutationFn: () => previewClear('archive'),
    onSuccess: (next) => {
      setFailure(null);
      setPlan(next);
    },
    onError: (error: Error) => setFailure(error.message),
  });

  const commit = useMutation({
    mutationFn: (confirmed?: string) => runClear('archive', plan?.token ?? '', confirmed),
    onSuccess: (next) => {
      setOutcome(next);
      // The figures on this card are what just changed: read again, never
      // patched with a zero nobody measured.
      void cache.invalidateQueries({ queryKey: settingsKey });
    },
    onError: (error: Error) => setFailure(error.message),
  });

  const close = (): void => {
    setPlan(undefined);
    setOutcome(undefined);
    setFailure(null);
  };

  return (
    <div className="flex flex-wrap items-center justify-end gap-x-3 gap-y-1 border-t border-line/50 py-2">
      {failure === null || plan !== undefined ? null : <Refused error={new Error(failure)} />}
      <button
        type="button"
        disabled={review.isPending}
        onClick={() => review.mutate()}
        className={`${btnDanger} ${smallTouch}`}
        title="Deletes every kept event and log line: the only copy"
      >
        Empty the archive…
      </button>
      {plan === undefined ? null : (
        <PlanDialog
          title="Empty the archive?"
          plan={plan}
          pending={commit.isPending}
          error={failure}
          outcome={outcome}
          onCancel={close}
          onApply={(confirmed) => commit.mutate(confirmed)}
        />
      )}
    </div>
  );
}

function Fact({ label, whole = false, children }: { label: string; whole?: boolean; children: ReactNode }): ReactNode {
  return (
    <div className={whole ? 'w-full min-w-0' : 'grow'}>
      <dt className="text-2xs whitespace-nowrap text-muted uppercase">{label}</dt>
      <dd className={whole ? 'font-mono wrap-anywhere' : 'whitespace-nowrap tabular-nums'}>{children}</dd>
    </div>
  );
}

/** A path that breaks after its separators before it breaks a name. */
function Path({ value }: { value: string }): ReactNode {
  return value.split(/(?<=[/\\])/).map((part, i) => (
    <Fragment key={i}>
      {i > 0 ? <wbr /> : null}
      {part}
    </Fragment>
  ));
}

/** Bytes in binary units, as a filesystem reports them. */
function bytes(value: number | undefined): string {
  if (value === undefined) return '—';
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  let n = value;
  let unit = 0;
  while (n >= 1024 && unit < units.length - 1) {
    n /= 1024;
    unit += 1;
  }
  return `${unit === 0 ? String(n) : n.toFixed(1)} ${units[unit] ?? 'B'}`;
}
