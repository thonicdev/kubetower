import type { ReactNode } from 'react';
import { Link } from 'react-router';

import { btnDanger, btnSecondary } from '../../components/buttons';
import { Pill } from '../../components/Pill';
import { externalHref } from '../../externalHref';
import { focusRing } from '../../focus';
import { appPath, usageTitle, type AppPart, type AppSummary } from './data';

/**
 * One application, as a card: its health, name and origin, its workloads with
 * the pods ready of those wanted, its namespaces, its first entry point, what
 * it uses and its last rollout, and Stop or Start.
 *
 * **A health that could not be read is drawn apart from a healthy one**: a
 * dashed dot and a dashed card, the parts not read on the dot's hover. An
 * unread part beside a degraded one keeps the degraded dot and adds the
 * dashed `partial` mark, so a known fault is never hidden behind an unknown.
 *
 * Stop and Start are placed and inert until they are wired.
 */
export function AppCard({ app, cluster }: { app: AppSummary; cluster: string }): ReactNode {
  const unread = app.unread ?? [];
  const unknown = app.health === 'unknown';
  return (
    <li
      data-app={`${app.origin}/${app.namespace}/${app.name}`}
      data-health={app.health}
      className={`flex min-w-0 flex-col gap-2 rounded-lg border bg-panel p-3 ${
        unknown ? 'border-dashed border-muted' : 'border-line'
      }`}
    >
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <HealthDot health={app.health} unread={unread} />
        <Link
          to={appPath(cluster, app, app.namespaces)}
          data-app-link=""
          title={app.name}
          className={`min-w-0 truncate rounded-xs font-semibold underline-offset-2 hover:underline ${focusRing}`}
        >
          {app.name}
        </Link>
        <Pill neutral="muted" title={ORIGIN_TITLE[app.origin]}>
          {app.origin}
        </Pill>
        {app.health === 'stopped' ? <Pill neutral="muted">stopped</Pill> : null}
        {app.health === 'degraded' ? <Pill tone="warn">degraded</Pill> : null}
        {app.health === 'progressing' ? <Pill tone="info">progressing</Pill> : null}
        {unread.length > 0 && !unknown ? (
          <span
            data-partial=""
            title={partsTitle(unread)}
            className="rounded-full border border-dashed border-muted px-2 text-2xs text-muted"
          >
            partial
          </span>
        ) : null}
        <span className="flex-1" />
        {app.health === 'stopped' ? (
          <button type="button" disabled className={btnSecondary} title="Not wired yet" data-app-action="start">
            Start
          </button>
        ) : (
          <button type="button" disabled className={btnDanger} title="Not wired yet" data-app-action="stop">
            Stop
          </button>
        )}
      </div>
      <dl className="grid min-w-0 grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-0.5 text-xs">
        <Fact label="Workloads" name="workloads">
          {app.workloads} · {app.ready}/{app.desired}
        </Fact>
        <Fact label={app.namespaces.length > 1 ? 'Namespaces' : 'Namespace'} name="namespaces">
          {app.namespaces.join(', ')}
        </Fact>
        <Fact label="Entry" name="entry">
          <Entry app={app} />
        </Fact>
        <Fact label="CPU · Mem" name="usage">
          <Usage app={app} />
        </Fact>
        <Fact label="Deployed" name="deployed">
          <span title={deployedTitle(app)}>{app.deployedAge ?? '—'}</span>
        </Fact>
      </dl>
    </li>
  );
}

function Fact({ label, name, children }: { label: string; name: string; children: ReactNode }): ReactNode {
  return (
    <>
      <dt className="text-muted">{label}</dt>
      <dd data-fact={name} className="min-w-0 truncate">
        {children}
      </dd>
    </>
  );
}

const DOT: Readonly<Record<string, string>> = {
  healthy: 'bg-ok',
  progressing: 'bg-accent',
  degraded: 'bg-warn',
  stopped: 'bg-muted',
  unknown: 'border-2 border-dashed border-muted',
};

export function HealthDot({ health, unread }: { health: string; unread: readonly AppPart[] }): ReactNode {
  const title = health === 'unknown' || unread.length > 0 ? `${health} · ${partsTitle(unread)}` : health;
  return (
    <span
      role="img"
      aria-label={health}
      title={title}
      data-dot={health}
      className={`inline-block size-2.5 shrink-0 rounded-full ${DOT[health] ?? DOT['unknown'] ?? ''}`}
    />
  );
}

/** CPU and memory, a dashed underline and how many pods on the hover where
 *  only some of them were measured. */
export function Usage({ app, part }: { app: AppSummary; part?: 'cpu' | 'memory' }): ReactNode {
  const title = usageTitle(app);
  const value = part === undefined ? `${app.cpu ?? '—'} · ${app.memory ?? '—'}` : (app[part] ?? '—');
  if (title === undefined) return value;
  return (
    <span data-usage-partial="" title={title} className="underline decoration-muted decoration-dashed underline-offset-2">
      {value}
    </span>
  );
}

function Entry({ app }: { app: AppSummary }): ReactNode {
  const entry = app.entry;
  if (entry === undefined) {
    return app.entryUnread === true ? (
      <span data-entry="unread" title="Ingresses or Services not read" className="text-muted">
        ?
      </span>
    ) : (
      '—'
    );
  }
  const title = `${entry.kind} ${entry.name}`;
  const href = externalHref(entry.href);
  return href === undefined ? (
    <span title={title}>{entry.text}</span>
  ) : (
    <a href={href} target="_blank" rel="noreferrer" title={title} className="text-accent hover:underline">
      {entry.text}
    </a>
  );
}

/** The parts not read, one per line: `Pod: denied`, `Deployment web`. */
export function partsTitle(parts: readonly AppPart[]): string {
  return parts
    .map((part) =>
      part.name === undefined
        ? `${part.kind}: ${part.state ?? 'not read'}${part.note === undefined ? '' : ` (${part.note})`}`
        : `${part.kind} ${part.name}: wanted count not read`,
    )
    .join('\n');
}

function deployedTitle(app: AppSummary): string | undefined {
  if (app.deployedAt === undefined) return undefined;
  const at = new Date(app.deployedAt).toLocaleString();
  return app.deployedBy === undefined ? at : `${at} · ${app.deployedBy}`;
}

export const ORIGIN_TITLE: Readonly<Record<string, string>> = {
  'part-of': 'app.kubernetes.io/part-of',
  instance: 'app.kubernetes.io/instance',
  helm: 'meta.helm.sh/release-name',
  argo: 'argocd.argoproj.io/instance',
  namespace: 'namespace',
};
