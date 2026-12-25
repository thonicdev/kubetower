import { useState, type ReactNode } from 'react';
import { useInfiniteQuery } from '@tanstack/react-query';
import { CopyButton, ExtraSettingsLink, Pending, Pill, btnSecondary, focusRing, formatInstant } from '@kubetower/ui';

import { KafkaProblem, messagesQuery, type Ask, type Message, type Messages as Page } from './data';
import { bytes, count } from './parts';
import { Notes, Problem, brokerNotes, unreadHint } from './states';
import { FORMATS, readAs, type Format } from './values';

const control = `rounded-md border border-line bg-panel px-2 py-1 text-xs pointer-coarse:min-h-11 ${focusRing}`;
const FORMAT_LABEL: Readonly<Record<Format, string>> = { auto: 'Auto', json: 'JSON', text: 'Text', hex: 'Hex', base64: 'Base64', integer: 'Integer' };
const STOPPED: Readonly<Record<string, string>> = { bytes: 'size limit', messages: 'message limit', time: 'time limit', size: 'page size limit' };

/** The messages of one topic. What was asked stays out of the address: a text
 *  searched for can be somebody's name. */
export function Messages({ cluster, namespace, name, topic, user, partitions }: { cluster: string; namespace: string; name: string; topic: string; user: string; partitions: readonly number[] }): ReactNode {
  const [{ ask, run }, setAsked] = useState<{ ask: Ask; run: number }>({ ask: { topic, from: 'newest' }, run: 0 });
  const [format, setFormat] = useState<Format>('auto');
  const query = useInfiniteQuery(messagesQuery(cluster, namespace, name, ask, run, user));
  const pages = query.data?.pages ?? [];
  const last = pages[pages.length - 1];
  // Nothing came of the last page, and a broker or a leader that moves is why: the next one asks again.
  const again =
    last !== undefined &&
    last.messages.length === 0 &&
    (Object.keys(last.unread).length > 0 || last.next.some((n) => last.partitions[n.partition] !== undefined));
  // Nothing can be asked while the setting is off. After any other failure the form stays, with what was asked.
  if (query.error instanceof KafkaProblem && query.error.code === 'messages_off') return <Problem error={query.error} action={<ExtraSettingsLink cluster={cluster} extra="kafka" label="Kafka Explorer" setting="messages" />} />;
  return (
    <div className="flex flex-col gap-3" data-messages="" aria-busy={query.isFetching}>
      <Asking
        ask={ask}
        partitions={partitions}
        format={format}
        busy={query.isFetching}
        onFormat={setFormat}
        onAsk={(next) => setAsked({ ask: next, run: run + 1 })}
      />
      {pages.length > 0 ? <Found pages={pages} format={format} /> : query.isError ? null : <Pending what="these messages" />}
      {query.isError ? <Problem error={query.error} onRetry={() => void (pages.length === 0 ? query.refetch() : query.fetchNextPage())} /> : null}
      {query.hasNextPage ? (
        <button type="button" className={`${btnSecondary} self-center`} disabled={query.isFetching} onClick={() => void query.fetchNextPage()} data-more="">
          {again ? 'Retry' : ask.from === 'newest' ? 'Older' : 'Newer'}
        </button>
      ) : null}
    </div>
  );
}

