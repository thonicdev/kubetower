import { existsSync, readFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';

import { describe, expect, it } from 'vitest';

import { compareVersions, highlightsBetween, MAX_HIGHLIGHTS, parseChangelog, RELEASES } from './changelog';
import { RELEASE } from './seenMemory';

const SAMPLE = `# Changelog

Every release, newest first.

## 0.3.0 — later

### Added

- **Saved views.** Filters kept per kind
  and per cluster (#90).
- **Pod logs: follow across restarts.**
- **One.**
- **Two.**
- **Three.**
- **Six, past the limit.**

## 0.2.0 — what's new

### Added

- **Storage Inspector**, a new extra. <!-- extra: storage -->
  Claims and volumes (#90).
- **What's new** after an upgrade, from the [changelog](CHANGELOG.md) (#80).

### Fixed

- **A fix nobody asked to see.** Long text.
- **\`aws eks get-token\` arguments read as the CLI reads them.** <!-- highlight -->
  More text (#6, #8).

## 0.1.2 — fixes only

### Fixed

- **A plain fix.**

## 0.1.0 — first public release

### The console

- **One binary, two profiles.**
`;

describe('the changelog', () => {
  const releases = parseChangelog(SAMPLE);

  it('takes Added entries and the Fixed ones marked as highlights, by their bold lead', () => {
    expect(releases.map((one) => one.version)).toEqual(['0.3.0', '0.2.0', '0.1.2', '0.1.0']);
    // Each says which section it came from, so Added and Fixed draw apart (#107).
    expect(releases[1]?.highlights).toEqual([
      { title: 'Storage Inspector', kind: 'added', extra: 'storage' },
      { title: "What's new", kind: 'added' },
      { title: 'aws eks get-token arguments read as the CLI reads them', kind: 'fixed' },
    ]);
    expect(releases[2]?.highlights).toEqual([]);
    expect(releases[3]?.highlights).toEqual([]);
  });

  it('reads what a release is called, and says nothing of one with no name', () => {
    expect(parseChangelog('## 1.1.0 — Names on a tablet\n\n## 1.0.0\n').map((one) => [one.version, one.name])).toEqual([
      ['1.1.0', 'Names on a tablet'],
      ['1.0.0', undefined],
    ]);
  });

  it('draws a changed entry where it redraws an extra, before the rest, or carries the mark', () => {
    const text = '## 1.0.0\n\n### Added\n\n- **One.**\n\n### Changed\n\n- **Plain.**\n- **Kafka Explorer is drawn.** <!-- redone: kafka -->\n- **Not this.** <!-- extra: dns -->\n- **The overview is shorter.** <!-- highlight -->\n\n### Fixed\n\n- **Two.** <!-- redone: dns -->\n';
    expect(parseChangelog(text)[0]?.highlights).toEqual([
      { title: 'Kafka Explorer is drawn', kind: 'changed', extra: 'kafka' },
      { title: 'One', kind: 'added' },
      { title: 'The overview is shorter', kind: 'changed' },
    ]);
  });

  it('never draws an entry whose subject a later release removed', () => {
    const text = '## 1.0.0\n\n### Added\n\n- **A page.** <!-- gone -->\n- **An extra.** <!-- extra: dns --> <!-- gone -->\n- **Stays, `<!-- gone -->` and all.**\n\n### Fixed\n\n- **A fix.** <!-- highlight --> <!-- gone -->\n';
    expect(parseChangelog(text)[0]?.highlights).toEqual([{ title: 'Stays, <!-- gone --> and all', kind: 'added' }]);
  });

  it('names the extra an entry introduces, and never draws a marker as a word (#121)', () => {
    const [one] = parseChangelog('## 1.0.0\n\n### Added\n\n- **Saved views** <!-- extra: views --> and <!-- a note -->.\n- **Plain.**\n');
    expect(one?.highlights).toEqual([
      { title: 'Saved views', kind: 'added', extra: 'views' },
      { title: 'Plain', kind: 'added' },
    ]);
    // A lead with no bold: its first sentence, the markers gone.
    expect(parseChangelog('## 1.0.0\n\n### Added\n\n- Saved views <!-- extra: views -->. More.\n')[0]?.highlights).toEqual([
      { title: 'Saved views', kind: 'added', extra: 'views' },
    ]);
  });

  it('reads `<!--` inside code as text, never as a marker (#183)', () => {
    const [one] = parseChangelog(
      '## 1.0.0\n\n### Added\n\n- **Writes `<!-- extra: storage -->` markers**\n- Reads `<!--` in a template. More. <!-- extra: views -->\n\n' +
        '### Fixed\n\n- **Documents `<!-- highlight -->`.**\n- Keeps ``a `<!--` b`` whole. <!-- highlight -->\n',
    );
    expect(one?.highlights).toEqual([
      { title: 'Reads <!-- in a template', kind: 'added', extra: 'views' },
      { title: 'Writes <!-- extra: storage --> markers', kind: 'added' },
      { title: 'Keeps a `<!--` b whole', kind: 'fixed' },
    ]);
  });

  it('reads an escaped backtick as text, so the marker after it stays a marker (#210)', () => {
    const [one] = parseChangelog(
      // Read unescaped, each backtick would open a code span closed by the
      // `code` after the marker, and the marker would be lost.
      '## 1.0.0\n\n### Added\n\n- **Quotes \\` in names** <!-- extra: views --> Then `code`.\n\n' +
        '### Fixed\n\n- **Reads \\` once** <!-- highlight --> Then `code`.\n',
    );
    expect(one?.highlights).toEqual([
      { title: 'Quotes ` in names', kind: 'added', extra: 'views' },
      { title: 'Reads ` once', kind: 'fixed' },
    ]);
  });

  it('keeps a code span as written in a title, its backslashes and underscores included (#210)', () => {
    const [one] = parseChangelog(
      '## 1.0.0\n\n### Added\n\n- **Reads `x\\_y` and `a\\` b`**\n- **Keeps \\_escaped\\_ and *emphasis* plain**\n',
    );
    expect(one?.highlights.map((highlight) => highlight.title)).toEqual(['Reads x\\_y and a\\ b`', 'Keeps _escaped_ and emphasis plain']);
  });

  const titles = (...entries: string[]): (string | undefined)[] =>
    entries.map((entry) => parseChangelog(`## 1.0.0\n\n### Added\n\n- ${entry}\n`)[0]?.highlights[0]?.title);

  it('ends a title at the first ** or full stop outside a code span (#635)', () => {
    expect(titles('**A `a**b` c** and more.', 'Reads `a. b` whole. Then more.', '**Ends on `v1.`** Then more.', '**A \\*\\* b** c')).toEqual([
      'A a**b c',
      'Reads a. b whole',
      'Ends on v1.',
      'A ** b',
    ]);
  });

  it('keeps a link inside a code span as written, and reduces one outside (#636)', () => {
    expect(
      titles(
        '**Writes `[name](target)` in a [note](NOTES.md)**',
        '**Opens [`a_b`](x.md) from the list**',
        '**Keeps `a  b (#12)` as written (#34)**',
        '**Keeps \\[name](target) as text**',
      ),
    ).toEqual(['Writes [name](target) in a note', 'Opens a_b from the list', 'Keeps a  b (#12) as written', 'Keeps [name](target) as text']);
  });

  it("drops one space at each end of a code span, and collapses a title's spaces outside one only", () => {
    expect(titles('**Uses `` `a` `` and `  b  c `**', '**Holds `   ` and ` d`**', '**Two  spaces\tand a tab**')).toEqual([
      'Uses `a` and  b  c',
      'Holds     and  d',
      'Two spaces and a tab',
    ]);
  });

  it('reads an escaped full stop as text, which ends no title', () => {
    expect(titles('**Version 1\\.**', 'Reads 1\\. Then more. And more.')).toEqual(['Version 1.', 'Reads 1. Then more']);
  });

  it('keeps an extra listed past the limit, before the cut (#125)', () => {
    const plain = ['One', 'Two', 'Three', 'Four', 'Five'].map((word) => `- **${word}.**`).join('\n');
    const [one] = parseChangelog(`## 1.0.0\n\n### Added\n\n${plain}\n- **Storage Inspector** <!-- extra: storage -->\n`);
    expect(one?.highlights.map((highlight) => [highlight.title, highlight.extra])).toEqual([
      ['Storage Inspector', 'storage'],
      ['One', undefined],
      ['Two', undefined],
      ['Three', undefined],
      ['Four', undefined],
    ]);
  });

  it('never promotes a Fixed entry marked as an extra and a highlight, nor lets it push an Added extra out (#182)', () => {
    const added = ['One', 'Two', 'Three', 'Four'].map((word) => `- **${word}.**`).join('\n');
    const [one] = parseChangelog(
      `## 1.0.0\n\n### Added\n\n${added}\n- **Storage Inspector** <!-- extra: storage -->\n\n` +
        '### Fixed\n\n- **Redis tile fixed** <!-- extra: redis --> <!-- highlight -->\n',
    );
    expect(one?.highlights.map((highlight) => [highlight.title, highlight.kind, highlight.extra])).toEqual([
      ['Storage Inspector', 'added', 'storage'],
      ['One', 'added', undefined],
      ['Two', 'added', undefined],
      ['Three', 'added', undefined],
      ['Four', 'added', undefined],
    ]);
    // With room, the fix is drawn as a fix, in its place.
    const [few] = parseChangelog('## 1.0.0\n\n### Added\n\n- **One.**\n\n### Fixed\n\n- **Redis tile fixed** <!-- extra: redis --> <!-- highlight -->\n');
    expect(few?.highlights).toEqual([
      { title: 'One', kind: 'added' },
      { title: 'Redis tile fixed', kind: 'fixed' },
    ]);
  });

  it('reads an extra key in lower case, with _ as - (#125)', () => {
    const [one] = parseChangelog('## 1.0.0\n\n### Added\n\n- **Saved views** <!--extra:Saved_Views-->\n');
    expect(one?.highlights).toEqual([{ title: 'Saved views', kind: 'added', extra: 'saved-views' }]);
  });

  it('keeps at most MAX_HIGHLIGHTS per release', () => {
    expect(releases[0]?.highlights).toHaveLength(MAX_HIGHLIGHTS);
    expect(releases[0]?.highlights[0]?.title).toBe('Saved views');
    expect(releases[0]?.highlights.map((one) => one.title)).not.toContain('Six, past the limit');
  });

  it('aggregates every release since the one seen, newest first, and only those with highlights', () => {
    expect(highlightsBetween(releases, '0.1.1', '0.3.0').map((one) => one.version)).toEqual(['0.3.0', '0.2.0']);
    expect(highlightsBetween(releases, '0.2.0', '0.2.0')).toEqual([]);
    expect(highlightsBetween(releases, '0.1.1', '0.1.2')).toEqual([]);
    // Not past the running build: a newer changelog entry is not shown early.
    expect(highlightsBetween(releases, '0.1.1', '0.2.0').map((one) => one.version)).toEqual(['0.2.0']);
  });

  it('orders versions numerically, a pre-release before its release', () => {
    expect(compareVersions('0.10.0', '0.9.9')).toBeGreaterThan(0);
    expect(compareVersions('0.2.0-rc.1', '0.2.0')).toBeLessThan(0);
    expect(compareVersions('0.2.0', '0.2.0')).toBe(0);
    expect(compareVersions('1.0.0', '0.99.99')).toBeGreaterThan(0);
    // Pre-releases as semver orders them: numbers by value, before words, and
    // a shorter list before a longer one it begins.
    expect(compareVersions('0.2.0-rc.10', '0.2.0-rc.9')).toBeGreaterThan(0);
    expect(compareVersions('0.2.0-1', '0.2.0-alpha')).toBeLessThan(0);
    expect(compareVersions('0.2.0-rc.1', '0.2.0-rc.1.1')).toBeLessThan(0);
    expect(compareVersions('0.2.0-beta', '0.2.0-alpha')).toBeGreaterThan(0);
    expect(compareVersions('0.2.0-rc.2', '0.2.0-rc.2')).toBe(0);
  });

  it("reads this repository's own CHANGELOG.md", () => {
    expect(RELEASES.some((one) => one.version === '0.1.0')).toBe(true);
    // 0.1.2, released: its Added entries by their bold lead, five at most.
    const released = RELEASES.find((one) => one.version === '0.1.2');
    expect(released?.highlights.slice(0, 2).map((one) => one.title)).toEqual(['Releases are signed', 'The desktop updates itself']);
    expect(released?.highlights).toHaveLength(MAX_HIGHLIGHTS);
    for (const one of RELEASES) expect(one.highlights.length).toBeLessThanOrEqual(MAX_HIGHLIGHTS);
    // 0.2.1 introduced Storage Inspector, marked for the dialog's New extra line.
    expect(RELEASES.find((one) => one.version === '0.2.1')?.highlights.find((one) => one.extra !== undefined)).toEqual({
      title: 'Storage Inspector',
      kind: 'added',
      extra: 'storage',
    });
    // 0.6.1: the Python tab, then the one fix marked as a highlight.
    expect(RELEASES.find((one) => one.version === '0.6.1')?.highlights).toEqual([
      { title: "The Runtime Inspector's Python tab reads stacks and draws a flame graph", kind: 'added' },
      { title: 'Hubble UI and Whisker open in the browser from the desktop application', kind: 'fixed' },
    ]);
    // 0.10.2: the one of its two Fixed entries that is marked.
    expect(RELEASES.find((one) => one.version === '0.10.2')?.highlights).toEqual([
      { title: 'The errors of an AWS profile are short', kind: 'fixed' },
    ]);
    // 0.10.1: its one Fixed entry, marked.
    expect(RELEASES.find((one) => one.version === '0.10.1')?.highlights).toEqual([
      { title: "Kafka Explorer's names are read on a tablet or a small window", kind: 'fixed' },
    ]);
    // 0.10.0: Kafka Explorer first, as a new extra, then its other three Added
    // entries and the one Fixed entry marked.
    expect(RELEASES.find((one) => one.version === '0.10.0')?.highlights).toEqual([
      { title: 'Kafka Explorer shows the Kafka clusters Strimzi runs', kind: 'added', extra: 'kafka' },
      { title: 'Kafka Explorer reads the messages of a topic', kind: 'added' },
      { title: 'Kafka Explorer shows the consumer groups and their lag', kind: 'added' },
      { title: 'Kafka Explorer signs in as a KafkaUser, and lists the ACLs', kind: 'added' },
      { title: "An extra's page says when its last answer is old", kind: 'fixed' },
    ]);
    // 0.9.2: no Added entry, so the three Fixed entries marked.
    expect(RELEASES.find((one) => one.version === '0.9.2')?.highlights).toEqual([
      { title: 'Postgres (CNPG) opens the database an application declares', kind: 'fixed' },
      { title: 'A change to the extras is made on extras.json as it is now', kind: 'fixed' },
      { title: 'A press on an extra or on Applications updates every screen', kind: 'fixed' },
    ]);
    // 0.9.1: no Added entry, so the three Fixed entries marked.
    expect(RELEASES.find((one) => one.version === '0.9.1')?.highlights).toEqual([
      { title: 'Lists and logs read on a phone', kind: 'fixed' },
      { title: 'Dialogs keep the keyboard, and a finger reaches what it presses', kind: 'fixed' },
      { title: "A release's console image is signed and attested", kind: 'fixed' },
    ]);
    // 0.9.0: custom extras first, then the two Fixed entries marked.
    expect(RELEASES.find((one) => one.version === '0.9.0')?.highlights).toEqual([
      { title: 'Custom extras can be built from your assistant', kind: 'added' },
      { title: 'Custom extras are reviewed and installed in Settings › Extra › Custom', kind: 'added' },
      { title: 'A Windows setup install updates where the registry names another folder', kind: 'fixed' },
      { title: 'Addresses sort as addresses, and search finds an image however it is written', kind: 'fixed' },
    ]);
    // 0.8.0: Applications first, then its Stop and Start; no Fixed entry marked.
    expect(RELEASES.find((one) => one.version === '0.8.0')?.highlights).toEqual([
      { title: 'Applications, a new entry at the head of the menu', kind: 'added' },
      { title: 'An application can be stopped and started from its page', kind: 'added' },
      { title: "The Pods list can show each pod's IP", kind: 'added' },
      { title: "Each list's search box finds an address or an image", kind: 'added' },
      { title: "The menu's favorites can be put in order", kind: 'added' },
    ]);
    // 0.7.1: no Added; the two `kubetower mcp` audit fixes, marked as highlights.
    expect(RELEASES.find((one) => one.version === '0.7.1')?.highlights).toEqual([
      { title: 'A kubetower mcp read whose record is lost is refused', kind: 'fixed' },
      { title: 'Settings › Audit says when the kubetower mcp log is broken', kind: 'fixed' },
    ]);
    // 0.7.0: the Audit view, then the Windows update fix marked as a highlight.
    expect(RELEASES.find((one) => one.version === '0.7.0')?.highlights).toEqual([
      { title: 'Settings › Audit lists what was done, and by whom', kind: 'added' },
      { title: 'A Windows update lands even while kubetower.exe is held', kind: 'fixed' },
    ]);
  });
});

describe('the release pattern', () => {
  it('is the one the API contract spells, which a Go test pins to the store', () => {
    // The walk to go.mod, as TerminalPane.test.tsx reads a file outside web/.
    let root = resolve(process.cwd());
    while (!existsSync(join(root, 'go.mod')) && dirname(root) !== root) root = dirname(root);
    const contract = readFileSync(join(root, 'api', 'openapi.yaml'), 'utf8');
    expect(contract).toContain(`pattern: '${RELEASE.source}'`);
  });

  it('refuses an empty pre-release identifier, and keeps every dotted one (#183)', () => {
    for (const bad of ['0.2.0-rc..1', '0.2.0-rc.', '0.2.0-.rc', '0.2.0-', 'v0.2.0', '0.2']) expect(RELEASE.test(bad), bad).toBe(false);
    for (const good of ['0.2.0', '0.2.0-rc.1', '0.2.0-rc.1.2', '0.2.0-1']) expect(RELEASE.test(good), good).toBe(true);
  });
});
