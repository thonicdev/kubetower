import { useQuery } from '@tanstack/react-query';
import { useState, type ReactNode } from 'react';
import { Link, useParams, useSearchParams } from 'react-router';
import {
  HEAD_ROW,
  ROW,
  TABLE,
  bodyCell,
  headCell,
  ListHead,
  Mark,
  OldAnswer,
  Pending,
  Pill,
  Tile,
  TileGrid,
  btnSecondary,
  focusRing,
  useDeclarePageFacts,
  type Level,
  type ListPart,
} from '@kubetower/ui';

import {
  daysWord,
  overviewQuery,
  passes,
  reasonWords,
  showOf,
  type Acme,
  type Certificate,
  type Issuer,
  type Overview,
  type Show,
} from './data';
import { ExpiryStrip, ProblemNotice, Seal, levelOf } from './parts';

/** Rows drawn at once; "Show more" adds as many again. */
export const PAGE_ROWS = 100;

/**
 * The Cert Manager page, at `/c/:cluster/x/certmanager`: **what expires in the
 * next 30 days**, then what is failing.
 *
 * A head whose counts filter (the one pressed is `?show=` in the address), the
 * next 90 days as a heat strip, then the list picked: certificates, each with a
 * seal whose ring is the days left, ACME orders and challenges in
 * trouble with their reason, or the issuers that are not ready.
 *
 * One read per scope, no interval: the page reads again on Refresh, or when it
 * is opened after a minute. Three answers stay three - not installed, refused
 * or unreadable, and empty.
 */
export function CertManager(): ReactNode {
  const { cluster = '' } = useParams<{ cluster: string }>();
  const [params, setParams] = useSearchParams();
  const scope = (params.get('ns') ?? '').trim();
  const show = showOf(params.get('show'));
  const focus = params.get('cert') ?? '';
  useDeclarePageFacts({ title: 'Cert Manager' });
  const overview = useQuery(overviewQuery(cluster, scope));

  const pick = (next: Show) =>
    setParams(
      (p) => {
        const out = new URLSearchParams(p);
        if (next === 'all') out.delete('show');
        else out.set('show', next);
        out.delete('cert');
        return out;
      },
      { replace: true },
    );

  const data = overview.data;
  return (
    <div className="flex flex-col gap-4 p-4">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          {data?.installed === true ? (
            <ListHead
              title="Cert Manager"
              noun="certificates"
              one="certificate"
              total={data.counts.total}
              floor={!data.complete}
              calm={parts(data).every((p) => p.count === 0) ? 'ready' : undefined}
              parts={parts(data)}
              picked={show === 'all' ? '' : show}
              onPick={(key) => pick(showOf(key))}
            />
          ) : (
            <h1 className="text-xl font-medium">Cert Manager</h1>
          )}
        </div>
        <button type="button" onClick={() => void overview.refetch()} disabled={overview.isFetching} className={btnSecondary}>
          {overview.isFetching ? 'Reading…' : 'Refresh'}
        </button>
      </div>
      {scope === '' && focus === '' ? null : (
        <p className="flex flex-wrap items-center gap-2 text-xs text-muted">
          {scope === '' ? null : (
            <>
              <Pill neutral="muted">{scope}</Pill>
              <Link to={`/c/${encodeURIComponent(cluster)}/x/certmanager`} className={`text-accent underline ${focusRing}`}>
                All namespaces
              </Link>
            </>
          )}
          {focus === '' ? null : (
            <>
              <span data-focus={focus}>Certificate {focus}</span>
              <button type="button" onClick={() => pick('all')} className={btnSecondary}>
                All
              </button>
            </>
          )}
        </p>
      )}

      <OldAnswer query={overview} />
      {data === undefined ? (
        overview.isError ? (
          <ProblemNotice error={overview.error} onRetry={() => void overview.refetch()} />
        ) : (
          <Pending what="cert-manager's certificates" />
        )
      ) : !data.installed ? (
        <div role="status" data-state="absent" className="rounded-lg border border-line bg-panel p-3 text-sm">
          <p className="font-medium" title={data.message}>
            cert-manager is not installed
          </p>
        </div>
      ) : (
        <Answer cluster={cluster} data={data} show={show} focus={focus} />
      )}
    </div>
  );
}

