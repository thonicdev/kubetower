import type { ReactNode } from 'react';
import { Link, useParams } from 'react-router';

import { BackLink } from '../../components/BackLink';
import { DetailTip } from '../../components/DetailTip';
import { PageHeader } from '../../components/PageHeader';
import { Pill } from '../../components/Pill';
import { bodyCell, headCell, HEAD_ROW, ROW, TABLE } from '../../components/tableLook';
import { useUrlList } from '../../components/useUrlList';
import { externalHref } from '../../externalHref';
import { focusRing } from '../../focus';
import { trail, useDeclarePageFacts } from '../../shell/pageFacts';
import { ValueView } from '../../state/Result';
import { StateNotice } from '../../state/StateNotice';
import { clusterPath } from '../../clusters/clusterPath';
import { objectPath } from '../object/address';
import { HealthDot, ORIGIN_TITLE, partsTitle, Usage } from './AppCard';
import { AppActions } from './AppActions';
import { AppsOff } from './AppsOff';
import {
  originOf,
  pageHealth,
  partState,
  useApplication,
  useAppsSwitch,
  type AppCheck,
  type AppComponent,
  type AppDetail,
  type AppKey,
  type AppPart,
  type PartState,
} from './data';

/**
 * One application, at `/c/:cluster/apps/:origin/:namespace/:name`: its
 * components, each linking to its own page; its health aggregated over its
 * pods, rollouts, Certificates and database clusters (`pageHealth`); its
 * entry points; its images and charts; what its pods use.
 *
 * **A part that could not be read is drawn as unreadable**: a dashed dot and
 * the word, the kinds on its hover - neither the green of a healthy part nor
 * the colour of a failing one. A kind not read is a row of the components
 * too, so nothing is missing from the table in silence.
 *
 * The header's actions are the application's Stop and Start (`AppActions`),
 * as the server offers them.
 */
export function AppPage(): ReactNode {
  const { cluster, origin, namespace, name } = useParams<{
    cluster: string;
    origin: string;
    namespace: string;
    name: string;
  }>();
  const setting = useAppsSwitch(cluster);
  const list = `${clusterPath(cluster ?? '')}/apps`;
  useDeclarePageFacts(trail({ label: 'Applications', to: list }, { label: name ?? '' }));
  if (setting.data?.enabled === false) return <AppsOff setting={setting.data} />;
  // A switch that could not be read leaves the page to answer for itself.
  if (setting.data === undefined && !setting.isError) return null;
  const known = originOf(origin);
  const key =
    known === undefined || namespace === undefined || name === undefined
      ? undefined
      : { origin: known, namespace, name };
  return <AppOn cluster={cluster ?? ''} appKey={key} name={name ?? ''} list={list} />;
}

function AppOn({
  cluster,
  appKey,
  name,
  list,
}: {
  cluster: string;
  appKey: AppKey | undefined;
  name: string;
  list: string;
}): ReactNode {
  const [namespaces] = useUrlList('namespace');
  const app = useApplication(cluster, appKey, namespaces);
  const detail = app.data?.state === 'ok' ? app.data.data : undefined;
  return (
    <section className="flex h-full min-h-0 flex-col" aria-label="Application" data-app-page="">
      <PageHeader
        back={<BackLink fallback={list} />}
        kind="Application"
        name={name}
        heading="h1"
        badges={detail === undefined ? null : <Badges detail={detail} />}
        actions={
          detail === undefined || appKey === undefined || (detail.actions ?? []).length === 0 ? null : (
            <AppActions
              cluster={cluster}
              appKey={appKey}
              namespaces={detail.app.namespaces}
              actions={detail.actions ?? []}
            />
          )
        }
      />
      <div id="panel" className="min-h-0 flex-1 overflow-auto p-3">
        {appKey === undefined ? (
          // An address no application can have (an origin the server does
          // not know): nothing is asked, and nothing is waited for.
          <StateNotice state="absent" title="No such application" reason={{ code: 'no_such_object', message: '' }} />
        ) : (
          <ValueView query={app} what="this application">
            {(d) => <Body detail={d} cluster={cluster} />}
          </ValueView>
        )}
      </div>
    </section>
  );
}

