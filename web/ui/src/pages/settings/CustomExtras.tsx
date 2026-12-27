import { useRef, useState, type ChangeEvent, type ReactNode } from 'react';
import { Link } from 'react-router';

import { copyText } from '../../components/CopyButton';
import { Dialog, dialogFoot } from '../../components/Dialog';
import { Icon } from '../../components/Icon';
import { Pill } from '../../components/Pill';
import { focusRingTight } from '../../focus';
import { KeyLayer } from '../../keyboard/layers';
import {
  shortHash,
  shownState,
  dayOf,
  SKILL_PATH,
  STARTING_PROMPT,
  useCustomExtras,
  useCustomWrite,
  NO_MANIFEST,
  viewChanges,
  type CustomDiff,
  type CustomExtra,
  type CustomManifest,
  type CustomViewDecl,
  type ShownState,
} from '../custom/data';
import { ExtraSwitch, failure, NotRefreshed, WriteFailure } from './extraParts';
import { ExtraTile, ExtraTiles, GIVES_WAY, SWITCH_SAYS_IT, TILE_PRESS, TilePress } from './ExtraTile';

/**
 * Settings › Extra › Custom: the person's own extras (`pages/custom/data.ts`).
 * One tile each - name, state, version - and the buttons its state allows;
 * its name opens About, with its id, origin, hash and all it reads: a proposal is reviewed then installed, an update
 * that reads more is shown as its difference before it is installed, an
 * installed extra is turned off and on, and anything is removed after a
 * confirmation. Drawn only where the console offers custom extras (the
 * desktop): elsewhere the list answers 404 and this draws nothing.
 */
