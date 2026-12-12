import { useEffect, type ReactNode } from 'react';
import { useParams } from 'react-router';

import { useNamespaces } from '../../api';
import { btnSecondary, btnToggle } from '../../components/buttons';
import { FilterBox } from '../../components/FilterBox';
import { NamespaceMenu, namespaceNote, namespacesOf } from '../../components/NamespaceMenu';
import { useUrlList } from '../../components/useUrlList';
import { useUrlParameter } from '../../components/useUrlParameter';
import { rememberNamespaces } from '../../shell/namespaceMemory';
import { useDeclarePageFacts } from '../../shell/pageFacts';
import { ListView } from '../../state/Result';
import { PANEL_BOX } from '../../state/StateNotice';
import { AppCard, partsTitle } from './AppCard';
import { APP_FILTERS, inFilter, matching, parseFilter, useApplications, useAppsSwitch, type AppSummary } from './data';

/**
 * The applications on one cluster, at `/c/:cluster/apps`: one card per
 * application (`AppCard`), the panel head a list's - heading, namespace menu,
 * count, the four state filters and the search box.
 *
 * **Choosing a namespace is a state of its own.** A list too large to read
 * across every namespace is answered `not_supported_here`; the cards would be
 * missing that kind's workloads everywhere, so none is drawn and the
 * cluster's namespaces are offered instead.
 *
 * **A partial read says so**: the kinds not read and a list the access review
 * narrowed are one dashed `partial` mark in the head, the detail on its hover.
 *
 * **Off on this cluster** (`useAppsSwitch`, Settings › General): one line,
 * and nothing is asked of the cluster.
 */
export function AppsList(): ReactNode {
  const { cluster } = useParams<{ cluster: string }>();
  const setting = useAppsSwitch(cluster);
  useDeclarePageFacts({ title: 'Applications' });
  if (setting.data?.enabled === false) return <AppsOff />;
  // A switch that could not be read leaves the list to answer for itself.
  if (setting.data === undefined && !setting.isError) return null;
  return <AppsOn cluster={cluster} />;
}

/** Applications off on this cluster. */
function AppsOff(): ReactNode {
  return (
    <div className="flex h-full min-h-0 flex-col">
      <header className="flex flex-wrap items-center gap-3 border-b border-line px-3 py-2">
        <h1 className="text-lg font-medium">Applications</h1>
      </header>
      <p data-apps-off="" className="p-3 text-sm text-muted">
        Not enabled
      </p>
    </div>
  );
}