/** The header's badges: the aggregated health, the origin, the namespaces,
 *  and a dashed `partial` where a kind was not read. */
function Badges({ detail }: { detail: AppDetail }): ReactNode {
  const health = pageHealth(detail.health);
  const unread = detail.health.flatMap((check) => check.unread ?? []);
  const partial = [
    ...(detail.unread === undefined ? [] : [partsTitle(detail.unread)]),
    ...(detail.accessNote === undefined ? [] : [detail.accessNote]),
  ];
  return (
    <span className="flex flex-wrap items-center gap-2" data-app-health={health}>
      <HealthDot health={health} unread={unread} />
      <Pill neutral="muted" title={ORIGIN_TITLE[detail.app.origin]}>
        {detail.app.origin}
      </Pill>
      {detail.app.namespaces.map((namespace) => (
        <Pill key={namespace} neutral="muted">
          {namespace}
        </Pill>
      ))}
      {health === 'degraded' ? <Pill tone="warn">degraded</Pill> : null}
      {health === 'progressing' ? <Pill tone="info">progressing</Pill> : null}
      {health === 'stopped' ? <Pill neutral="muted">stopped</Pill> : null}
      {partial.length > 0 ? (
        <DetailTip text={partial.join('\n')}>
          <span data-partial="page" className="rounded-full border border-dashed border-muted px-2 text-2xs text-muted">
            partial
          </span>
        </DetailTip>
      ) : null}
    </span>
  );
}

function Body({ detail, cluster }: { detail: AppDetail; cluster: string }): ReactNode {
  return (
    <div className="grid grid-cols-1 gap-3 lg:grid-cols-3">
      <Card title="Components" name="components" wide>
        <Components detail={detail} cluster={cluster} />
      </Card>
      <div className="flex min-w-0 flex-col gap-3">
        <Card title="Health" name="health">
          <Health checks={detail.health} deployedAge={detail.app.deployedAge} />
        </Card>
        <Card title="Entry points" name="entries">
          <Entries detail={detail} />
        </Card>
        <Card title="Images" name="images">
          <Images components={detail.components} />
        </Card>
        <Card title="Usage" name="usage">
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-0.5 text-xs">
            <dt className="text-muted">CPU</dt>
            <dd data-usage="cpu">
              <Usage app={detail.app} part="cpu" />
            </dd>
            <dt className="text-muted">Memory</dt>
            <dd data-usage="memory">
              <Usage app={detail.app} part="memory" />
            </dd>
          </dl>
        </Card>
      </div>
    </div>
  );
}

function Card({
  title,
  name,
  wide = false,
  children,
}: {
  title: string;
  name: string;
  wide?: boolean;
  children: ReactNode;
}): ReactNode {
  return (
    <section
      data-app-card={name}
      aria-label={title}
      className={`flex min-w-0 flex-col gap-2 rounded-lg border border-line bg-panel p-3 ${
        wide ? 'self-start lg:col-span-2' : ''
      }`}
    >
      <h2 className="text-2xs font-semibold tracking-heading text-muted uppercase">{title}</h2>
      {children}
    </section>
  );
}

/* -------------------------------------------------------------------------- */
/* Components                                                                 */
/* -------------------------------------------------------------------------- */

/** The order the table lists kinds in: what runs, then what reaches it, then
 *  what it keeps, then what guards it. */
const KIND_ORDER = [
  'Deployment',
  'StatefulSet',
  'DaemonSet',
  'CronJob',
  'Job',
  'ReplicaSet',
  'Pod',
  'Cluster',
  'Service',
  'Ingress',
  'HTTPRoute',
  'PersistentVolumeClaim',
  'Secret',
  'Certificate',
  'NetworkPolicy',
];

function kindRank(kind: string): number {
  const at = KIND_ORDER.indexOf(kind);
  return at === -1 ? KIND_ORDER.length : at;
}