export function CustomExtras({ cluster }: { cluster: string }): ReactNode {
  const list = useCustomExtras();
  const write = useCustomWrite();
  const [open, setOpen] = useState<{ what: 'about' | 'review' | 'update' | 'remove'; id: string; version: string } | null>(null);
  const [unread, setUnread] = useState(false);
  const [copied, setCopied] = useState<'copied' | 'refused' | null>(null);
  const file = useRef<HTMLInputElement>(null);

  if (list.data === null || list.data === undefined) {
    return list.isError ? (
      <section data-custom-extras="" className="flex flex-col gap-3">
        <h2 className="text-base font-medium">Custom</h2>
        <p role="alert" className="truncate text-xs text-bad" data-extra-failure="" title={failure(list.error)}>
          {failure(list.error)}
        </p>
      </section>
    ) : null;
  }
  const items = list.data;
  const opened = open === null ? undefined : items.find((one) => one.id === open.id && one.version === open.version);
  const active = items.filter((one) => one.state === 'active').length;

  const fromFile = (event: ChangeEvent<HTMLInputElement>): void => {
    const chosen = event.target.files?.[0];
    event.target.value = '';
    if (chosen === undefined) return;
    setUnread(false);
    void chosen.text().then((text) => {
      let manifest: unknown;
      try {
        manifest = JSON.parse(text);
      } catch {
        setUnread(true);
        return;
      }
      write.mutate(
        { act: 'propose', manifest },
        {
          onSuccess: (proposed) => {
            if (proposed !== undefined) setOpen({ what: 'review', id: proposed.id, version: proposed.version });
          },
        },
      );
    });
  };

  return (
    <section className="flex flex-col gap-3" data-custom-extras="">
      <header className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <h2 className="text-base font-medium">Custom</h2>
        <span data-custom-count="" title={`${active} of ${items.length} active`}>
          <Pill neutral="muted">
            {active}/{items.length} active
          </Pill>
        </span>
        {list.isError ? (
          <span role="status" data-custom-stale="">
            <NotRefreshed error={list.error} />
          </span>
        ) : null}
        <span className="ml-auto flex flex-wrap items-center gap-2">
          <button
            type="button"
            data-custom-new={copied ?? ''}
            title={STARTING_PROMPT}
            onClick={() => {
              copyText(STARTING_PROMPT, (written) => setCopied(written ? 'copied' : 'refused'));
            }}
            className={BUTTON}
          >
            <Icon name="claude" />
            New extra with Claude
            {copied === 'copied' ? <Icon name="copy" /> : null}
          </button>
          <a href={SKILL_PATH} download="SKILL.md" data-custom-skill="" className={BUTTON}>
            <Icon name="claude" />
            Skill
          </a>
          <button
            type="button"
            data-custom-from-file=""
            onClick={() => file.current?.click()}
            className={BUTTON}
          >
            <Icon name="extra" />
            Install from file
          </button>
          <input
            ref={file}
            type="file"
            accept=".json,application/json"
            className="hidden"
            aria-label="Manifest file"
            data-custom-file=""
            onChange={fromFile}
          />
        </span>
      </header>
      {copied === 'refused' ? (
        <p role="alert" className="text-xs text-warn" data-custom-copy-refused="">
          Clipboard refused
        </p>
      ) : null}
      {unread ? (
        <p role="alert" className="text-xs text-bad" data-custom-unread="">
          Not a JSON file
        </p>
      ) : null}
      {write.error === null ? null : <WriteFailure error={write.error} />}

      {items.length === 0 ? null : (
        <ExtraTiles label="Custom extras">
          {items.map((extra) => (
            <CustomCard
              key={`${extra.id}@${extra.version}@${extra.state}`}
              cluster={cluster}
              extra={extra}
              pending={write.isPending}
              onAbout={() => setOpen({ what: 'about', id: extra.id, version: extra.version })}
              onReview={() => setOpen({ what: 'review', id: extra.id, version: extra.version })}
              onUpdate={() => setOpen({ what: 'update', id: extra.id, version: extra.version })}
              onRemove={() => setOpen({ what: 'remove', id: extra.id, version: extra.version })}
              onEnable={(enabled) => write.mutate({ act: 'enable', id: extra.id, enabled })}
            />
          ))}
        </ExtraTiles>
      )}

      {opened === undefined || open === null ? null : open.what === 'about' ? (
        <AboutDialog
          cluster={cluster}
          extra={opened}
          pending={write.isPending}
          onClose={() => setOpen(null)}
          onRemove={() => setOpen({ what: 'remove', id: opened.id, version: opened.version })}
        />
      ) : open.what === 'review' ? (
        <ReviewDialog
          extra={opened}
          installed={
            // The server sends a difference only over an installed version;
            // one whose file cannot be read declares nothing, as there.
            opened.diff === undefined
              ? undefined
              : (items.find((one) => one.id === opened.id && one.version === opened.updates && one.state !== 'review')?.manifest ??
                NO_MANIFEST)
          }
          pending={write.isPending}
          onClose={() => setOpen(null)}
          onInstall={() =>
            write.mutate(
              { act: 'install', id: opened.id, version: opened.version, sha256: opened.sha256 },
              { onSuccess: () => setOpen(null) },
            )
          }
        />
      ) : open.what === 'update' && opened.update !== undefined ? (
        <UpdateDialog
          extra={opened}
          pending={write.isPending}
          onClose={() => setOpen(null)}
          onUpdate={() => {
            const update = opened.update;
            if (update === undefined) return;
            write.mutate(
              { act: 'install', id: opened.id, version: update.version, sha256: update.sha256 },
              { onSuccess: () => setOpen(null) },
            );
          }}
        />
      ) : open.what === 'remove' ? (
        <RemoveDialog
          extra={opened}
          pending={write.isPending}
          onClose={() => setOpen(null)}
          onRemove={() =>
            write.mutate({ act: 'remove', id: opened.id, version: opened.version }, { onSuccess: () => setOpen(null) })
          }
        />
      ) : null}
    </section>
  );
}

const BUTTON = `flex items-center gap-1.5 rounded-md border border-line px-2.5 py-1 text-xs text-fg hover:bg-panel-2 disabled:opacity-50 ${focusRingTight}`;
const PRIMARY = `rounded-md border border-accent/50 bg-accent/10 px-3 py-1 text-xs text-accent disabled:opacity-50 ${focusRingTight}`;
const DANGER = `rounded-md border border-bad/50 bg-bad/10 px-3 py-1 text-xs text-bad disabled:opacity-50 ${focusRingTight}`;
const CANCEL = `rounded-md border border-line px-3 py-1 text-xs text-muted ${focusRingTight}`;

