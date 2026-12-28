import changelog from 'virtual:kubetower-changelog';

/**
 * What's new (#80): the highlights of each release, read from CHANGELOG.md,
 * which the build imports into the bundle. Nothing is fetched.
 *
 * A highlight is an entry of a release's `### Added`, or of its `### Changed` or
 * `### Fixed` when it carries `<!-- highlight -->`. It is drawn as its bold lead (the
 * changelog's own short sentence), else as its first sentence, and at most
 * MAX_HIGHLIGHTS per release. An Added entry carrying `<!-- extra: <key> -->`
 * introduces that extra: the dialog draws it first, as a New extra line (#121),
 * and it is kept before the cut to MAX_HIGHLIGHTS, wherever the release lists
 * it (#125). The marker on a Fixed entry is ignored: that entry stays a fix, in
 * its place. A `### Changed` entry carrying `<!-- redone: <key> -->` says that
 * extra is drawn anew, and is a highlight too, with its emblem. An entry carrying `<!-- gone -->` is never one: a later release removed what it
 * tells of, and the dialog may draw both releases at once. A key is
 * read in lower case with `_` as `-`; `app/extras/changelog.test.ts` refuses a
 * marker naming no shipped extra.
 *
 * A marker is an HTML comment outside code: `<!--` inside a code span is text
 * of the entry, never the start of a marker (#183).
 */

/** One highlight: its bold lead, the section it came from (#107), and the
 *  extra it introduces, by key (#121). */
export interface Highlight {
  title: string;
  kind: 'added' | 'changed' | 'fixed';
  /** The extra it introduces, or the one it redraws where `kind` is `changed`. */
  extra?: string | undefined;
}

export interface Release {
  version: string;
  /** What the heading says after the version: the release in a few words. */
  name?: string | undefined;
  highlights: Highlight[];
}

export const MAX_HIGHLIGHTS = 5;

const HEADING = /^## +([0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?)(?:\s+[—-]\s+(.+?)\s*$|\s|$)/;
const MARK = '<!-- highlight -->';
const GONE = '<!-- gone -->';
const EXTRA = /^<!--\s*extra:\s*([^\s>]+?)\s*-->$/;
const REDONE = /^<!--\s*redone:\s*([^\s>]+?)\s*-->$/;
/** The characters CommonMark lets a backslash escape: ASCII punctuation. */
const ESCAPABLE = /^[!-/:-@[-`{-~]$/;

/** The releases of a changelog, newest first as it lists them. */
export function parseChangelog(text: string): Release[] {
  const releases: Release[] = [];
  let release: Release | undefined;
  let section = '';
  let item: string[] | undefined;
  const close = (): void => {
    if (release === undefined || item === undefined) return;
    const { text, markers } = markersOf(item.join(' '));
    item = undefined;
    if (markers.includes(GONE)) return;
    const redone = section === 'changed' ? extraKey(markers, REDONE) : undefined;
    const counts = section === 'added' || redone !== undefined || ((section === 'changed' || section === 'fixed') && markers.includes(MARK));
    if (!counts) return;
    const title = titleOf(text);
    // Only an Added entry introduces an extra: a Fixed one marked so stays a
    // fix, never promoted before an Added extra (#182).
    const extra = section === 'added' ? extraKey(markers, EXTRA) : redone;
    if (title !== '') {
      release.highlights.push({ title, kind: section === 'added' || section === 'changed' ? section : 'fixed', ...(extra === undefined ? {} : { extra }) });
    }
  };
  for (const line of text.split(/\r?\n/)) {
    const heading = HEADING.exec(line);
    if (heading !== null) {
      close();
      release = { version: heading[1] ?? '', ...(heading[2] === undefined ? {} : { name: heading[2] }), highlights: [] };
      releases.push(release);
      section = '';
      continue;
    }
    if (line.startsWith('### ')) {
      close();
      section = line.slice(4).trim().toLowerCase();
      continue;
    }
    if (line.startsWith('## ')) {
      close();
      release = undefined;
      continue;
    }
    if (/^[-*] /.test(line)) {
      close();
      item = [line.slice(2)];
      continue;
    }
    if (item !== undefined && /^\s+\S/.test(line)) {
      item.push(line.trim());
      continue;
    }
    if (line.trim() === '' || !/^\s/.test(line)) close();
  }
  close();
  // The extras first, then the cut: an extra listed sixth is still shown.
  for (const one of releases) {
    const extras = one.highlights.filter((highlight) => highlight.extra !== undefined);
    const rest = one.highlights.filter((highlight) => highlight.extra === undefined);
    one.highlights = [...extras, ...rest].slice(0, MAX_HIGHLIGHTS);
  }
  return releases;
}

/**
 * An entry's markers, its HTML comments outside code spans, and its text
 * without them. A code span is skipped whole, as CommonMark reads one: from a
 * run of backticks to the next run of the same length. A backslash before an
 * ASCII punctuation character, outside code, escapes it (#210).
 */
function markersOf(entry: string): { text: string; markers: string[] } {
  const markers: string[] = [];
  let text = '';
  let at = 0;
  while (at < entry.length) {
    // A backslash-escaped punctuation character is text: an escaped backtick
    // opens no code span, so a marker after it stays a marker (#210).
    if (entry[at] === '\\' && ESCAPABLE.test(entry[at + 1] ?? '')) {
      text += entry.slice(at, at + 2);
      at += 2;
      continue;
    }
    if (entry[at] === '`') {
      const span = codeSpanAt(entry, at);
      text += entry.slice(at, span.next);
      at = span.next;
      continue;
    }
    if (entry.startsWith('<!--', at)) {
      const end = entry.indexOf('-->', at + 4);
      if (end >= 0) {
        markers.push(entry.slice(at, end + 3));
        at = end + 3;
        continue;
      }
    }
    text += entry[at] ?? '';
    at += 1;
  }
  return { text, markers };
}