/** What is not calm, each a filter. A kind that was not read is said as one, never counted as none. */
function parts(data: Overview): ListPart[] {
  const c = data.counts;
  const section = (key: Show, read: boolean, label: string, count: number, unread: string): ListPart =>
    read ? { key, level: 'bad', label, count } : { key, level: 'unknown', label: unread, count: 1, all: true };
  return [
    { key: 'expired', level: 'bad', label: 'Expired', count: c.expired },
    { key: 'week', level: 'bad', label: '< 7 days', count: c.week },
    { key: 'notready', level: 'bad', label: 'Not ready', count: c.notReady },
    section('acme', data.acme.state === 'read', 'ACME failing', c.acmeFailing, 'ACME not read'),
    section('issuers', data.issuers.state === 'read', 'Issuers broken', c.issuersBroken, 'Issuers not read'),
    { key: 'month', level: 'warn', label: '< 30 days', count: c.month },
    { key: 'overdue', level: 'warn', label: 'Renewal late', count: c.renewalOverdue },
  ];
}

function Answer({
  cluster,
  data,
  show,
  focus,
}: {
  cluster: string;
  data: Overview;
  show: Show;
  focus: string;
}): ReactNode {
  return (
    <>
      {data.notes.length === 0 ? null : (
        <div role="status" data-state="narrowed" className="flex flex-col gap-0.5 text-xs text-warn">
          {data.notes.map((note) => (
            <p key={note}>{note}</p>
          ))}
        </div>
      )}

      <section aria-label="At a glance" className="rounded-lg border border-line bg-panel px-3 pt-2 pb-1">
        <ExpiryStrip strip={data.strip} now={data.now} />
      </section>

      {show === 'acme' ? (
        <AcmeSection cluster={cluster} data={data} />
      ) : show === 'issuers' ? (
        <IssuerSection data={data} />
      ) : (
        <Certificates cluster={cluster} data={data} show={show} focus={focus} />
      )}
    </>
  );
}

function objectHref(cluster: string, kind: string, namespace: string, name: string): string {
  return `/c/${encodeURIComponent(cluster)}/${kind}/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`;
}

const CERTIFICATES = 'certificates.cert-manager.io';

/** The certificates the filter picked, soonest first, a page of rows at a time. */
export function Certificates({ cluster, data, show, focus }: { cluster: string; data: Overview; show: Show; focus: string }): ReactNode {
  const [limit, setLimit] = useState(PAGE_ROWS);
  const rows = data.certificates.filter((c) => passes(c, show) && (focus === '' || `${c.namespace}/${c.name}` === focus));
  if (data.counts.total === 0) {
    return (
      <div role="status" data-state="empty" className="rounded-lg border border-line bg-panel p-3 text-sm">
        <p className="font-medium">No certificate{data.namespace === '' ? '' : ` in ${data.namespace}`}</p>
      </div>
    );
  }
  if (rows.length === 0) {
    return (
      <p data-state="none-match" className="text-xs text-muted">
        No match
      </p>
    );
  }
  const drawn = rows.slice(0, limit);
  return (
    <section aria-label="Certificates" className="flex flex-col gap-2">
      <div className="@container overflow-x-auto rounded-lg border border-line">
        <table className={`${TABLE} w-full`} data-rows={String(drawn.length)}>
          <thead className="bg-panel">
            <tr className={HEAD_ROW}>
              <th className={`${headCell()} sm:max-w-0 sm:truncate`}>Certificate</th>
              <th className={headCell()}>Expires</th>
              <th className={`${headCell()} ${COLUMN}`}>State</th>
              <th className={`${headCell()} ${COLUMN}`}>Issuer</th>
              <th className={`${headCell()} ${ROOM} w-full`}>Names</th>
            </tr>
          </thead>
          <tbody>
            {drawn.map((c) => (
              <Row key={`${c.namespace}/${c.name}`} cluster={cluster} c={c} />
            ))}
          </tbody>
        </table>
      </div>
      <p
        className="flex items-center gap-2 text-xs text-muted"
        title={data.shown < data.counts.total ? `The first ${String(data.shown)} of ${String(data.counts.total)} read, alarms first` : undefined}
      >
        {String(drawn.length)} of {String(rows.length)}
        {drawn.length < rows.length ? (
          <button type="button" data-more="" onClick={() => setLimit((n) => n + PAGE_ROWS)} className={btnSecondary}>
            Show {String(Math.min(PAGE_ROWS, rows.length - drawn.length))} more
          </button>
        ) : null}
      </p>
    </section>
  );
}