/** Active is neutral like a build's extra that is on: beside an emblem a green
 *  badge would read as a health. */
const STATE_TONE: Readonly<Record<ShownState, 'info' | 'bad' | undefined>> = {
  active: undefined,
  disabled: undefined,
  'to review': 'info',
  modified: 'bad',
  missing: 'bad',
  invalid: 'bad',
};

function StatePill({ extra }: { extra: CustomExtra }): ReactNode {
  const state = shownState(extra);
  const tone = STATE_TONE[state];
  const reasons = extra.reasons?.join('\n');
  return (
    <span data-custom-state={state}>
      {tone === undefined ? (
        <Pill neutral="muted" {...(reasons === undefined ? {} : { title: reasons })}>
          {state}
        </Pill>
      ) : (
        <Pill tone={tone} {...(reasons === undefined ? {} : { title: reasons })}>
          {state}
        </Pill>
      )}
    </span>
  );
}

function CustomCard({
  cluster,
  extra,
  pending,
  onAbout,
  onReview,
  onUpdate,
  onRemove,
  onEnable,
}: {
  cluster: string;
  extra: CustomExtra;
  pending: boolean;
  onAbout: () => void;
  onReview: () => void;
  onUpdate: () => void;
  onRemove: () => void;
  onEnable: (enabled: boolean) => void;
}): ReactNode {
  const state = shownState(extra);
  const active = state === 'active';
  const installed = active || state === 'disabled';
  return (
    <ExtraTile
      data={{ 'data-custom-extra': extra.id, 'data-custom-version': extra.version }}
      emblem={undefined}
      of={extra.id}
      state={active ? 'on' : 'off'}
      name={extra.name}
      anyLength
      onAbout={onAbout}
      accent={state === 'to review'}
      badges={
        <>
          {installed ? (
            <span data-custom-state={state} className={SWITCH_SAYS_IT}>
              {active ? 'On' : 'Off'}
            </span>
          ) : (
            <StatePill extra={extra} />
          )}
          {extra.update === undefined ? (
            <span className={`font-mono ${GIVES_WAY}`} title={extra.updates === undefined ? `${extra.id} ${extra.version}` : `${extra.id} ${extra.updates} → ${extra.version}`}>
              <span className="truncate" data-custom-version-shown="">
                {extra.updates === undefined ? extra.version : `→ ${extra.version}`}
              </span>
            </span>
          ) : (
            <span data-custom-held={extra.update.version}>
              <Pill tone="warn" title={`${extra.version} → ${extra.update.version}`}>
                {extra.update.version} held
              </Pill>
            </span>
          )}
        </>
      }
      presses={
        <>
          {active ? (
            <Link
              to={`/c/${encodeURIComponent(cluster)}/x/custom/${encodeURIComponent(extra.id)}`}
              title="Open"
              aria-label={`Open ${extra.name}`}
              data-custom-open=""
              className={`${TILE_PRESS} text-muted`}
            >
              <Icon name="external" />
            </Link>
          ) : null}
          {extra.update !== undefined && installed ? (
            <TilePress icon="refresh" title="Update" label={`Update ${extra.name}`} onClick={onUpdate} disabled={pending} data={{ 'data-custom-update': '' }} />
          ) : null}
          {/* On a phone Remove is in About. */}
          <TilePress icon="trash" title="Remove" label={`Remove ${extra.name}`} onClick={onRemove} disabled={pending} data={{ 'data-custom-remove': '' }} className="max-sm:hidden" />
        </>
      }
      control={
        installed ? (
          <ExtraSwitch on={active} label={extra.name} disabled={false} pending={pending} onToggle={() => onEnable(!active)} />
        ) : state === 'to review' ? (
          <button type="button" onClick={onReview} disabled={pending} aria-label={`Review ${extra.name}`} data-custom-review="" className={REVIEW}>
            Review
          </button>
        ) : null
      }
    />
  );
}