function AppsOn({ cluster }: { cluster: string | undefined }): ReactNode {
  const [namespaces, setNamespaces] = useUrlList('namespace');
  const [search, setSearch] = useUrlParameter('search');
  const [show, setShow] = useUrlParameter('show');
  const filter = parseFilter(show);
  const apps = useApplications(cluster, namespaces);
  const namespaceList = useNamespaces(cluster);

  const namespacesKey = namespaces.join(',');
  useEffect(() => {
    if (cluster === undefined || namespacesKey === '') return;
    rememberNamespaces(cluster, APPS_KIND, namespacesKey.split(','));
  }, [cluster, namespacesKey]);
  const chooseNamespaces = (next: readonly string[]): void => {
    setNamespaces(next);
    if (cluster !== undefined) rememberNamespaces(cluster, APPS_KIND, next);
  };

  const answer = apps.data;
  const all = answer !== undefined && answer.state === 'ok' ? answer.items : undefined;
  const searched = all === undefined ? undefined : matching(all, search);
  const shown = searched?.filter((app) => inFilter(app, filter));
  const note = namespaceNote(namespaceList.data);
  const chooseNamespace =
    answer !== undefined && answer.state !== 'ok' && answer.state !== 'empty' &&
    answer.reason.code === 'not_supported_here' && namespaces.length === 0;

  const partial = [
    ...(answer?.unread === undefined ? [] : [partsTitle(answer.unread)]),
    ...(answer?.accessNote === undefined ? [] : [answer.accessNote]),
  ];

  return (
    <div className="flex h-full min-h-0 flex-col">
      <header className="flex flex-wrap items-center gap-3 border-b border-line px-3 py-2">
        <h1 className="text-lg font-medium">Applications</h1>
        <NamespaceMenu
          available={namespacesOf(namespaceList.data)}
          {...(note === undefined ? {} : { note })}
          selected={namespaces}
          onChange={chooseNamespaces}
        />
        <p aria-live="polite" className="text-xs text-muted">
          {all === undefined || shown === undefined
            ? ''
            : shown.length === all.length
              ? `${String(all.length)} listed`
              : `${String(shown.length)} of ${String(all.length)} listed`}
        </p>
        {partial.length > 0 ? (
          <span
            data-partial="list"
            title={partial.join('\n')}
            className="rounded-full border border-dashed border-muted px-2 text-2xs text-muted"
          >
            partial
          </span>
        ) : null}
        <div className="ml-auto flex min-w-0 max-w-full flex-wrap items-center justify-end gap-2">
          <div role="group" aria-label="State" className="flex flex-wrap gap-1">
            {APP_FILTERS.map((one) => (
              <button
                key={one.key}
                type="button"
                aria-pressed={filter === one.key}
                data-app-filter={one.key}
                onClick={() => {
                  setShow(one.key === 'all' ? '' : one.key);
                }}
                className={btnToggle(filter === one.key)}
              >
                {one.label}
                {searched === undefined ? null : (
                  <span className="text-muted">{countOf(searched, one.key)}</span>
                )}
              </button>
            ))}
          </div>
          <FilterBox
            name="search"
            value={search}
            onChange={setSearch}
            label="Filter applications"
            placeholder="search all columns"
          />
        </div>
      </header>

      <div id="panel" className={`relative min-h-0 flex-1 overflow-auto ${PANEL_BOX}`}>
        {chooseNamespace ? (
          <ChooseNamespace
            namespaces={namespacesOf(namespaceList.data)}
            why={answer.reason.message}
            onChoose={(namespace) => {
              chooseNamespaces([namespace]);
            }}
          />
        ) : (
          <ListView
            query={apps}
            what="the applications"
            empty={
              <p data-empty="apps" className="p-3 text-sm text-muted">
                {namespaces.length > 0 ? `No application in ${namespaces.join(', ')}` : 'No application'}
              </p>
            }
          >
            {(items) => {
              const cards = matching(items, search).filter((app) => inFilter(app, filter));
              return cards.length === 0 ? (
                <p data-empty="filtered" className="p-3 text-sm text-muted">
                  No application matched
                </p>
              ) : (
                <ul className="grid grid-cols-1 gap-3 p-3 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
                  {cards.map((app) => (
                    <AppCard key={`${app.origin}/${app.namespace}/${app.name}`} app={app} />
                  ))}
                </ul>
              );
            }}
          </ListView>
        )}
      </div>
    </div>
  );
}

/** The list's segment, under which the namespace memory records it. */
const APPS_KIND = 'apps';

function countOf(apps: readonly AppSummary[], filter: Parameters<typeof inFilter>[1]): string {
  return String(apps.filter((app) => inFilter(app, filter)).length);
}

/** Too large across the cluster: one line, the reason on its hover, and the
 *  namespaces to read instead. */
function ChooseNamespace({
  namespaces,
  why,
  onChoose,
}: {
  namespaces: readonly string[];
  why: string;
  onChoose: (namespace: string) => void;
}): ReactNode {
  return (
    <div data-choose-namespace="" className="flex flex-col gap-3 p-3">
      <p className="text-sm text-warn" title={why}>
        Choose a namespace
      </p>
      <ul className="flex flex-wrap gap-2">
        {namespaces.map((namespace) => (
          <li key={namespace}>
            <button
              type="button"
              data-namespace={namespace}
              className={btnSecondary}
              onClick={() => {
                onChoose(namespace);
              }}
            >
              {namespace}
            </button>
          </li>
        ))}
      </ul>
    </div>
  );
}
