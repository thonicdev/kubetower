import type { ReactNode } from 'react';
import { Link } from 'react-router';
import { Mark, focusRing } from '@kubetower/ui';

import type { View } from './report';
import { spoken } from './words';

const ROWS = 'overflow-hidden rounded-lg border border-line bg-panel';
const LINE = 'grid min-h-9 items-center gap-x-3 gap-y-0.5 border-b border-line/50 px-3 py-1.5 text-xs last:border-b-0';

/**
 * The AppProjects and the failing ApplicationSets, in rows under the
 * Applications. Drawn from the report route, whose every sentence is decided in
 * Go (`report/`).
 *
 * A project's name filters the page to it; the AppProject object itself is one
 * link away. An ApplicationSet's name opens the object.
 *
 * Nothing here writes, syncs or offers to.
 */
export function ProjectsAndSets({
  cluster,
  view,
  active,
  onProject,
}: {
  cluster: string;
  view: View;
  active: string | undefined;
  onProject: (p: string | undefined) => void;
}): ReactNode {
  if (view.state === 'absent') return null;
  return (
    <div className="flex flex-col gap-4" data-argo-catalogue="">
      {view.detail === undefined ? null : (
        <p className={`text-xs ${view.state === 'unreadable' ? 'text-bad' : 'text-muted'}`}>{view.detail}</p>
      )}

      <section aria-labelledby="argo-projects" className="flex flex-col gap-2">
        <h3 id="argo-projects" className="border-b border-line pb-1 text-sm font-medium">
          Projects <span className="font-normal text-muted tabular-nums">{view.projectTotal}</span>
        </h3>
        {view.projectsUnavailable !== undefined ? (
          <p className="text-xs text-muted">{view.projectsUnavailable}</p>
        ) : view.projects.length === 0 ? (
          <p className="text-xs text-muted">No AppProject on this cluster.</p>
        ) : (
          <ul aria-label="Argo CD projects" className={ROWS}>
            {view.projects.map((p) => (
              <li key={`${p.namespace}/${p.name}`} data-project={p.name} className={`${LINE} grid-cols-[minmax(0,1fr)_auto] md:grid-cols-[minmax(0,2fr)_7rem_7rem_minmax(0,4fr)_auto]`}>{/* style-allow: columns that line up from one row to the next */}
                <button
                  type="button"
                  aria-pressed={active === p.name}
                  aria-label={active === p.name ? 'Show every project' : `Show project ${p.name} only`}
                  onClick={() => onProject(p.name)}
                  className={`justify-self-start text-left text-sm font-medium wrap-anywhere hover:underline ${active === p.name ? 'text-accent' : ''} ${focusRing}`}
                >
                  {p.name}
                </button>
                <span className="text-muted tabular-nums max-md:order-1">
                  {p.applications} {p.applications === 1 ? 'application' : 'applications'}
                </span>
                <span className={`flex items-center gap-1.5 tabular-nums max-md:order-2 max-md:justify-self-end ${p.offending === 0 ? 'max-md:hidden' : ''}`}>
                  {p.offending === 0 ? null : (
                    <>
                      <Mark level="warn" size={11} />
                      {p.offending} to look at
                    </>
                  )}
                </span>
                <span className={`text-muted wrap-anywhere max-md:order-3 max-md:col-span-2 ${p.description === undefined || p.description === '' ? 'max-md:hidden' : ''}`}>{p.description}</span>
                <Link
                  to={objectPath(cluster, 'appprojects.argoproj.io', p.namespace, p.name)}
                  aria-label={`AppProject ${p.namespace}/${p.name}`}
                  title={`AppProject ${p.namespace}/${p.name}`}
                  className={`text-accent hover:underline ${focusRing}`}
                >
                  AppProject
                </Link>
              </li>
            ))}
          </ul>
        )}
        {view.projectsNote === undefined ? null : <p className="text-xs text-muted">{view.projectsNote}</p>}
      </section>

      <section aria-labelledby="argo-sets" className="flex flex-col gap-2">
        <h3 id="argo-sets" className="border-b border-line pb-1 text-sm font-medium">
          ApplicationSets{' '}
          <span className="font-normal text-muted tabular-nums">
            {view.setTotal}
            {view.setFailing === 0 ? null : <span className="text-bad"> · {view.setFailing} failing</span>}
          </span>
        </h3>
        {view.setsUnavailable !== undefined ? (
          <p className="text-xs text-muted">{view.setsUnavailable}</p>
        ) : view.sets.length === 0 ? (
          <p className="text-xs text-muted">{view.setTotal === 0 ? 'No ApplicationSet on this cluster.' : 'None failing.'}</p>
        ) : (
          <ul aria-label="Failing ApplicationSets" className={ROWS}>
            {view.sets.map((s) => (
              <li key={`${s.namespace}/${s.name}`} data-set={`${s.namespace}/${s.name}`} className={`${LINE} md:grid-cols-[minmax(0,2fr)_14rem_minmax(0,4fr)]`}>{/* style-allow: columns that line up from one row to the next */}
                <Link
                  to={objectPath(cluster, 'applicationsets.argoproj.io', s.namespace, s.name)}
                  className={`justify-self-start text-sm font-medium wrap-anywhere hover:underline ${focusRing}`}
                >
                  {s.name}
                </Link>
                <span className="flex items-center gap-1.5">
                  <Mark level="bad" size={11} />
                  {spoken(s.type)}
                </span>
                <span className="text-muted wrap-anywhere">{s.message}</span>
              </li>
            ))}
          </ul>
        )}
        {view.setsNote === undefined ? null : <p className="text-xs text-muted">{view.setsNote}</p>}
      </section>

      <ArgoNotes view={view} />
    </div>
  );
}

function objectPath(cluster: string, kind: string, namespace: string, name: string): string {
  return `/c/${encodeURIComponent(cluster)}/${kind}/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`;
}

/**
 * What the page did not read, folded: it is for the operator who wonders why a
 * number is not there, not for every reading of the page.
 */
function ArgoNotes({ view }: { view: View }): ReactNode {
  if (view.notes.length === 0) return null;
  return (
    <details className="text-xs text-muted" data-argo-notes="">
      <summary className={`cursor-pointer text-fg ${focusRing}`}>What this page did not read</summary>
      <ul className="mt-2 list-disc pl-5">
        {view.notes.map((n) => (
          <li key={n}>{n}</li>
        ))}
      </ul>
    </details>
  );
}