const REVIEW = `rounded-md border border-accent/50 px-2 py-px text-xs text-fg hover:bg-panel-2 disabled:opacity-50 ${focusRingTight}`;

/** About one custom extra: which file it is, where it came from, what is wrong
 *  with it, and all it reads. Its page is opened and it is removed from here
 *  too. */
function AboutDialog({
  cluster,
  extra,
  pending,
  onClose,
  onRemove,
}: {
  cluster: string;
  extra: CustomExtra;
  pending: boolean;
  onClose: () => void;
  onRemove: () => void;
}): ReactNode {
  return (
    <Dialog title={extra.name} onClose={onClose} layer={KeyLayer.Dialog} size="wide">
      <div className="flex min-w-0 flex-col gap-3" data-custom-about={extra.id}>
        <Identity extra={extra} version={extra.updates === undefined ? extra.version : `${extra.updates} → ${extra.version}`} sha256={extra.sha256}>
          <StatePill extra={extra} />
          {shownState(extra) === 'to review' && extra.proposedAt !== undefined ? (
            <span data-custom-proposed={extra.proposedAt} className="font-mono">
              <Pill neutral="muted" title={extra.proposedAt}>
                {dayOf(extra.proposedAt)}
              </Pill>
            </span>
          ) : null}
          {extra.update === undefined ? null : (
            <span data-custom-about-held="">
              <Pill tone="warn" title={`sha256 ${extra.update.sha256}`}>
                {extra.update.version} held
              </Pill>
            </span>
          )}
        </Identity>
        {extra.reasons === undefined || extra.reasons.length === 0 ? null : (
          <ul className="flex flex-col gap-1 text-xs break-words text-bad" data-custom-reasons="">
            {extra.reasons.map((reason) => (
              <li key={reason}>{reason}</li>
            ))}
          </ul>
        )}
        {extra.manifest === undefined ? null : <ManifestTables manifest={extra.manifest} />}
        <div className={`flex items-center justify-end gap-2 ${dialogFoot}`}>
          <button type="button" onClick={onRemove} disabled={pending} data-custom-about-remove="" className={`mr-auto ${DANGER}`}>
            Remove
          </button>
          <button type="button" onClick={onClose} className={CANCEL}>
            Close
          </button>
          {shownState(extra) === 'active' ? (
            <Link to={`/c/${encodeURIComponent(cluster)}/x/custom/${encodeURIComponent(extra.id)}`} data-custom-about-open="" className={PRIMARY}>
              Open
            </Link>
          ) : null}
        </div>
      </div>
    </Dialog>
  );
}

function Heading({ children }: { children: ReactNode }): ReactNode {
  return <h3 className="text-2xs tracking-eyebrow text-muted uppercase">{children}</h3>;
}

/** Every query, kind and view a manifest declares; with `before`, the
 *  installed version's manifest, each view it adds, changes or drops is marked. */