function Asking({ ask, partitions, format, busy, onFormat, onAsk }: { ask: Ask; partitions: readonly number[]; format: Format; busy: boolean; onFormat: (f: Format) => void; onAsk: (a: Ask) => void }): ReactNode {
  const [from, setFrom] = useState(ask.from);
  const [partition, setPartition] = useState('');
  const [offset, setOffset] = useState('');
  const [time, setTime] = useState('');
  const [search, setSearch] = useState('');
  const at = Date.parse(time);
  const ready = from === 'newest' || (from === 'offset' ? /^\d{1,15}$/.test(offset) : at >= 0);
  return (
    <form
      className="flex flex-wrap items-center gap-2"
      onSubmit={(e) => {
        e.preventDefault();
        if (!ready) return;
        onAsk({
          topic: ask.topic,
          from,
          ...(partition === '' ? {} : { partition: Number(partition) }),
          ...(from === 'offset' ? { offset: Number(offset) } : {}),
          ...(from === 'time' ? { time: at } : {}),
          ...(search === '' ? {} : { search }),
        });
      }}
    >
      <select aria-label="From" className={control} value={from} onChange={(e) => setFrom(e.target.value as Ask['from'])}>
        <option value="newest">Newest</option>
        <option value="offset">From offset</option>
        <option value="time">From date</option>
      </select>
      {from === 'offset' ? <input aria-label="Offset" inputMode="numeric" className={`${control} w-32 tabular-nums`} value={offset} placeholder="0" onChange={(e) => setOffset(e.target.value.trim())} /> : null}
      {from === 'time' ? <input aria-label="Date" type="datetime-local" step={1} className={control} value={time} onChange={(e) => setTime(e.target.value)} /> : null}
      <select aria-label="Partition" className={control} value={partition} onChange={(e) => setPartition(e.target.value)}>
        <option value="">All partitions</option>
        {partitions.map((p) => (
          <option key={p} value={p}>
            Partition {p}
          </option>
        ))}
      </select>
      <input aria-label="Search in keys and values" type="search" maxLength={200} className={`${control} min-w-40 flex-1`} value={search} placeholder="Key or value" onChange={(e) => setSearch(e.target.value)} />
      <button type="submit" className={btnSecondary} disabled={busy || !ready} data-read="">
        Read
      </button>
      <select aria-label="Format" className={control} value={format} onChange={(e) => onFormat(e.target.value as Format)}>
        {FORMATS.map((f) => (
          <option key={f} value={f}>
            {FORMAT_LABEL[f]}
          </option>
        ))}
      </select>
    </form>
  );
}

function Found({ pages, format }: { pages: readonly Page[]; format: Format }): ReactNode {
  const [open, setOpen] = useState('');
  const last = pages[pages.length - 1];
  const list = pages.flatMap((p) => p.messages);
  const looked = pages.reduce((n, p) => n + p.looked, 0);
  const unread = Object.entries(last?.unread ?? {}).map(([id, why]) => ({ id, why }));
  // A partition that cannot be read further is on no page after the one that says so. One still to go on from was asked again since.
  const stuck = pages.flatMap((p) => Object.entries(p.partitions).filter(([id]) => p === last || !p.next.some((n) => String(n.partition) === id)));
  const skipped = pages.flatMap((p) => p.skipped);
  // Where a broker or a partition gave nothing, or a batch was skipped, there may be messages.
  const unknown = unread.length > 0 || stuck.length > 0 || skipped.length > 0;
  return (
    <>
      <div className="flex flex-wrap items-center gap-2 text-xs text-muted tabular-nums">
        <span data-found={list.length}>{count(list.length)} shown</span>
        <span>{count(looked)} read</span>
        {last === undefined || last.stopped === '' ? null : (
          <Pill tone="warn" title="There is more to read">
            Stopped: {STOPPED[last.stopped] ?? last.stopped}
          </Pill>
        )}
      </div>
      <Notes notes={[
          ...brokerNotes(unread),
          ...few(stuck.map(([id, why]) => `Partition ${id}: ${unreadHint(why)}`), 'partitions not read'),
          ...few(skipped.map((s) => `Partition ${String(s.partition)}: offsets ${String(s.first)}–${String(s.last)} skipped, batch too large`), 'batches skipped'),
        ]} />
      {list.length === 0 && unknown ? null : list.length === 0 ? (
        <p className="text-sm text-muted" data-empty="">
          No message.
        </p>
      ) : (
        <ul className="overflow-hidden rounded-lg border border-line bg-panel" aria-label="Messages">
          {list.map((m) => {
            const id = `${String(m.partition)}/${String(m.offset)}`;
            return <Row key={id} id={id} m={m} format={format} open={open === id} onToggle={() => setOpen(open === id ? '' : id)} />;
          })}
        </ul>
      )}
    </>
  );
}

/** Three of these lines, and how many more there are. */
const few = (lines: readonly string[], what: string) => (lines.length > 3 ? [...lines.slice(0, 3), `+${count(lines.length - 3)} ${what}`] : lines);

/** The last instant a Date holds. A producer writes any number it likes. */
const LAST_INSTANT = 8.64e15;