/** The names take what the table has left, where that is some of it. */
const ROOM = 'hidden @wide:table-cell';

/** On a phone the table is the name and the days left, with nothing to scroll to. */
const COLUMN = 'hidden @xl:table-cell';

/** An issuer of the whole cluster is told from one of the namespace. */
const issuerOf = (c: Certificate): ReactNode => (
  <>
    {c.issuerKind === 'ClusterIssuer' ? (
      <>
        cluster/
        <wbr />
      </>
    ) : null}
    {c.issuerName}
  </>
);

/** An issuer takes its own width up to a cap, then breaks. */
const ISSUER = 'block w-max max-w-36 whitespace-normal wrap-anywhere @wide:max-w-56';

function Row({ cluster, c }: { cluster: string; c: Certificate }): ReactNode {
  const names = c.dnsNames.join(', ') + (c.moreNames > 0 ? ` +${String(c.moreNames)}` : '');
  const level = levelOf(c);
  return (
    <tr data-level={level} data-cert={`${c.namespace}/${c.name}`} data-band={c.band} className={ROW}>
      {/* The namespace goes under a name that may break, so that the columns beside
          it are on the screen, and its heading asks for no width; where the DNS
          names have no room of their own, they are on hover and on the
          certificate's page. */}
      <td className={`${bodyCell()} min-w-16 max-sm:min-w-36 @max-3xs:min-w-20 whitespace-normal wrap-anywhere`}>
        <span className="flex items-center gap-2.5 @max-3xs:flex-col @max-3xs:items-start @max-3xs:gap-1">
          <Seal days={c.daysLeft} level={level} />
          <span className="block min-w-0 @wide:w-max @wide:max-w-56 @7xl:max-w-96">
            <Link data-name="" to={objectHref(cluster, CERTIFICATES, c.namespace, c.name)} title={names === '' ? undefined : names} className={`text-fg hover:underline ${focusRing}`}>
              {c.name}
            </Link>
            <span className="block text-muted @wide:ml-1.5 @wide:inline">{c.namespace}</span>
            {/* On a phone the issuer and the state are under the name, not past the edge. */}
            <span className="block text-2xs text-muted @xl:hidden" data-narrow="issuer">
              {issuerOf(c)}
            </span>
            <span className="block text-xs text-fg @xl:hidden" data-narrow-state="">
              <State c={c} level={level} small />
            </span>
          </span>
        </span>
      </td>
      <td className={`${bodyCell()} max-sm:min-w-36 @max-3xs:min-w-28`} title={c.notAfter === '' ? 'Never issued' : `Not after ${c.notAfter}`}>
        <div data-days={c.daysLeft === null ? 'none' : String(c.daysLeft)}>
          <span className={`block tabular-nums sm:whitespace-nowrap max-sm:whitespace-normal ${level === 'ok' || c.daysLeft === null ? 'text-muted' : 'font-semibold'}`}>{daysWord(c)}</span>
        </div>
      </td>
      <td className={`${bodyCell()} ${COLUMN}`}>
        <State c={c} level={level} />
      </td>
      <td className={`${bodyCell()} ${COLUMN} text-muted`}>
        <span data-name="" className={ISSUER}>
          {issuerOf(c)}
        </span>
      </td>
      <td className={`${bodyCell()} ${ROOM} max-w-0 truncate text-muted`} title={names}>
        {names}
      </td>
    </tr>
  );
}