export function ManifestTables({ manifest, before }: { manifest: CustomManifest; before?: CustomManifest | undefined }): ReactNode {
  const views = viewChanges(before, manifest);
  return (
    <div className="flex min-w-0 flex-col gap-3" data-custom-manifest="">
      {manifest.queries.length === 0 ? null : (
        <div className="min-w-0" data-custom-queries="">
          <Heading>Queries</Heading>
          <ul className="mt-1 flex flex-col gap-1">
            {manifest.queries.map((query) => (
              <li key={query.id} className="min-w-0 rounded-md border border-line px-2 py-1 text-xs">
                <span className="font-medium">{query.id}</span>
                {query.range === undefined ? null : (
                  <span className="ml-2 text-muted">
                    {query.range} / {query.step}
                  </span>
                )}
                <code className="block font-mono break-all text-muted">{query.query}</code>
              </li>
            ))}
          </ul>
        </div>
      )}
      {manifest.kinds.length === 0 ? null : (
        <div className="min-w-0" data-custom-kinds="">
          <Heading>Kinds</Heading>
          <ul className="mt-1 flex flex-col gap-1">
            {manifest.kinds.map((kind) => (
              <li key={kind.id} className="min-w-0 rounded-md border border-line px-2 py-1 text-xs">
                <span className="font-medium">{kind.id}</span>
                <code className="ml-2 font-mono break-all text-muted">{kindName(kind)}</code>
              </li>
            ))}
          </ul>
        </div>
      )}
      <div className="min-w-0" data-custom-views="">
        <Heading>Views</Heading>
        <ul className="mt-1 flex flex-col gap-1">
          {manifest.views.map((view) => (
            <ViewRow
              key={view.id}
              view={view}
              mark={views.added.has(view.id) ? 'added' : views.changed.has(view.id) ? 'changed' : undefined}
              changed={views.changed.get(view.id)}
            />
          ))}
          {views.removed.map((view) => (
            <ViewRow key={`-${view.id}`} view={view} mark="removed" changed={undefined} />
          ))}
        </ul>
      </div>
    </div>
  );
}

function ViewRow({
  view,
  mark,
  changed,
}: {
  view: CustomViewDecl;
  mark: 'added' | 'changed' | 'removed' | undefined;
  changed: string[] | undefined;
}): ReactNode {
  return (
    <li
      {...(mark === undefined ? {} : { 'data-custom-view-mark': mark })}
      data-custom-view-row={view.id}
      className={`flex min-w-0 flex-wrap items-center gap-2 rounded-md border border-line px-2 py-1 text-xs ${
        mark === 'removed' ? 'text-muted' : ''
      }`}
    >
      <span className={`font-medium ${mark === 'removed' ? 'line-through' : ''}`}>{view.title}</span>
      {mark === 'added' ? (
        <Pill tone="info">added</Pill>
      ) : mark === 'changed' ? (
        <Pill neutral="normal" title={changed?.join(', ')}>
          changed
        </Pill>
      ) : mark === 'removed' ? (
        <Pill neutral="muted">removed</Pill>
      ) : null}
      <Pill neutral="muted">{view.widget}</Pill>
      <code className="font-mono text-muted">{view.source}</code>
    </li>
  );
}

function kindName(kind: { group?: string; version: string; resource: string; namespace?: string }): string {
  const gv = kind.group === undefined || kind.group === '' ? kind.version : `${kind.group}/${kind.version}`;
  return `${gv} ${kind.resource}${kind.namespace === undefined || kind.namespace === '' ? '' : ` -n ${kind.namespace}`}`;
}

/** What an update adds and drops: queries and kinds, each marked. */
export function DiffList({ diff }: { diff: CustomDiff }): ReactNode {
  const rows = [
    ...diff.addedQueries.map((q) => ({ key: `+q${q.id}`, sign: '+', label: q.id, value: q.query })),
    ...diff.addedKinds.map((k) => ({ key: `+k${k.id}`, sign: '+', label: k.id, value: kindName(k) })),
    ...diff.removedQueries.map((q) => ({ key: `-q${q.id}`, sign: '−', label: q.id, value: q.query })),
    ...diff.removedKinds.map((k) => ({ key: `-k${k.id}`, sign: '−', label: k.id, value: kindName(k) })),
  ];
  if (rows.length === 0) return null;
  return (
    <div className="min-w-0" data-custom-diff="">
      <Heading>Changes</Heading>
      <ul className="mt-1 flex flex-col gap-1">
        {rows.map((row) => (
          <li
            key={row.key}
            data-custom-diff-row={row.sign === '+' ? 'added' : 'removed'}
            className={`min-w-0 rounded-md border px-2 py-1 text-xs ${
              row.sign === '+' ? 'border-warn/50 bg-warn/10' : 'border-line text-muted'
            }`}
          >
            <span className="mr-1.5 font-mono">{row.sign}</span>
            <span className="font-medium">{row.label}</span>
            <code className="block font-mono break-all">{row.value}</code>
          </li>
        ))}
      </ul>
    </div>
  );
}