function Row({ id, m, format, open, onToggle }: { id: string; m: Message; format: Format; open: boolean; onToggle: () => void }): ReactNode {
  const at = m.timestamp < 0 || m.timestamp > LAST_INSTANT ? undefined : new Date(m.timestamp);
  return (
    <li className="border-b border-line text-sm last:border-b-0" data-message={id}>
      <button
        type="button"
        aria-expanded={open}
        onClick={onToggle}
        className={`grid w-full grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-0.5 px-3 py-2 text-left hover:bg-white/5 md:grid-cols-[8.5rem_7rem_12rem_minmax(0,1fr)_auto] ${focusRing}`} // style-allow: columns that line up from one row to the next
      >
        <span className="text-xs tabular-nums" title={at?.toISOString() ?? (m.timestamp < 0 ? undefined : String(m.timestamp))}>
          {at === undefined ? (m.timestamp < 0 ? '—' : 'Not a date') : formatInstant(at, { seconds: true })}
        </span>
        <span className="text-right text-xs text-muted tabular-nums md:text-left" title={`Partition ${String(m.partition)}, offset ${String(m.offset)}`}>
          {m.partition} · {m.offset}
        </span>
        <span className="col-span-2 truncate font-mono text-xs md:col-span-1" data-key="">
          {m.key === null ? <span className="text-muted">—</span> : m.keySize === 0 ? <Pill neutral="muted">Empty</Pill> : line(m.key, format, m.keySize)}
        </span>
        <span className="truncate font-mono text-xs text-muted" data-value="">
          {m.value === null ? <Pill neutral="muted">Deleted</Pill> : m.valueSize === 0 ? <Pill neutral="muted">Empty</Pill> : line(m.value, format, m.valueSize)}
        </span>
        <span className="text-right text-xs text-muted tabular-nums">{m.value === null ? '' : bytes(m.valueSize)}</span>
      </button>
      {open ? <Whole m={m} format={format} /> : null}
    </li>
  );
}

/** A value on one line, its start alone. */
const line = (value: string, format: Format, size: number) => readAs(value.slice(0, 400), format, size).text.replace(/\s+/g, ' ').slice(0, 200);

function Whole({ m, format }: { m: Message; format: Format }): ReactNode {
  return (
    <div className="flex flex-col gap-3 border-t border-line bg-bg px-3 py-3">
      {m.headers.length === 0 ? null : (
        <dl className="grid max-h-64 grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1 overflow-y-auto text-xs" data-headers="">
          {m.headers.map((h, i) => (
            <div key={i} className="contents">
              <dt className="max-w-48 text-muted break-all">
                {h.key === null ? '—' : readAs(h.key, 'auto', h.keySize).text} <Cut shown={h.key} size={h.keySize} />
              </dt>
              <dd className="font-mono break-all">
                {h.value === null ? '—' : readAs(h.value, 'auto', h.size).text} <Cut shown={h.value} size={h.size} />
              </dd>
            </div>
          ))}
          {m.moreHeaders === 0 ? null : <dt className="text-warn">+{count(m.moreHeaders)}</dt>}
        </dl>
      )}
      {m.key === null ? null : <Bytes label="Key" value={m.key} size={m.keySize} format={format} />}
      {m.value === null ? <Pill neutral="muted">Deleted</Pill> : <Bytes label="Value" value={m.value} size={m.valueSize} format={format} />}
    </div>
  );
}

function Bytes({ label, value, size, format }: { label: string; value: string; size: number; format: Format }): ReactNode {
  const read = readAs(value, format, size);
  return (
    <section aria-label={label} className="flex flex-col gap-1">
      <div className="flex flex-wrap items-center gap-2 text-xs text-muted">
        <span>{label}</span>
        <Pill tone={read.fallback ? 'warn' : undefined} title={read.fallback ? `Not ${FORMAT_LABEL[format]}` : undefined}>
          {FORMAT_LABEL[read.as]}
        </Pill>
        <Cut shown={value} size={size} />
        <CopyButton value={read.text} label={`Copy the ${label.toLowerCase()}`} />
      </div>
      <pre className="max-h-96 overflow-auto rounded border border-line bg-panel p-2 font-mono text-xs break-all whitespace-pre-wrap">{read.text}</pre>
    </section>
  );
}

/** How much of the bytes is here, when it is not all. */
function Cut({ shown, size }: { shown: string | null; size: number }): ReactNode {
  const here = shown === null ? 0 : Math.floor((shown.length * 3) / 4) - (shown.endsWith('==') ? 2 : shown.endsWith('=') ? 1 : 0);
  if (here >= size) return null;
  return (
    <Pill tone="warn">
      {bytes(here)} of {bytes(size)}
    </Pill>
  );
}