/**
 * The run of backticks at `at` and where it ends: past the closing run of the
 * same length when there is one (`code` is then the span's content), else
 * past the run itself, which is text.
 */
function codeSpanAt(entry: string, at: number): { next: number; code: string | undefined } {
  const run = /^`+/.exec(entry.slice(at))?.[0] ?? '`';
  const closing = new RegExp(`(?<!\`)\`{${String(run.length)}}(?!\`)`, 'g');
  closing.lastIndex = at + run.length;
  const end = closing.exec(entry);
  if (end === null) return { next: at + run.length, code: undefined };
  return { next: end.index + run.length, code: entry.slice(at + run.length, end.index) };
}

/** The key an entry's `<!-- extra: KEY -->` names, in lower case with `_` as `-`. */
function extraKey(markers: readonly string[], named: RegExp): string | undefined {
  for (const marker of markers) {
    const key = named.exec(marker)?.[1];
    if (key !== undefined) return key.toLowerCase().replaceAll('_', '-');
  }
  return undefined;
}

/**
 * An entry's short title, from its text without markers: its bold lead, else
 * its first sentence, as text. Links outside code are reduced to their text,
 * and emphasis is dropped. A code span reads as CommonMark draws it, and an
 * escaped full stop is text: it ends no title (#635, #636).
 */
function titleOf(entry: string): string {
  const { text, restore } = holdCode(entry.trim());
  const bold = /^\*\*(.+?)\*\*/.exec(text);
  const lead = bold?.[1] ?? text.split(/(?<=\.)\s/)[0] ?? text;
  return restore(
    lead
      .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
      .replace(/[*_]/g, '')
      .replace(/\s+/g, ' ')
      .replace(/\s*\((?:#\d+(?:,\s*)?)+\)/g, '')
      .replace(/\.$/, '')
      .trim(),
  );
}

/** Stands around the number of a held piece: a private-use character no changelog writes. */
const HELD = '\uE000';

/**
 * A text with each code span and each backslash escape held aside, so that
 * nothing read in it - a title's end, a link, emphasis - is found inside one.
 * `restore` puts back the span's content as written, but for the one space
 * CommonMark drops at each end (`` ` `a` ` ``), or the escaped character.
 * A run of backticks that closes nothing is text (#210).
 */
function holdCode(entry: string): { text: string; restore: (text: string) => string } {
  const held: string[] = [];
  const hold = (piece: string): string => `${HELD}${String(held.push(piece) - 1)}${HELD}`;
  let text = '';
  let at = 0;
  while (at < entry.length) {
    const char = entry[at] ?? '';
    const escaped = entry[at + 1] ?? '';
    if (char === '\\' && ESCAPABLE.test(escaped)) {
      text += hold(escaped);
      at += 2;
    } else if (char === '`') {
      const span = codeSpanAt(entry, at);
      text += span.code === undefined ? entry.slice(at, span.next) : hold(span.code.replace(/^ (.*[^ ].*) $/, '$1'));
      at = span.next;
    } else {
      text += char;
      at += 1;
    }
  }
  return { text, restore: (kept) => kept.replace(/\uE000(\d+)\uE000/g, (_, index: string) => held[Number(index)] ?? '') };
}

/** A version's numbers, and its pre-release identifiers when it has some. */
function split(version: string): { core: number[]; pre: string[] | undefined } {
  const dash = version.indexOf('-');
  const core = (dash < 0 ? version : version.slice(0, dash)).split('.').map(Number);
  return { core, pre: dash < 0 ? undefined : version.slice(dash + 1).split('.') };
}

const NUMERIC = /^[0-9]+$/;

/** Pre-release identifiers as semver orders them: numbers by value, and before words. */
function comparePre(a: readonly string[], b: readonly string[]): number {
  for (let i = 0; i < Math.min(a.length, b.length); i++) {
    const x = a[i] ?? '';
    const y = b[i] ?? '';
    const numberX = NUMERIC.test(x);
    const numberY = NUMERIC.test(y);
    if (numberX && numberY) {
      const diff = Number(x) - Number(y);
      if (diff !== 0) return diff;
    } else if (numberX !== numberY) {
      return numberX ? -1 : 1;
    } else if (x !== y) {
      return x < y ? -1 : 1;
    }
  }
  return a.length - b.length;
}

/** Compares two release versions: negative when a is older than b. */
export function compareVersions(a: string, b: string): number {
  const one = split(a);
  const other = split(b);
  for (let i = 0; i < 3; i++) {
    const diff = (one.core[i] ?? 0) - (other.core[i] ?? 0);
    if (diff !== 0) return diff;
  }
  // A pre-release comes before its release.
  if (one.pre === undefined) return other.pre === undefined ? 0 : 1;
  if (other.pre === undefined) return -1;
  return comparePre(one.pre, other.pre);
}

/**
 * The releases newer than `seen`, up to and including `current`, that have
 * highlights, newest first. Every release up to `current` when nothing was seen.
 */
export function highlightsBetween(releases: readonly Release[], seen: string | undefined, current: string): Release[] {
  return releases
    .filter((one) => compareVersions(one.version, current) <= 0)
    .filter((one) => seen === undefined || compareVersions(one.version, seen) > 0)
    .filter((one) => one.highlights.length > 0)
    .sort((a, b) => compareVersions(b.version, a.version));
}

/** This build's changelog. */
export let RELEASES: readonly Release[] = parseChangelog(changelog);

/** The layout harness's seam: draws the dialog from fake releases. */
export function replaceReleases(releases: readonly Release[]): void {
  RELEASES = releases;
}
