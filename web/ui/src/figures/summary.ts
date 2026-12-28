import type { ExtensionState } from '../extension';
import type { ListPart } from './ListHead';
import { rank } from './level';

/** What a list has to say in one line: the gravest of what its head counts, or
 *  what is fine. What was stopped on purpose is no fault. A list cut short is
 *  never fine: something wrong may be in what was not read. */
export function summaryOf({
  parts,
  total,
  floor = false,
  noun,
  one,
  calm,
  unread,
}: {
  parts: readonly ListPart[];
  total: number;
  floor?: boolean;
  noun: string;
  one: string;
  /** What is true of each of them where nothing is wrong: "healthy". */
  calm?: string | undefined;
  /** What the page says it could not read, beside the list: "Backups not read". Nothing is fine over it. */
  unread?: string | undefined;
}): ExtensionState {
  const ge = floor ? '≥ ' : '';
  const missing: ListPart[] = unread === undefined ? [] : [{ key: 'unread', level: 'unknown', label: unread, count: 1, all: true }];
  const wrong = [...parts, ...missing]
    .flatMap((p) => (p.count > 0 && p.level !== undefined && p.level !== 'ok' && p.level !== 'off' ? [{ ...p, level: p.level }] : []))
    .sort((a, b) => rank(a.level) - rank(b.level))[0];
  if (wrong !== undefined) return { level: wrong.level, text: wrong.all === true ? wrong.label : `${ge}${figure(wrong.count)} ${inLine(wrong.label)}` };
  const all = `${ge}${figure(total)} ${total === 1 && !floor ? one : noun}`;
  if (floor) return { level: 'unknown', text: all };
  if (total === 0) return { text: `No ${noun}` };
  return { level: 'ok', text: calm === undefined ? all : `${figure(total)} ${calm}` };
}

/** The graver of two states of one extra, the first where neither is. */
export function graver(state: ExtensionState, beside: ExtensionState | undefined): ExtensionState {
  return beside !== undefined && rank(beside.level ?? 'ok') < rank(state.level ?? 'ok') ? beside : state;
}

const figure = (n: number): string => n.toLocaleString('en-US');

/** A label after its number: "Not ready" is "not ready", and a name keeps its capitals. */
const inLine = (label: string): string => (/^[A-Z][^A-Z]*$/.test(label) ? label.charAt(0).toLowerCase() + label.slice(1) : label);