/** Short names where the full one would crowd a narrow column. */
const KIND_LABEL: Readonly<Record<string, string>> = { PersistentVolumeClaim: 'PVC' };

/** kubectl's short names, for a phone's narrow column; the kind in full on
 *  the hover. */
const KIND_SHORT: Readonly<Record<string, string>> = {
  Deployment: 'deploy',
  StatefulSet: 'sts',
  DaemonSet: 'ds',
  CronJob: 'cj',
  ReplicaSet: 'rs',
  Job: 'job',
  Pod: 'pod',
  Cluster: 'cluster',
  Service: 'svc',
  Ingress: 'ing',
  HTTPRoute: 'route',
  PersistentVolumeClaim: 'pvc',
  Secret: 'secret',
  Certificate: 'cert',
  NetworkPolicy: 'netpol',
};

function KindName({ kind }: { kind: string }): ReactNode {
  const short = KIND_SHORT[kind];
  const label = KIND_LABEL[kind] ?? kind;
  if (short === undefined) return label;
  return (
    <>
      <span className="sm:hidden">{short}</span>
      <span className="hidden sm:inline">{label}</span>
    </>
  );
}

function Components({ detail, cluster }: { detail: AppDetail; cluster: string }): ReactNode {
  const rows = [...detail.components].sort(
    (a, b) => kindRank(a.kind) - kindRank(b.kind) || a.namespace.localeCompare(b.namespace) || a.name.localeCompare(b.name),
  );
  const several = detail.app.namespaces.length > 1;
  const unread = (detail.unread ?? []).filter((part) => part.name === undefined);
  return (
    <div className="min-w-0 overflow-x-auto">
      <table className={`${TABLE} w-full table-fixed`} aria-label="Components">
        <thead>
          <tr className={HEAD_ROW}>
            <th scope="col" className={`${headCell()} w-1/4 sm:w-1/6`}>
              Kind
            </th>
            <th scope="col" className={`${headCell()} w-1/3 sm:w-1/4`}>
              Name
            </th>
            {several ? (
              <th scope="col" className={`${headCell()} hidden w-1/6 sm:table-cell`}>
                Namespace
              </th>
            ) : null}
            <th scope="col" className={headCell()}>
              Status
            </th>
            <th scope="col" className={`${headCell()} hidden w-1/6 sm:table-cell`}>
              Image
            </th>
          </tr>
        </thead>
        <tbody>
          {rows.map((c) => (
            <tr key={`${c.kind}/${c.namespace}/${c.name}`} className={ROW} data-component={`${c.kind}/${c.namespace}/${c.name}`}>
              <td className={`${bodyCell()} truncate text-muted`} title={c.kind}>
                <KindName kind={c.kind} />
              </td>
              <td className={bodyCell()}>
                <span className="flex min-w-0 items-center gap-1">
                  <ComponentName component={c} cluster={cluster} />
                  {c.sharedWith === undefined ? null : (
                    <Pill neutral="muted" title={c.sharedWith.map((k) => `${k.origin} ${k.namespace}/${k.name}`).join('\n')}>
                      shared
                    </Pill>
                  )}
                </span>
              </td>
              {several ? <td className={`${bodyCell()} hidden truncate text-muted sm:table-cell`}>{c.namespace}</td> : null}
              <td className={bodyCell()}>
                <Status component={c} />
              </td>
              <td
                className={`${bodyCell()} hidden truncate font-mono text-xs sm:table-cell`}
                title={(c.images ?? []).join('\n')}
              >
                {(c.images ?? []).join(', ') || '—'}
              </td>
            </tr>
          ))}
          {unread.map((part) => (
            <tr key={`unread/${part.kind}`} className={ROW} data-component-unread={part.kind}>
              <td className={`${bodyCell()} truncate text-muted`} title={part.kind}>
                <KindName kind={part.kind} />
              </td>
              <td className={bodyCell()}>
                <Unreadable parts={[part]} />
              </td>
              {several ? <td className={`${bodyCell()} hidden sm:table-cell`} /> : null}
              <td className={bodyCell()} />
              <td className={`${bodyCell()} hidden sm:table-cell`} />
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function ComponentName({ component: c, cluster }: { component: AppComponent; cluster: string }): ReactNode {
  if (c.resource === undefined) {
    return (
      <span className="min-w-0 truncate" title={c.name}>
        {c.name}
      </span>
    );
  }
  return (
    <Link
      to={objectPath({ cluster, kind: c.resource, namespace: c.namespace, name: c.name })}
      title={c.name}
      data-component-link=""
      className={`min-w-0 truncate rounded-xs text-accent underline-offset-2 hover:underline ${focusRing}`}
    >
      {c.name}
    </Link>
  );
}

const CHECK_TONE: Readonly<Record<string, string>> = { ok: 'ok', progressing: 'info', failing: 'bad' };

/** A workload's pods ready of wanted, and its rollout where it is not done;
 *  another kind's own reading. A Secret is its name, so a dash. */
function Status({ component: c }: { component: AppComponent }): ReactNode {
  const check = c.check;
  const pods =
    c.ready === undefined || c.desired === undefined ? null : (
      <Pill
        tone={c.pods === undefined ? (c.ready < c.desired ? 'warn' : 'ok') : CHECK_TONE[c.pods]}
        title={check === undefined || check.state === 'ok' ? undefined : (check.text ?? check.state)}
      >
        {c.ready}/{c.desired}
      </Pill>
    );
  // Beside pods already drawn in the same state, the rollout's word only
  // where there is room: on a phone the pods' pill says it, its text on the
  // hover.
  const said = pods !== null && check !== undefined && c.pods === check.state;
  const graded =
    check === undefined || (pods !== null && check.state === 'ok') ? null : (
      <span className={said ? 'hidden min-w-0 sm:inline-flex' : 'inline-flex min-w-0'}>
        <Pill tone={CHECK_TONE[check.state]} title={check.text}>
          {pods === null ? (check.text ?? check.state) : check.state}
        </Pill>
      </span>
    );
  const text = pods === null && graded === null ? (c.state ?? (c.hosts ?? []).join(', ')) : '';
  return (
    <span className="flex min-w-0 items-center gap-1 overflow-hidden" data-component-status="">
      {pods}
      {graded}
      {text === '' ? (pods === null && graded === null ? '—' : null) : (
        <span className="min-w-0 truncate text-muted" title={text}>
          {text}
        </span>
      )}
    </span>
  );
}

/* -------------------------------------------------------------------------- */
/* Health                                                                     */
/* -------------------------------------------------------------------------- */

const PART_LABEL: Readonly<Record<string, string>> = {
  pods: 'Pods',
  rollouts: 'Rollouts',
  certificates: 'Certificates',
  databases: 'Databases',
};

const PART_DOT: Readonly<Record<PartState, string>> = {
  ok: 'bg-ok',
  progressing: 'bg-accent',
  failing: 'bg-bad',
  stopped: 'bg-muted',
  unreadable: 'border-2 border-dashed border-muted',
  none: '',
};

function Health({ checks, deployedAge }: { checks: readonly AppCheck[]; deployedAge: string | undefined }): ReactNode {
  return (
    <dl className="grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-3 gap-y-1 text-xs">
      {checks.map((check) => {
        const state = partState(check);
        return (
          <div key={check.part} className="contents" data-part={check.part} data-part-state={state}>
            <dt className="text-muted">{PART_LABEL[check.part] ?? check.part}</dt>
            <dd className="flex min-w-0 items-center gap-1.5" title={partTitle(check)}>
              {state === 'none' ? null : (
                <span
                  role="img"
                  aria-label={state}
                  className={`inline-block size-2.5 shrink-0 rounded-full ${PART_DOT[state]}`}
                />
              )}
              <span className={`min-w-0 truncate ${state === 'unreadable' ? 'text-muted' : ''}`}>
                {partValue(check, state, deployedAge)}
              </span>
            </dd>
          </div>
        );
      })}
    </dl>
  );
}

/** A part in a few words: the pods ready of wanted, the last rollout's age,
 *  how many items are ok of how many; `unreadable` or a dash otherwise. */
function partValue(check: AppCheck, state: PartState, deployedAge: string | undefined): string {
  if (state === 'unreadable' && check.items.length === 0) return 'unreadable';
  if (state === 'none') return '—';
  if (check.part === 'pods') {
    let ready = 0;
    let desired = 0;
    for (const item of check.items) {
      const [r, d] = (item.text ?? '').split('/').map(Number);
      ready += r ?? 0;
      desired += d ?? 0;
    }
    return `${String(ready)}/${String(desired)}${state === 'unreadable' ? ' · unreadable' : ''}`;
  }
  const ok = check.items.filter((item) => item.state === 'ok').length;
  const counted = `${String(ok)}/${String(check.items.length)}`;
  const word = state === 'unreadable' ? ' · unreadable' : state === 'progressing' ? ' · progressing' : '';
  if (check.part === 'rollouts' && state === 'ok' && deployedAge !== undefined) return deployedAge;
  return counted + word;
}

/** The part's items, one per line, then what it could not be read from. */
function partTitle(check: AppCheck): string {
  const lines = check.items.map((item) => `${item.kind} ${item.name}: ${item.text ?? item.state}`);
  if ((check.unread ?? []).length > 0) lines.push(partsTitle(check.unread ?? []));
  return lines.join('\n');
}

function Unreadable({ parts }: { parts: readonly AppPart[] }): ReactNode {
  return (
    <span
      data-unreadable=""
      title={partsTitle(parts)}
      className="rounded-full border border-dashed border-muted px-2 text-2xs text-muted"
    >
      unreadable
    </span>
  );
}

/* -------------------------------------------------------------------------- */
/* Entry points, images                                                       */
/* -------------------------------------------------------------------------- */

function Entries({ detail }: { detail: AppDetail }): ReactNode {
  const unread = (detail.unread ?? []).filter((part) => ['Ingress', 'HTTPRoute', 'Service'].includes(part.kind));
  if (detail.entries.length === 0) {
    return unread.length > 0 ? <Unreadable parts={unread} /> : <p className="text-xs">—</p>;
  }
  return (
    <ul className="flex min-w-0 flex-col gap-0.5 text-xs">
      {detail.entries.map((entry) => {
        const href = externalHref(entry.href);
        const title = `${entry.kind} ${entry.name}`;
        return (
          <li key={`${entry.kind}/${entry.name}/${entry.text}`} className="min-w-0 truncate" data-entry={entry.kind}>
            {href === undefined ? (
              <span title={title}>{entry.text}</span>
            ) : (
              <a href={href} target="_blank" rel="noreferrer" title={title} className="text-accent hover:underline">
                {entry.text}
              </a>
            )}
          </li>
        );
      })}
      {unread.length > 0 ? (
        <li>
          <Unreadable parts={unread} />
        </li>
      ) : null}
    </ul>
  );
}

/** Each image once, with the workloads running it on its hover; then each
 *  chart once. */
function Images({ components }: { components: readonly AppComponent[] }): ReactNode {
  const images = new Map<string, string[]>();
  const charts = new Set<string>();
  for (const c of components) {
    for (const image of c.images ?? []) images.set(image, [...(images.get(image) ?? []), `${c.kind} ${c.name}`]);
    if (c.chart !== undefined) charts.add(c.chart);
  }
  if (images.size === 0 && charts.size === 0) return <p className="text-xs">—</p>;
  return (
    <ul className="flex min-w-0 flex-col gap-0.5 text-xs">
      {[...images].map(([image, users]) => (
        <li key={image} className="min-w-0 truncate font-mono" title={users.join('\n')} data-image={image}>
          {image}
        </li>
      ))}
      {[...charts].sort().map((chart) => (
        <li key={chart} className="flex min-w-0 items-center gap-1.5" data-chart={chart}>
          <Pill neutral="muted">chart</Pill>
          <span className="min-w-0 truncate">{chart}</span>
        </li>
      ))}
    </ul>
  );
}