function Identity({ extra, version, sha256, children }: { extra: CustomExtra; version: string; sha256: string; children?: ReactNode }): ReactNode {
  return (
    <p className="flex min-w-0 flex-wrap items-center gap-2 text-xs">
      <code className="font-mono">
        {extra.id} · {version}
      </code>
      <span className="font-mono">
        <Pill neutral="muted" title={`sha256 ${sha256}`}>
          {shortHash(sha256)}
        </Pill>
      </span>
      {extra.origin === undefined ? null : (
        <span data-custom-origin={extra.origin}>
          <Pill neutral="muted">{extra.origin === 'claude' ? 'Claude' : 'file'}</Pill>
        </span>
      )}
      {children}
    </p>
  );
}

function ReviewDialog({
  extra,
  installed,
  pending,
  onClose,
  onInstall,
}: {
  extra: CustomExtra;
  installed: CustomManifest | undefined;
  pending: boolean;
  onClose: () => void;
  onInstall: () => void;
}): ReactNode {
  return (
    <Dialog title={extra.name} onClose={onClose} layer={KeyLayer.Dialog} size="wide">
      <div className="flex min-w-0 flex-col gap-3" data-custom-review-dialog="">
        <Identity extra={extra} version={extra.version} sha256={extra.sha256} />
        {extra.diff === undefined ? null : <DiffList diff={extra.diff} />}
        {extra.manifest === undefined ? null : <ManifestTables manifest={extra.manifest} before={installed} />}
        <div className={`flex items-center justify-end gap-2 ${dialogFoot}`}>
          <button type="button" onClick={onClose} className={CANCEL}>
            Cancel
          </button>
          <button type="button" onClick={onInstall} disabled={pending} data-custom-install="" className={PRIMARY}>
            {extra.updates === undefined ? 'Install' : 'Update'}
          </button>
        </div>
      </div>
    </Dialog>
  );
}

function UpdateDialog({
  extra,
  pending,
  onClose,
  onUpdate,
}: {
  extra: CustomExtra;
  pending: boolean;
  onClose: () => void;
  onUpdate: () => void;
}): ReactNode {
  const update = extra.update;
  if (update === undefined) return null;
  return (
    <Dialog title={`${extra.name} ${update.version}`} onClose={onClose} layer={KeyLayer.Dialog} size="wide">
      <div className="flex min-w-0 flex-col gap-3" data-custom-update-dialog="">
        <Identity extra={extra} version={`${extra.version} → ${update.version}`} sha256={update.sha256} />
        <DiffList diff={update.diff} />
        {update.manifest === undefined ? null : <ManifestTables manifest={update.manifest} before={extra.manifest} />}
        <div className={`flex items-center justify-end gap-2 ${dialogFoot}`}>
          <button type="button" onClick={onClose} className={CANCEL}>
            Cancel
          </button>
          <button
            type="button"
            onClick={onUpdate}
            disabled={pending || update.state !== 'held'}
            data-custom-confirm-update=""
            className={PRIMARY}
          >
            Update
          </button>
        </div>
      </div>
    </Dialog>
  );
}

function RemoveDialog({
  extra,
  pending,
  onClose,
  onRemove,
}: {
  extra: CustomExtra;
  pending: boolean;
  onClose: () => void;
  onRemove: () => void;
}): ReactNode {
  return (
    <Dialog title={`Remove ${extra.name}`} onClose={onClose} layer={KeyLayer.Confirm} tone="danger">
      <div className="flex min-w-0 flex-col gap-3" data-custom-remove-dialog="">
        <Identity extra={extra} version={extra.version} sha256={extra.sha256} />
        <div className={`flex items-center justify-end gap-2 ${dialogFoot}`}>
          <button type="button" onClick={onClose} className={CANCEL}>
            Cancel
          </button>
          <button type="button" onClick={onRemove} disabled={pending} data-custom-confirm-remove="" className={DANGER}>
            Remove
          </button>
        </div>
      </div>
    </Dialog>
  );
}