/** What is wrong with it, in words after one mark; of one that is ready and far from its end, nothing. */
function State({ c, level, small = false }: { c: Certificate; level: Level; small?: boolean }): ReactNode {
  const said = [
    ...(c.band === 'expired' ? [{ key: 'expired', word: 'Expired', title: c.message }] : c.ready === 'True' ? [] : [{ key: 'ready', word: c.reason === '' ? 'Not ready' : reasonWords(c.reason), title: c.message }]),
    ...(c.renewalOverdue ? [{ key: 'late', word: 'Renewal late', title: `Renewal was due ${c.renewalTime}` }] : []),
  ];
  if (said.length === 0) return null;
  return (
    <span className="flex items-start gap-1.5" data-troubles={said.length}>
      <span className={`flex shrink-0 items-center ${small ? 'h-4' : 'h-5'}`}>
        <Mark level={level} size={11} />
      </span>
      <span>
        {said.map((t, i) => (
          <span key={t.key} title={t.title === '' ? undefined : t.title}>
            {i === 0 ? '' : ' · '}
            {t.word}
          </span>
        ))}
      </span>
    </span>
  );
}

function SectionNotice({ state, message }: { state: string; message: string | undefined }): ReactNode {
  return (
    <div role="status" data-state={state} className="rounded-lg border border-line bg-panel p-3 text-sm">
      <p className={`font-medium ${state === 'refused' ? 'text-warn' : state === 'failed' ? 'text-bad' : ''}`} title={message}>
        {state === 'refused' ? 'Refused' : state === 'failed' ? 'Could not read' : 'Not installed'}
      </p>
    </div>
  );
}

function AcmeSection({ cluster, data }: { cluster: string; data: Overview }): ReactNode {
  const s = data.acme;
  if (s.state !== 'read') return <SectionNotice state={s.state} message={s.message} />;
  if (s.items.length === 0) {
    return (
      <p role="status" data-state="empty" className="text-xs text-muted">
        None failing
      </p>
    );
  }
  return (
    <section aria-label="ACME failing" className="flex flex-col gap-2">
      {s.items.slice(0, PAGE_ROWS).map((a: Acme) => (
        <div key={`${a.kind}/${a.namespace}/${a.name}`} data-acme={a.kind} className="rounded-lg border border-l-3 border-line border-l-bad bg-panel px-3 py-2 text-xs">
          <p className="flex flex-wrap items-center gap-1.5">
            <Pill tone="bad">{a.kind}</Pill>
            {a.type === '' ? null : <Pill>{a.type}</Pill>}
            <Link
              to={objectHref(cluster, a.kind === 'Order' ? 'orders.acme.cert-manager.io' : 'challenges.acme.cert-manager.io', a.namespace, a.name)}
              className={`text-sm text-fg hover:underline ${focusRing}`}
            >
              {a.dnsName === '' ? a.name : a.dnsName}
            </Link>
            <span className="text-muted">
              {a.namespace}
              {a.certificate === '' ? '' : ` · for ${a.certificate}`} · {a.state === '' ? 'no state' : a.state}
            </span>
          </p>
          {a.reason === '' ? null : <p className="mt-1 break-words text-muted">{reasonWords(a.reason)}</p>}
        </div>
      ))}
      {s.items.length > PAGE_ROWS ? <p className="text-xs text-muted">and {String(s.items.length - PAGE_ROWS)} more</p> : null}
    </section>
  );
}

function IssuerSection({ data }: { data: Overview }): ReactNode {
  const s = data.issuers;
  const broken = s.items.filter((i) => i.broken);
  return (
    <section aria-label="Issuers" className="flex flex-col gap-2">
      {s.state === 'read' ? null : <SectionNotice state={s.state} message={s.message} />}
      {broken.length === 0 ? (
        s.state === 'read' ? (
          <p role="status" data-state="empty" className="text-xs text-muted">
            All ready · {String(s.total)}
          </p>
        ) : null
      ) : (
        <TileGrid label="Broken issuers">
          {broken.slice(0, PAGE_ROWS).map((i: Issuer) => (
            <Tile
              key={`${i.kind}/${i.namespace ?? ''}/${i.name}`}
              data-issuer={i.name}
              title={i.name}
              tone="bad"
              badges={
                <>
                  <Pill tone="bad">{i.reason === '' ? 'Not ready' : reasonWords(i.reason)}</Pill>
                  <Pill>{i.type === '' ? '?' : i.type}</Pill>
                </>
              }
              detail={i.kind === 'ClusterIssuer' ? 'ClusterIssuer' : `Issuer · ${i.namespace ?? ''}`}
            >
              <p className="text-xs break-words text-muted">{i.message === '' ? 'No message.' : i.message}</p>
            </Tile>
          ))}
        </TileGrid>
      )}
    </section>
  );
}

