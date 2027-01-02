import { useQuery } from '@tanstack/react-query';
import { useMemo, useRef, useState, type ReactNode } from 'react';
import { Link, useParams, useSearchParams } from 'react-router';
import {
  ExternalLink,
  Failure,
  HEAD_ROW,
  PageHeader,
  Pending,
  ROW,
  TABLE,
  WayBack,
  bodyCell,
  RefreshButton,
  focusRing,
  headCell,
  useDeclarePageFacts,
  Tabs,
  tabPanel,
  PhoneList,
  PhoneRow,
  usePhone,
  Breakable,
} from '@kubetower/ui';

import {
  ago,
  detailQuery,
  filterCves,
  n,
  objectHref,
  pageHref,
  pageOf,
  total,
  type Check,
  type Cve,
  type Detail,
  type ExposedSecret,
  type Severity,
  type Source,
  type SourceKind,
  type WorkloadRef,
} from './data';
import { PolicyResults } from './PoliciesView';
import { PackagePath, Pager, SEV, SevBar, SevChip, SevCounts, SevLine, SourcePills, levelOf, sourceState, widthFor, wraps } from './parts';
import { SbomTab } from './SbomTab';

/**
 * One workload, at `/c/:cluster/x/security/:namespace/:kind/:name`: its
 * containers and images, then three tabs - the CVEs (50 at a time, filtered by
 * severity and by whether a fix exists), the failed config checks, and the
 * exposed secrets (rule, category, severity, file; never the match).
 */

const TABS = ['cve', 'config', 'secrets', 'policies', 'sbom'] as const;
type TabKey = (typeof TABS)[number];

export function WorkloadPage(): ReactNode {
  const { cluster = '', namespace = '', kind = '', name = '' } = useParams<{ cluster: string; namespace: string; kind: string; name: string }>();
  const ref: WorkloadRef = useMemo(() => ({ namespace, kind, name }), [namespace, kind, name]);
  useDeclarePageFacts({ title: `Security · ${name}` });
  const query = useQuery(detailQuery(cluster, ref));
  const data = query.data;
  const open = objectHref(cluster, ref);

  return (
    <div className="flex flex-col gap-4 p-4" data-security-workload="" aria-busy={query.isFetching}>
      <PageHeader
        heading="h1"
        extra
        back={<WayBack fallback={pageHref(cluster)} />}
        kind={kind}
        name={name}
        namespace={namespace}
        cluster={cluster}
        badges={data === undefined ? null : <SourcePills sources={data.sources} />}
        actions={
        <span className="flex items-center gap-2 max-sm:w-full">
          {open === undefined ? null : (
            <Link to={open} className={`text-xs text-accent hover:underline ${focusRing}`}>
              Open
            </Link>
          )}
          <RefreshButton reading={query.isFetching} onRefresh={() => void query.refetch()} />
        </span>
        }
        // On a phone the buttons go under the name, which has the width to itself.
        className="max-sm:flex-wrap [&_[data-header-context]]:overflow-visible [&_[data-header-context]]:whitespace-normal [&_[data-header-context]]:wrap-anywhere"
      />
      {data === undefined ? (
        query.isError ? (
          <Failure error={query.error} onRetry={() => void query.refetch()} />
        ) : (
          <Pending what="this workload's reports" />
        )
      ) : (
        <>
          {query.isError ? <Failure error={query.error} onRetry={() => void query.refetch()} /> : null}
          <Body detail={data} cluster={cluster} />
        </>
      )}
    </div>
  );
}

function Body({ detail, cluster }: { detail: Detail; cluster: string }): ReactNode {
  const [params, setParams] = useSearchParams();
  const raw = params.get('tab') ?? 'cve';
  const tab: TabKey = (TABS as readonly string[]).includes(raw) ? (raw as TabKey) : 'cve';
  const pick = (t: TabKey) =>
    setParams(
      (p) => {
        const out = new URLSearchParams(p);
        if (t === 'cve') out.delete('tab');
        else out.set('tab', t);
        return out;
      },
      { replace: true },
    );
  const source = (kind: SourceKind) => detail.sources.find((s) => s.kind === kind);
  // The SBOM's count is known once its tab reads it: none is drawn before.
  const labels: Readonly<Record<TabKey, { label: string; count?: number }>> = {
    cve: { label: 'CVE', count: detail.cvesTotal },
    config: { label: 'Config', count: detail.checks.length },
    secrets: { label: 'Secrets', count: detail.secrets.length },
    policies: { label: 'Policies', count: detail.policies?.total ?? 0 },
    sbom: { label: 'SBOM' },
  };
  // The Policies tab only where a policy engine answered.
  const tabs = TABS.filter((t) => t !== 'policies' || detail.policies !== undefined);

  return (
    <div className="flex flex-col gap-4">
      <Head detail={detail} />
      <Tabs id="security-workload" label="Findings" tabs={tabs.map((t) => ({ key: t, ...labels[t] }))} value={tab} onPick={pick} />
      <div {...tabPanel('security-workload', tab)}>
        {tab === 'cve' ? (
          <CveTab detail={detail} source={source('vulnerabilityreports')} />
        ) : tab === 'policies' ? (
          detail.policies === undefined ? null : (
            <>
              <SourcePills sources={detail.policies.sources.filter((s) => s.state !== 'absent')} />
              <div className="mt-3">
                <PolicyResults results={detail.policies.results} total={detail.policies.total} showPolicy />
              </div>
            </>
          )
        ) : tab === 'sbom' ? (
          <SbomTab cluster={cluster} workload={detail.workload} signature={detail.signature} />
        ) : tab === 'config' ? (
          <ConfigTab checks={detail.checks} source={source('configauditreports')} />
        ) : (
          <SecretsTab secrets={detail.secrets} source={source('exposedsecretreports')} />
        )}
      </div>
    </div>
  );
}

/**
 * An image under the width of a computer: as wide as one line of it, up to the
 * most its cell may take (that `max-w`, less the padding). Left to the table, a
 * name that may break anywhere gives its room to the other columns.
 */
const IMAGE = 'max-xl:block max-xl:w-max max-xl:min-w-full max-md:max-w-92 md:max-xl:max-w-[min(--spacing(92),calc(100cqw_-_--spacing(139.75)))]';

/** The containers, their images and OS, the scan, and how it is reached. */
function Head({ detail }: { detail: Detail }): ReactNode {
  const listRef = useRef<HTMLDivElement>(null);
  const phone = usePhone(listRef);
  const max = Math.max(0, ...detail.containers.map((c) => total(c.counts)));
  // The containers and the images share a line: the longer the names of the first, the sooner the second wrap.
  const whole = Math.min(44, 62 - Math.min(32, Math.max(0, ...detail.containers.map((c) => c.container.length))));
  return (
    <section aria-label="Containers" className="flex min-w-0 flex-col gap-2 rounded-lg border border-line bg-panel px-3.5 py-3">
      <div className="flex flex-wrap items-center gap-2 text-xs" data-exposure="">
        {detail.exposure.length === 0 ? (
          <span className="text-muted">not exposed</span>
        ) : (
          detail.exposure.map((e) => (
            <span key={e} className="rounded-full border border-warn/50 px-2 text-2xs text-warn">
              {e}
            </span>
          ))
        )}
      </div>
      <div ref={listRef} className="min-w-0">
        {phone ? (
          <ContainerList detail={detail} max={max} />
        ) : (
          <div className="@container min-w-0 overflow-x-auto">
            <table className={`${TABLE} w-full`} data-containers="">
              <thead>
                <tr className={HEAD_ROW}>
                  <th className={`${headCell()} ${widthFor(detail.containers.map((c) => c.container), 'w-32')}`}>Container</th>
                  <th className={headCell()}>Image</th>
                  <th className={`${headCell()} w-36`}>OS</th>
                  <th className={`${headCell()} w-40`}>Severity</th>
                  <th className={`${headCell()} w-40 text-right`} title="Critical · High · Medium · Low">
                    C · H · M · L
                  </th>
                  <th className={`${headCell()} w-16 text-right`}>Scan</th>
                </tr>
              </thead>
              <tbody>
                {detail.containers.map((c) => (
                  <tr key={c.container} data-row-key={c.container} className={ROW} data-container={c.container}>
                    <td className={`${bodyCell(true)} ${wraps(c.container)}`}>{c.container}</td>
                    <td className={`${bodyCell(true)} max-w-96 ${wraps(c.image, whole)} text-xs md:max-w-[min(--spacing(96),calc(100cqw_-_--spacing(135.75)))]`} title={c.image}>
                      <span className={IMAGE}>{c.image}</span>
                    </td>
                    <td className={`${bodyCell(true)} text-xs`}>
                      <span className="text-muted">{c.os ?? '—'}</span>
                        <Eosl past={c.eosl === true} />
                    </td>
                    <td className={bodyCell(true)}>
                      {c.scanned === undefined ? (
                        <span data-unscanned="" className="text-xs text-muted" title="No vulnerability report covers this container">
                          not scanned
                        </span>
                      ) : total(c.counts) === 0 ? (
                        <span data-clean="" className="text-xs text-ok">
                          clean
                        </span>
                      ) : (
                        <SevBar counts={c.counts} scale={Math.log1p(total(c.counts)) / Math.log1p(max)} />
                      )}
                    </td>
                    <td className={`${bodyCell(true)} text-right text-xs`}>{c.scanned === undefined ? <span className="text-muted">—</span> : <SevCounts counts={c.counts} />}</td>
                    <td className={`${bodyCell(true)} text-right text-xs tabular-nums text-muted`} title={c.scanned}>
                      {c.scanned === undefined ? '—' : ago(c.scanned, detail.read)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </section>
  );
}

function Eosl({ past }: { past: boolean }): ReactNode {
  return past ? (
    <span data-eosl="" title="The OS is past its end of service: no more fixes" className="ml-1.5 rounded-full border border-bad/50 px-1.5 text-2xs text-bad">
      EOSL
    </span>
  ) : null;
}

/** The containers on a phone. */
function ContainerList({ detail, max }: { detail: Detail; max: number }): ReactNode {
  return (
    <PhoneList label="Containers" bare>
      {detail.containers.map((c) => (
        <PhoneRow bare key={c.container} rowKey={c.container} data-container={c.container} name={c.container}>
          <span className="wrap-anywhere text-muted">
            <Breakable text={c.image} />
          </span>
          {c.scanned === undefined ? (
            <span data-unscanned="" className="text-muted" title="No vulnerability report covers this container">
              not scanned
            </span>
          ) : total(c.counts) === 0 ? (
            <span data-clean="" className="text-ok">
              clean
            </span>
          ) : (
            <SevLine counts={c.counts} scale={Math.log1p(total(c.counts)) / Math.log1p(max)} />
          )}
          <span className="flex justify-between gap-3 text-muted">
            <span>
              {c.os ?? '—'}
              <Eosl past={c.eosl === true} />
            </span>
            {c.scanned === undefined ? null : <span title={c.scanned}>{ago(c.scanned, detail.read)}</span>}
          </span>
        </PhoneRow>
      ))}
    </PhoneList>
  );
}

/** A tab whose source was not read draws its state, never an empty list. */
function Unread({ source }: { source: Source | undefined }): ReactNode {
  if (source === undefined) return <p className="text-xs text-muted">—</p>;
  const state = sourceState(source);
  if (state === 'read' || state === 'partial') return null;
  return (
    <p data-unread={state} title={source.note} className={`text-xs ${state === 'unreadable' ? 'text-bad' : state === 'denied' ? 'text-warn' : 'text-muted'}`}>
      {state}
    </p>
  );
}

const readable = (s: Source | undefined) => s !== undefined && s.state === 'read';

const SEVERITIES: readonly Severity[] = ['CRITICAL', 'HIGH', 'MEDIUM', 'LOW', 'UNKNOWN'];

function CveTab({ detail, source }: { detail: Detail; source: Source | undefined }): ReactNode {
  const listRef = useRef<HTMLDivElement>(null);
  const phone = usePhone(listRef);
  const [severity, setSeverity] = useState<Severity | ''>('');
  const [fixable, setFixable] = useState(false);
  const [at, setAt] = useState(0);
  const filtered = useMemo(() => filterCves(detail.cves, { severity, fixable }), [detail.cves, severity, fixable]);
  const { rows, page, pages } = useMemo(() => pageOf(filtered, at), [filtered, at]);
  if (!readable(source)) return <Unread source={source} />;
  // A container's name too long for its column takes what the set widths leave before it breaks.
  const room = (width: string): string => widthFor(rows.map((c) => c.container), width, 28);
  const unscanned = detail.containers.every((c) => c.scanned === undefined);
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2 text-xs">
        <div role="group" aria-label="Severity" className="flex flex-wrap gap-1">
          {SEVERITIES.map((s) => {
            const l = levelOf(s);
            const on = severity === s;
            return (
              <button
                key={s}
                type="button"
                data-sev-filter={l}
                aria-pressed={on}
                onClick={() => {
                  setSeverity(on ? '' : s);
                  setAt(0);
                }}
                className={`rounded-full border px-2 py-0.5 ${on ? 'border-accent bg-panel-2' : 'border-line hover:bg-panel-2'} ${focusRing}`}
              >
                <span className={SEV[l].text}>{SEV[l].label}</span>
              </button>
            );
          })}
        </div>
        <label className="flex items-center gap-1.5">
          <input
            type="checkbox"
            data-fixable=""
            checked={fixable}
            onChange={(e) => {
              setFixable(e.target.checked);
              setAt(0);
            }}
          />
          Fixable only
        </label>
        {detail.cvesTotal > detail.cves.length ? (
          <span data-cut="" className="rounded-full border border-warn/45 px-2 text-2xs text-warn" title={`The ${n(detail.cves.length)} worst of ${n(detail.cvesTotal)}`}>
            {n(detail.cves.length)} / {n(detail.cvesTotal)}
          </span>
        ) : null}
        <span className="ml-auto">
          <Pager page={page} pages={pages} count={filtered.length} onPage={setAt} />
        </span>
      </div>
      {rows.length === 0 ? (
        <p className="text-xs text-muted" data-none="">
          {unscanned ? 'not scanned' : 'None'}
        </p>
      ) : (
        <div ref={listRef} className="min-w-0">
          {phone ? (
            <CveList rows={rows} />
          ) : (
            <div className="@container min-w-0 overflow-x-auto">
              <table className={`${TABLE} w-full`} data-cves="">
                <thead>
                  <tr className={HEAD_ROW}>
                    <th className={`${headCell()} ${room('w-40')}`}>ID</th>
                    <th className={`${headCell()} ${room('w-24')}`}>Severity</th>
                    <th className={`${headCell()} w-14 text-right`}>Score</th>
                    <th className={headCell()}>Package</th>
                    <th className={headCell()}>Installed</th>
                    <th className={headCell()}>Fixed</th>
                    <th className={`${headCell()} ${room('w-28')}`}>Container</th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map((c) => (
                    <CveRow key={`${c.container}/${c.id}/${c.pkg}/${c.installed}`} c={c} />
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}
    </div>
  );
}

/** The vulnerabilities on a phone. */
function CveList({ rows }: { rows: readonly Cve[] }): ReactNode {
  return (
    <PhoneList label="Vulnerabilities" bare>
      {rows.map((c) => (
        <PhoneRow
          bare
          key={`${c.container}/${c.id}/${c.pkg}/${c.installed}`}
          rowKey={`${c.container}/${c.id}/${c.pkg}/${c.installed}`}
          data-cve-row={c.id}
          name={
            <span className="font-mono text-xs">
              <ExternalLink href={c.link}>{c.id}</ExternalLink>
            </span>
          }
          end={
            <>
              <SevChip severity={c.severity} />
              <span className="min-w-6 text-right tabular-nums">{c.score === undefined ? '—' : c.score.toFixed(1)}</span>
            </>
          }
        >
          <span className="flex items-baseline justify-between gap-3">
            <span className="min-w-0 wrap-anywhere">{c.pkg}</span>
            <span className="max-w-1/2 text-right wrap-anywhere text-muted">{c.container}</span>
          </span>
          <span className="font-mono wrap-anywhere text-muted">
            {c.installed} → <span className={c.fixed === '' ? 'text-muted' : 'text-ok'}>{c.fixed === '' ? '—' : c.fixed}</span>
          </span>
        </PhoneRow>
      ))}
    </PhoneList>
  );
}

function CveRow({ c }: { c: Cve }): ReactNode {
  return (
    <tr className={ROW} data-row-key={`${c.container}/${c.id}/${c.pkg}/${c.installed}`} data-cve-row={c.id} title={c.title}>
      <td className={`${bodyCell(true)} font-mono text-xs`}>
        <ExternalLink href={c.link}>{c.id}</ExternalLink>
      </td>
      <td className={bodyCell(true)}>
        <SevChip severity={c.severity} />
      </td>
      <td className={`${bodyCell(true)} text-right text-xs tabular-nums`}>{c.score === undefined ? '—' : c.score.toFixed(1)}</td>
      <td className={`${bodyCell(true)} max-w-56 ${wraps(c.pkg, 28)} text-xs md:max-w-[min(--spacing(56),calc(50cqw_-_--spacing(57.625)))]`} title={c.pkg}>
        <PackagePath path={c.pkg} whole={28} />
      </td>
      <td className={`${bodyCell(true)} max-w-40 ${wraps(c.installed, 20)} font-mono text-xs md:max-w-[min(--spacing(40),calc(25cqw_-_--spacing(16.812)))] text-muted`} title={c.installed}>
        {c.installed}
      </td>
      <td className={`${bodyCell(true)} max-w-40 ${wraps(c.fixed, 20)} font-mono text-xs md:max-w-[min(--spacing(40),calc(25cqw_-_--spacing(16.812)))] ${c.fixed === '' ? 'text-muted' : 'text-ok'}`} title={c.fixed}>
        {c.fixed === '' ? '—' : c.fixed}
      </td>
      <td className={`${bodyCell(true)} ${wraps(c.container, 28)} text-xs text-muted`}>{c.container}</td>
    </tr>
  );
}

/** The failed checks on a phone. */
function CheckList({ checks }: { checks: readonly Check[] }): ReactNode {
  return (
    <PhoneList label="Checks" bare>
      {checks.map((c, i) => (
        <PhoneRow bare key={`${c.id}/${String(i)}`} rowKey={`${c.id}/${String(i)}`} data-check={c.id} name={c.title} end={<SevChip severity={c.severity} />}>
          <span className="flex flex-wrap justify-between gap-x-3 text-muted">
            <span className="font-mono">{c.id}</span>
            <span>{c.category ?? '—'}</span>
          </span>
        </PhoneRow>
      ))}
    </PhoneList>
  );
}

function ConfigTab({ checks, source }: { checks: readonly Check[]; source: Source | undefined }): ReactNode {
  const listRef = useRef<HTMLDivElement>(null);
  const phone = usePhone(listRef);
  if (!readable(source)) return <Unread source={source} />;
  if (checks.length === 0) return <p className="text-xs text-muted" data-none="">None</p>;
  return (
    <div ref={listRef} className="min-w-0">
      {phone ? (
        <CheckList checks={checks} />
      ) : (
        <div className="min-w-0 overflow-x-auto">
          <table className={`${TABLE} w-full`} data-checks="">
            <thead>
              <tr className={HEAD_ROW}>
                <th className={`${headCell()} w-24`}>Severity</th>
                <th className={`${headCell()} w-28`}>ID</th>
                <th className={headCell()}>Check</th>
                <th className={`${headCell()} w-40`}>Category</th>
              </tr>
            </thead>
            <tbody>
              {checks.map((c, i) => (
                <tr key={`${c.id}/${String(i)}`} data-row-key={`${c.id}/${String(i)}`} className={ROW} data-check={c.id}>
                  <td className={bodyCell(true)}>
                    <SevChip severity={c.severity} />
                  </td>
                  <td className={`${bodyCell(true)} font-mono text-xs`}>{c.id}</td>
                  <td className={`${bodyCell(true)} truncate text-xs`} title={c.title}>
                    {c.title}
                  </td>
                  <td className={`${bodyCell(true)} text-xs text-muted`}>{c.category ?? '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}

/** The exposed secrets on a phone: the rule and the file, never the value. */
function SecretList({ secrets }: { secrets: readonly ExposedSecret[] }): ReactNode {
  return (
    <PhoneList label="Exposed secrets" bare>
      {secrets.map((s, i) => (
        <PhoneRow bare key={`${s.rule}/${s.target}/${String(i)}`} rowKey={`${s.rule}/${s.target}/${String(i)}`} data-secret={s.rule} name={s.rule} end={<SevChip severity={s.severity} />}>
          <span className="font-mono wrap-anywhere">
            <Breakable text={s.target} />
          </span>
          <span className="text-muted">{s.category}</span>
        </PhoneRow>
      ))}
    </PhoneList>
  );
}

function SecretsTab({ secrets, source }: { secrets: readonly ExposedSecret[]; source: Source | undefined }): ReactNode {
  const listRef = useRef<HTMLDivElement>(null);
  const phone = usePhone(listRef);
  if (!readable(source)) return <Unread source={source} />;
  if (secrets.length === 0) return <p className="text-xs text-muted" data-none="">None</p>;
  return (
    <div ref={listRef} className="min-w-0">
      {phone ? (
        <SecretList secrets={secrets} />
      ) : (
        <div className="min-w-0 overflow-x-auto">
          <table className={`${TABLE} w-full`} data-secrets="">
            <thead>
              <tr className={HEAD_ROW}>
                <th className={headCell()}>Rule</th>
                <th className={`${headCell()} w-40`}>Category</th>
                <th className={`${headCell()} w-24`}>Severity</th>
                <th className={headCell()}>File</th>
              </tr>
            </thead>
            <tbody>
              {secrets.map((s, i) => (
                <tr key={`${s.rule}/${s.target}/${String(i)}`} data-row-key={`${s.rule}/${s.target}/${String(i)}`} className={ROW} data-secret={s.rule}>
                  <td className={`${bodyCell(true)} wrap text-xs`} title={s.title}>
                    <Breakable text={s.rule} />
                  </td>
                  <td className={`${bodyCell(true)} text-xs text-muted`}>{s.category}</td>
                  <td className={bodyCell(true)}>
                    <SevChip severity={s.severity} />
                  </td>
                  <td className={`${bodyCell(true)} wrap font-mono text-xs`}>
                    <Breakable text={s.target} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
