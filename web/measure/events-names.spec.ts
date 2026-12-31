import { expect, test, type Page } from '@playwright/test';
import { sideways } from './sideways';

/* -------------------------------------------------------------------------- */
/* Event Intelligence with names as long as Kubernetes allows (#34)          */
/* -------------------------------------------------------------------------- */

/**
 * `?scene=extra-events-long` (`events.fixture.ts`, `EVENTS_LONG_PAGE`): pods
 * named `<workload>-<rs hash>-<pod hash>`, past a hundred characters, in
 * 63-character namespaces. At each width:
 *
 * - the page draws no sideways scroll and nothing past its right edge;
 * - every object row is one line, its count and age whole;
 * - **every name keeps its end whole**, on the object rows and on the
 *   timeline's workload rows: the end's box lies inside the name's own box, which lies
 *   inside its row or lane, and the end is not clipped within itself. That
 *   end, the pod hash, is what tells two pods of one ReplicaSet apart. The
 *   timeline's rows are named by workload, and keep their end the same way:
 *   a lane whose name is long enough to be cut draws an end, and the scene's
 *   bare pod, its own lane, keeps its hashes there;
 * - **a dotted lane keeps its start instead** (#210), by the name's shape: a
 *   name whose first DNS label is at most HEAD_MAX (20) characters draws
 *   `data-cut-name-start`, whole, inside its name's box, the rest giving way
 *   at its end. The scene's two API services share their first label
 *   (`v1beta1`): the label after it (`data-cut-name-next`) gives way only
 *   after the rest, so at least two characters of it are drawn, and differ.
 *
 * Nothing here passes for want of an end or a start: a name without the one
 * its shape calls for, where it is cut, fails, so a renamed
 * `data-cut-name-end` or `data-cut-name-start` fails the spec.
 */
for (const width of [1440, 1024, 390]) {
  test(`long names keep the page in its width and every name its end, at ${String(width)}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=extra-events-long');
    await page.waitForSelector('[data-cause]');
    // Unfold the first cause: its objects are the rows with the longest names.
    await page.locator('[data-cause] > button').first().click();
    await page.waitForSelector('[data-group]');

    const reading = await page.evaluate((viewport) => {
      /** Where a name's end sits against the name's box and its container. */
      const ends = (container: HTMLElement) => {
        const name = container.querySelector<HTMLElement>('[data-cut-name]');
        const end = name?.querySelector<HTMLElement>('[data-cut-name-end]') ?? null;
        const start = name?.querySelector<HTMLElement>('[data-cut-name-start]') ?? null;
        const next = name?.querySelector<HTMLElement>('[data-cut-name-next]') ?? null;
        const rest = start === null || start === undefined ? null : (name?.lastElementChild ?? null);
        const box = name?.getBoundingClientRect();
        const outer = container.getBoundingClientRect();
        const endBox = end?.getBoundingClientRect();
        const startBox = start?.getBoundingClientRect();
        const restBox = rest?.getBoundingClientRect();
        const nextBox = next?.getBoundingClientRect();
        const line = name === null || name === undefined ? 0 : parseFloat(getComputedStyle(name).lineHeight);
        return {
          // One line: a name that wraps at its hyphens overlaps the next lane.
          oneLine: box === undefined || box.height <= line + 1,
          title: name?.getAttribute('title') ?? '',
          text: name?.textContent ?? '',
          hasEnd: end !== null,
          end: end?.textContent ?? '',
          // The end is drawn whole: not clipped within itself, inside the
          // name's box, and the name's box inside its row or lane. No end is
          // no end drawn whole.
          endWhole: end !== null && end.scrollWidth <= end.clientWidth + 0.5,
          endInName: endBox !== undefined && box !== undefined && endBox.left >= box.left - 0.5 && endBox.right <= box.right + 0.5,
          nameInside: box === undefined || box.right <= outer.right + 0.5,
          // The head-kept layout: the start drawn whole inside the name's box,
          // the rest after it and inside the box too, giving way at its end.
          hasStart: start !== null,
          start: start?.textContent ?? '',
          startWhole: start !== null && start.scrollWidth <= start.clientWidth + 0.5,
          startInName: startBox !== undefined && box !== undefined && startBox.left >= box.left - 0.5 && startBox.right <= box.right + 0.5,
          restAfter: restBox !== undefined && startBox !== undefined && box !== undefined && restBox.left >= startBox.right - 0.5 && restBox.right <= box.right + 0.5,
          // The labels after the first, which give way after the rest: how
          // much of them is drawn, and that it is inside the name's box.
          next: next?.textContent ?? '',
          nextDrawn: next === null ? 0 : next.clientWidth,
          // Cut, and drawn cut: clipped at its box with an ellipsis, never
          // spilling over what follows it.
          nextCut: next !== null && next.scrollWidth > next.clientWidth + 0.5,
          nextClipped: next !== null && getComputedStyle(next).overflowX === 'hidden' && getComputedStyle(next).textOverflow === 'ellipsis',
          nextInName: nextBox === undefined || (box !== undefined && nextBox.left >= (startBox?.right ?? box.left) - 0.5 && nextBox.right <= box.right + 0.5),
        };
      };
      const rows = [...document.querySelectorAll<HTMLElement>('[data-group]')].map((row) => {
        const count = row.querySelector<HTMLElement>('[data-group-count]');
        return {
          ...ends(row),
          height: row.getBoundingClientRect().height,
          line: parseFloat(getComputedStyle(row).lineHeight),
          countWhole: count !== null && count.scrollWidth <= count.clientWidth + 1,
          countInside: count !== null && count.getBoundingClientRect().right <= row.getBoundingClientRect().right + 1,
        };
      });
      const lanes = [...document.querySelectorAll<HTMLElement>('[data-workload]')].map(ends);
      const past = [...document.querySelectorAll<HTMLElement>('body *')].filter((e) => e.getBoundingClientRect().right > viewport + 1).length;
      return { rows, lanes, past };
    }, width);

    expect(await sideways(page), 'the page scrolls sideways').toBe(0);
    expect(reading.past, 'something is drawn past the right edge').toBe(0);
    expect(reading.rows.length).toBeGreaterThan(0);
    expect(reading.lanes.length).toBeGreaterThan(0);
    for (const row of reading.rows) {
      // On a phone the name has a line of its own.
      expect(row.height, 'an object row wraps').toBeLessThan(row.line * (width < 640 ? 3 : 2) + 8);
      expect(row.countWhole && row.countInside, 'a row cuts its count and age').toBe(true);
      expect(row.text).toBe(row.title);
      expect(row.end, `${row.title}: a pod keeps its ReplicaSet and pod hashes`).toMatch(/^-[0-9a-z]{9}-[0-9a-z]{5}$/);
      expect([row.endWhole, row.endInName, row.nameInside, row.oneLine], `${row.title}: its end is cut, or it wraps, on its row`).toEqual([true, true, true, true]);
    }
    // A name of 24 characters or fewer is drawn whole, with no end of its own (`tailOf`).
    const cut = reading.lanes.filter((lane) => lane.title.length > 24);
    expect(cut.length, 'no lane is long enough to be cut, so no lane end is tested').toBeGreaterThan(0);
    expect(
      reading.lanes.some((lane) => /^-[0-9a-z]{9}-[0-9a-z]{5}$/.test(lane.end)),
      'no lane keeps a ReplicaSet and pod hash as its end',
    ).toBe(true);
    for (const lane of reading.lanes) {
      expect(lane.text).toBe(lane.title);
      expect([lane.nameInside, lane.oneLine], `${lane.title}: it is cut, or it wraps, on its lane`).toEqual([true, true]);
    }
    // A dotted name whose first label fits HEAD_MAX keeps its start (`headOf`); any other keeps its end.
    const headKept = (title: string) => title.indexOf('.') > 0 && title.indexOf('.') <= 20;
    for (const lane of cut.filter((one) => !headKept(one.title))) {
      expect([lane.hasEnd, lane.endWhole, lane.endInName], `${lane.title}: its end is missing or cut, on its lane`).toEqual([true, true, true]);
    }
    const dotted = cut.filter((one) => headKept(one.title));
    expect(dotted.length, 'no dotted lane, so the head-kept layout is not measured').toBeGreaterThanOrEqual(2);
    for (const lane of dotted) {
      expect(lane.title.startsWith(lane.start) && lane.title[lane.start.length] === '.', `${lane.title}: it keeps ${lane.start}, not whole labels of its start`).toBe(true);
      expect([lane.hasStart, lane.startWhole, lane.startInName, lane.restAfter, lane.nextInName, lane.hasEnd], `${lane.title}: its start is missing or cut, on its lane`).toEqual([true, true, true, true, true, false]);
    }
    const versions = dotted.filter((lane) => lane.title.startsWith('v1beta1.'));
    expect(versions.length, 'the two API services are not both drawn').toBe(2);
    expect(new Set(versions.map((lane) => `${lane.start}${lane.next}`)).size, 'two API services of one version keep the same start').toBe(2);
    // The `v1alpha1` pair's second labels are the longest: the name has a line
    // of its own on a phone, so neither is cut there, and the two differ.
    const narrow = dotted.filter((lane) => lane.title.startsWith('v1alpha1.'));
    expect(narrow.length, 'the two v1alpha1 API services are not both drawn').toBe(2);
    for (const lane of narrow) {
      expect(lane.nextDrawn, `${lane.title}: the label after its version gives way before the rest`).toBeGreaterThanOrEqual(14);
      expect(lane.nextCut, `${lane.title}: the label after its version is cut`).toBe(false);
      expect(lane.nextClipped, `${lane.title}: the label after its version spills instead of being cut`).toBe(true);
    }
    expect(new Set(narrow.map((lane) => lane.next.slice(0, 2))).size, 'two API services cut on a narrow lane read the same').toBe(2);
    for (const lane of versions) {
      // Two characters of the next label, about 14px at text-xs: enough to tell `.c` from `.e`.
      expect(lane.nextDrawn, `${lane.title}: the label after its version gives way before the rest`).toBeGreaterThanOrEqual(14);
    }
  });
}

/**
 * A cause whose reason is long (`FailedDiscoveryCheck`) and that has no change
 * before it, at 390px with glyphs widened past the harness's fonts (#584):
 * the page draws no sideways scroll, the reason says itself whole on hover with
 * the event's message, and its count and summary stay whole inside the row.
 */
test('a long reason with no change before it keeps the page in its width, at 390px', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 900 });
  await page.goto('/?scene=extra-events-long');
  await page.waitForSelector('[data-cause="FailedDiscoveryCheck"]');
  await page.addStyleTag({ content: '* { letter-spacing: 0.05em !important; }' });
  await page.evaluate(async () => {
    await document.fonts.ready;
  });
  const reading = await page.evaluate(() => {
    const row = document.querySelector<HTMLElement>('[data-cause="FailedDiscoveryCheck"] > button');
    const reason = row?.querySelector<HTMLElement>('[data-cause-reason]') ?? null;
    const count = row?.querySelector<HTMLElement>('[data-cause-count]') ?? null;
    const summary = row?.querySelector<HTMLElement>('[data-cause-summary]') ?? null;
    const box = row?.getBoundingClientRect();
    const inside = (el: HTMLElement | null) => {
      const b = el?.getBoundingClientRect();
      return b !== undefined && box !== undefined && b.left >= box.left - 0.5 && b.right <= box.right + 0.5;
    };
    return {
      title: reason?.getAttribute('title') ?? '',
      countWhole: count !== null && count.scrollWidth <= count.clientWidth + 0.5 && inside(count),
      summaryWhole: summary !== null && summary.scrollWidth <= summary.clientWidth + 0.5 && inside(summary),
    };
  });
  expect(await sideways(page), 'the page scrolls sideways').toBeLessThanOrEqual(0);
  expect(reading.title.split('\n')[0], 'the reason is not whole on hover').toBe('FailedDiscoveryCheck');
  expect(reading.title, "the reason's hover hides the event's message").toContain('context deadline exceeded');
  expect(reading.countWhole, 'the count is cut or past the row').toBe(true);
  expect(reading.summaryWhole, 'the summary is cut or past the row').toBe(true);
});

/**
 * Long reasons with no change before them, at 360 and 390px, with the
 * harness's glyphs and with glyphs widened (#584): the page draws no sideways
 * scroll; a reason that fits a line alone is drawn whole, its summary going
 * to a line of its own rather than squeezing it; and a reason wider than a
 * line is cut at its end with an ellipsis, still wide enough to read.
 */
for (const width of [360, 390]) {
  for (const widened of [false, true]) {
    test(`a long reason is read whole, or cut with an ellipsis, at ${String(width)}px${widened ? ', glyphs widened' : ''}`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto('/?scene=extra-events-reasons');
      await page.waitForSelector('[data-cause="FailedGetResourceMetric"]');
      if (widened) await page.addStyleTag({ content: '* { letter-spacing: 0.05em !important; }' });
      await page.evaluate(async () => {
        await document.fonts.ready;
      });
      const reading = await page.evaluate(() => {
        const rows = ['FailedGetResourceMetric', 'ProvisioningFailed', 'FailedAttachVolumeBecauseTheMultiAttachLimitWasReached', 'ReconcileError'].map((name) => {
          const row = document.querySelector<HTMLElement>(`[data-cause="${name}"] > button`);
          const box = row?.getBoundingClientRect();
          const inside = (el: HTMLElement | null) => {
            const b = el?.getBoundingClientRect();
            return b !== undefined && box !== undefined && b.left >= box.left - 0.5 && b.right <= box.right + 0.5;
          };
          const whole = (el: HTMLElement | null) => el !== null && el.scrollWidth <= el.clientWidth + 0.5 && inside(el);
          const reason = row?.querySelector<HTMLElement>('[data-cause-reason]') ?? null;
          const style = reason === null ? null : getComputedStyle(reason);
          const summary = row?.querySelector<HTMLElement>('[data-cause-summary]') ?? null;
          const word = summary?.firstElementChild as HTMLElement | null | undefined;
          const wordStyle = word === null || word === undefined ? null : getComputedStyle(word);
          return {
            name,
            reasonWhole: whole(reason),
            reasonCut: reason !== null && reason.scrollWidth > reason.clientWidth + 0.5,
            reasonDrawn: reason?.clientWidth ?? 0,
            ellipsis: style?.textOverflow === 'ellipsis' && style.overflowX === 'hidden',
            countWhole: whole(row?.querySelector<HTMLElement>('[data-cause-count]') ?? null),
            summaryWhole: whole(summary),
            summaryInside: inside(summary),
            wordTitled: word !== null && word !== undefined && word.getAttribute('title') === word.textContent,
            wordCut: word !== null && word !== undefined && word.scrollWidth > word.clientWidth + 0.5 && wordStyle?.textOverflow === 'ellipsis',
            ageWhole: whole((summary?.lastElementChild as HTMLElement | null | undefined) ?? null),
          };
        });
        return { rows };
      });
      expect(await sideways(page), 'the page scrolls sideways').toBeLessThanOrEqual(0);
      const [metric, provisioning, longest, custom] = reading.rows;
      for (const row of [metric, provisioning]) {
        expect([row?.reasonWhole, row?.countWhole, row?.summaryWhole], `${row?.name ?? ''}: reason, count, summary whole`).toEqual([true, true, true]);
      }
      expect([longest?.reasonCut, longest?.ellipsis], 'the reason wider than a line is not cut with an ellipsis').toEqual([true, true]);
      // Some 20 characters of text-sm: enough to read what kind of failure it is.
      expect(longest?.reasonDrawn ?? 0, 'the cut reason is drawn too narrow to read').toBeGreaterThanOrEqual(150);
      expect([longest?.countWhole, longest?.summaryWhole], 'the cut reason took its count or summary with it').toEqual([true, true]);
      // A summary wider than a line stays in the row: its objects word is cut, its age whole.
      expect([custom?.reasonWhole, custom?.summaryInside, custom?.wordCut, custom?.ageWhole], 'the custom kind: reason, summary in the row, word cut, age whole').toEqual([true, true, true, true]);
      expect(custom?.wordTitled, 'the cut objects word is not whole on hover').toBe(true);
    });
  }
}

/**
 * The same with a change before them, at 360 and 390px, with the harness's
 * glyphs and with glyphs widened: the page draws no sideways scroll, and a
 * long reason with its count is whole, its summary inside the row on a line of
 * its own. In a summary wider than a line, `since …` gives way first, then the
 * objects word, each whole on hover; the age stays whole.
 */
for (const width of [360, 390]) {
  for (const widened of [false, true]) {
    test(`a long reason with a change before it keeps the page in its width, at ${String(width)}px${widened ? ', glyphs widened' : ''}`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto('/?scene=extra-events-reasons');
      await page.waitForSelector('[data-cause="FailedCreatePodSandBox"]');
      if (widened) await page.addStyleTag({ content: '* { letter-spacing: 0.05em !important; }' });
      await page.evaluate(async () => {
        await document.fonts.ready;
      });
      const reading = await page.evaluate(() => {
        const rows = ['FailedCreatePodSandBox', 'ReconcileStalled'].map((name) => {
          const row = document.querySelector<HTMLElement>(`[data-cause="${name}"] > button`);
          const box = row?.getBoundingClientRect();
          const inside = (el: HTMLElement | null) => {
            const b = el?.getBoundingClientRect();
            return b !== undefined && box !== undefined && b.left >= box.left - 0.5 && b.right <= box.right + 0.5;
          };
          const whole = (el: HTMLElement | null) => el !== null && el.scrollWidth <= el.clientWidth + 0.5 && inside(el);
          const find = (part: string) => row?.querySelector<HTMLElement>(`[data-cause-${part}]`) ?? null;
          const summary = find('summary');
          const word = find('objects');
          return {
            text: summary?.textContent ?? '',
            count: find('count')?.textContent ?? '',
            reasonWhole: whole(find('reason')),
            countWhole: whole(find('count')),
            summaryWhole: whole(summary),
            wordWhole: whole(word),
            wordTitle: word?.getAttribute('title') ?? '',
            word: word?.textContent ?? '',
            sinceDrawn: find('since')?.clientWidth ?? 0,
            sinceWhole: whole(find('since')),
            lineFull: summary !== null && (summary.parentElement?.getBoundingClientRect().right ?? Infinity) - summary.getBoundingClientRect().right <= 2,
            sinceTitle: find('since')?.getAttribute('title') ?? '',
            ageWhole: whole((summary?.lastElementChild as HTMLElement | null | undefined) ?? null),
          };
        });
        return { rows };
      });
      expect(await sideways(page), 'the page scrolls sideways').toBeLessThanOrEqual(0);
      const [sandbox, stalled] = reading.rows;
      expect(sandbox?.count).toBe('× 277');
      expect(sandbox?.text).toMatch(/^9 pods · since rollout checkout-api rev\. 7 · /);
      expect(
        [sandbox?.reasonWhole, sandbox?.countWhole, sandbox?.summaryWhole, sandbox?.wordWhole, sandbox?.ageWhole],
        'reason, count, summary in the row, objects word, age whole',
      ).toEqual([true, true, true, true, true]);
      // The change's name is cut only where its line is full, which the font decides, and is whole on hover.
      expect(sandbox?.sinceWhole === true || sandbox?.lineFull === true, 'the change is cut on a line with room for it').toBe(true);
      expect(sandbox?.sinceDrawn ?? 0, 'the change is drawn too narrow to read').toBeGreaterThanOrEqual(100);
      expect(sandbox?.sinceTitle, 'the change is not whole on hover').toBe('since rollout checkout-api rev. 7');
      expect([stalled?.reasonWhole, stalled?.countWhole, stalled?.summaryWhole, stalled?.ageWhole], 'the custom kind: reason, count, summary in the row, age whole').toEqual([true, true, true, true]);
      expect(stalled?.wordWhole, 'the custom kind is not cut: its hover is not tested').toBe(false);
      expect(stalled?.wordTitle, 'the cut objects word is not whole on hover').toBe(stalled?.word);
      expect(stalled?.sinceDrawn ?? 0, 'the change is gone from the row').toBeGreaterThanOrEqual(60);
    });
  }
}

/**
 * An open cause row says itself whole without a hover, for a finger, at 390px:
 * its reason and its summary wrap, a word longer than a line included, with
 * nothing cut and no sideways scroll. Closed again, it has its former height.
 * With the harness's font, with glyphs widened, and with a wider font.
 */
const FONTS = [
  ['', ''],
  [', glyphs widened', '* { letter-spacing: 0.05em !important; }'],
  [', in a wide font', "* { font-family: 'DejaVu Sans', Verdana, sans-serif !important; }"],
] as const;
for (const [name, style] of FONTS) {
  test(`an open cause row cuts nothing, at 390px${name}`, async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 900 });
    await page.goto('/?scene=extra-events-reasons');
    await page.waitForSelector('[data-cause="ReconcileStalled"]');
    if (style !== '') await page.addStyleTag({ content: style });
    await page.evaluate(async () => {
      await document.fonts.ready;
    });
    for (const cause of ['ReconcileStalled', 'FailedAttachVolumeBecauseTheMultiAttachLimitWasReached']) {
      const button = page.locator(`[data-cause="${cause}"] > button`);
      const read = () =>
        button.evaluate((row) => {
          const box = row.getBoundingClientRect();
          const cut: string[] = [];
          for (const part of ['reason', 'summary']) {
            const el = row.querySelector<HTMLElement>(`[data-cause-${part}]`);
            if (el === null) throw new Error(`no ${part}`);
            // Itself, what it holds and what holds it: any of them may cut.
            const boxes = [el, ...el.querySelectorAll<HTMLElement>('*')];
            for (let up = el.parentElement; up !== null && up !== row; up = up.parentElement) boxes.push(up);
            for (const one of boxes) {
              if (one.scrollWidth > one.clientWidth && getComputedStyle(one).display !== 'inline') cut.push(`${part}: ${one.textContent ?? ''}`);
            }
            // The text as laid out, which an inline box's own widths do not say.
            const text = document.createRange();
            text.selectNodeContents(el);
            for (const line of text.getClientRects()) {
              if (line.left < box.left - 0.5 || line.right > box.right + 0.5) cut.push(`${part}: past the row`);
            }
          }
          return { cut, height: box.height };
        });
      const closed = await read();
      expect(closed.cut.length, `${cause}: nothing is cut closed, so nothing is tested open`).toBeGreaterThan(0);
      await button.click();
      await expect(button).toHaveAttribute('aria-expanded', 'true');
      const opened = await read();
      expect(opened.cut, `${cause}: open, a part is still cut`).toEqual([]);
      expect(await sideways(page), `${cause}: open, the page scrolls sideways`).toBeLessThanOrEqual(0);
      expect(opened.height, `${cause}: open, it does not wrap`).toBeGreaterThan(closed.height);
      await button.click();
      await expect(button).toHaveAttribute('aria-expanded', 'false');
      expect((await read()).height, `${cause}: closed again, its height changed`).toBe(closed.height);
    }
  });
}

/**
 * The objects of an open cause row on a phone: a short kind stays on one line,
 * a kind longer than its floor wraps, and beside either the namespace and the
 * count are drawn, the name whole on its own line, with no sideways scroll.
 * The three share a baseline, a wrapped kind by its first line, and a kind only
 * wraps once no room is left beside it. A pod's row is also read with its kind
 * written as each of the usual ones, and between a namespace too long to
 * draw and a wide count.
 */
const SHORT_KINDS = ['Pod', 'Node', 'Job', 'Service', 'DaemonSet', 'Deployment'];
for (const width of [320, 360, 390]) {
  for (const [name, style] of FONTS) {
    test(`an open cause row's objects keep a short kind on one line, at ${String(width)}px${name}`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      for (const [scene, cause] of [['extra-events', 'BackOff'], ['extra-events-reasons', 'ReconcileStalled']] as const) {
        await page.goto(`/?scene=${scene}`);
        const button = page.locator(`[data-cause="${cause}"] > button`);
        await button.waitFor();
        if (style !== '') await page.addStyleTag({ content: style });
        await page.evaluate(async () => {
          await document.fonts.ready;
        });
        await button.click();
        await page.locator(`[data-cause="${cause}"] [data-group]`).first().waitFor();
        const read = async (as?: string, namespace?: string) => ({
          sideways: await sideways(page),
          ...(await page.evaluate(
            ([of, written, within]) => {
              const kinds = [...document.querySelectorAll<HTMLElement>(`[data-cause="${of}"] [data-group-kind]`)];
              if (written !== undefined) for (const kind of kinds) kind.textContent = written;
              /** Where an element's first line stands. */
              const baseline = (el: HTMLElement | null): number => {
                const mark = document.createElement('span');
                mark.style.display = 'inline-block';
                el?.prepend(mark);
                const at = mark.getBoundingClientRect().bottom;
                mark.remove();
                return at;
              };
              if (within !== undefined) {
                for (const one of document.querySelectorAll(`[data-cause="${of}"] [data-group-namespace]`)) one.textContent = within;
                for (const one of document.querySelectorAll(`[data-cause="${of}"] [data-group-count]`)) one.textContent = '× 12345 · 14 min';
              }
              const rows = kinds.map((kind) => {
                const row = kind.closest<HTMLElement>('[data-group]');
                const find = (part: string) => row?.querySelector<HTMLElement>(part) ?? null;
                const text = document.createRange();
                text.selectNodeContents(kind);
                const lines = [...text.getClientRects()];
                const box = kind.getBoundingClientRect();
                const count = find('[data-group-count]')?.getBoundingClientRect();
                const cutName = find('[data-cut-name]');
                const space = find('[data-group-namespace]');
                const counted = document.createRange();
                counted.selectNodeContents(find('[data-group-count]') ?? kind);
                const stands = [kind, space, find('[data-group-count]')].map(baseline);
                return {
                  kind: kind.textContent ?? '',
                  lines: new Set(lines.map((line) => Math.round(line.top))).size,
                  kindInside: lines.every((line) => line.right <= box.right + 0.5),
                  namespace: space?.clientWidth ?? 0,
                  namespaceWhole: space !== null && space.scrollWidth <= space.clientWidth,
                  apart: Math.max(...stands) - Math.min(...stands),
                  unused: counted.getBoundingClientRect().left - (space?.getBoundingClientRect().right ?? 0),
                  countInside: count !== undefined && count.width > 0 && count.right <= Math.min(row?.getBoundingClientRect().right ?? 0, window.innerWidth) + 0.5,
                  nameUnder: (cutName?.getBoundingClientRect().top ?? 0) >= box.bottom - 0.5,
                };
              });
              return { rows };
            },
            [cause, as, namespace] as const,
          )),
        });
        const check = (reading: Awaited<ReturnType<typeof read>>, short: boolean, whole = true): void => {
          expect(reading.rows.length).toBeGreaterThan(0);
          expect(reading.sideways, `${cause}: the page scrolls sideways`).toBeLessThanOrEqual(0);
          for (const row of reading.rows) {
            if (short) expect(row.lines, `${row.kind} is on several lines`).toBe(1);
            else {
              expect(row.lines, `${row.kind} does not wrap`).toBeGreaterThan(1);
              expect(row.unused, `${row.kind} wraps with room left before the count`).toBeLessThanOrEqual(9);
            }
            expect(row.apart, `${row.kind}: kind, namespace and count are not on one baseline`).toBeLessThanOrEqual(0.5);
            if (whole) expect(row.namespaceWhole, `${row.kind}: its namespace is cut`).toBe(true);
            expect([row.kindInside, row.countInside, row.nameUnder], `${row.kind}: kind in its column, count in the row, name under them`).toEqual([true, true, true]);
            expect(row.namespace, `${row.kind}: its namespace has no room`).toBeGreaterThanOrEqual(24);
          }
        };
        if (cause === 'BackOff') {
          check(await read(), true);
          for (const kind of SHORT_KINDS) check(await read(kind), true);
          check(await read('Deployment', 'a-namespace-longer-than-a-phone-has-room-for'), true, false);
        } else {
          check(await read(), false);
        }
      }
    });
  }
}

/**
 * The timeline in the whole console, its rail and menu open beside it: a long
 * workload name leaves its namespace room, and stays in its own column. Every
 * namespace draws its whole text, or at least 96px of it; no name and no
 * namespace passes its plate, and no two of one plate are drawn over each other.
 */
for (const width of [800, 1024, 1440]) {
  test(`a long workload name leaves its namespace room, at ${String(width)}px in the console`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-events-long');
    await page.waitForSelector('[data-workload-namespace]');
    const plates = await page.evaluate(() =>
      [...document.querySelectorAll<HTMLElement>('[data-workload]')].flatMap((plate) => {
        const namespace = plate.querySelector<HTMLElement>('[data-workload-namespace]');
        const name = plate.querySelector<HTMLElement>('[data-cut-name]');
        if (namespace === null || name === null) return [];
        const [outer, a, b] = [plate, name, namespace].map((each) => each.getBoundingClientRect()) as [DOMRect, DOMRect, DOMRect];
        return [
          {
            title: name.getAttribute('title') ?? '',
            width: b.width,
            wanted: Math.min(96, namespace.scrollWidth),
            inside: a.right <= outer.right + 0.5 && b.right <= outer.right + 0.5,
            apart: a.right <= b.left + 0.5 || b.right <= a.left + 0.5 || a.bottom <= b.top + 0.5 || b.bottom <= a.top + 0.5,
          },
        ];
      }),
    );
    expect(plates.length).toBeGreaterThan(0);
    for (const plate of plates) {
      expect(plate.width, `${plate.title}: its namespace has no room`).toBeGreaterThanOrEqual(plate.wanted - 0.5);
      expect([plate.inside, plate.apart], `${plate.title}: a name passes its plate, or lies over its namespace`).toEqual([true, true]);
    }
  });
}

/* The changes stand above the chart: one that left the page, or a line that
   wrapped, moved the chart from under the finger that was choosing on it. */
for (const scene of ['extra-events', 'extra-events-nodes']) {
  for (const width of [320, 390, 820, 1280]) {
    test(`the chart stays under the finger in ${scene}, at ${String(width)}px`, async ({ page }) => {
      await page.setViewportSize({ width, height: 1400 });
      await page.goto(`/?scene=${scene}`);
      await page.waitForSelector('[data-correlation]');
      const top = () => page.locator('[data-brush]').evaluate((el) => Math.trunc(el.getBoundingClientRect().top));
      const drag = async (name: string, to: number) => {
        const before = await top();
        const handle = await page.getByRole('slider', { name }).boundingBox();
        const strip = await page.locator('[data-brush] > div').first().boundingBox();
        if (handle === null || strip === null) throw new Error('no chart');
        const y = handle.y + handle.height / 2;
        const from = handle.x + handle.width / 2;
        const tops = new Set<number>();
        await page.mouse.move(from, y);
        await page.mouse.down();
        for (let i = 1; i <= 20; i++) {
          await page.mouse.move(from + ((strip.x + strip.width * to - from) * i) / 20, y);
          tops.add(await top());
        }
        expect([...tops], name).toEqual([before]);
        await page.mouse.up();
      };
      await drag('Time: to', 0.4);
      await drag('Time: from', 0.3);
      await drag('Time: to', 0.9);
      // Let go, the panel has its own height again.
      expect(await page.locator('[data-correlations]').evaluate((el) => el.style.height)).toBe('');
    });
  }
}

/* Scrolled to the chart: the browser held the page by a change that went to
   another place, and a page that got shorter brought the chart down. */
test.describe('scrolled to the chart, it stays under what holds it', () => {
  test.use({ hasTouch: true });
  for (const by of ['the mouse', 'a finger'] as const) {
    test(`${by}, at 390px`, async ({ page }) => {
      await page.setViewportSize({ width: 390, height: 900 });
      await page.goto('/?scene=console-extra-events-nodes');
      const handle = page.getByRole('slider', { name: 'Time: to' });
      await handle.evaluate((el) => el.scrollIntoView({ block: 'center' }));
      const brush = page.locator('[data-brush]');
      const top = () => brush.evaluate((el) => Math.round(el.getBoundingClientRect().top));
      const box = await handle.boundingBox();
      const strip = await brush.locator('> div').first().boundingBox();
      if (box === null || strip === null) throw new Error('no chart');
      const before = await top();
      const from = box.x + box.width / 2;
      const y = box.y + box.height / 2;
      const cdp = await page.context().newCDPSession(page);
      const finger = (type: 'touchStart' | 'touchMove' | 'touchEnd', x?: number) => cdp.send('Input.dispatchTouchEvent', { type, touchPoints: x === undefined ? [] : [{ x, y }] });
      if (by === 'a finger') await finger('touchStart', from);
      else {
        await page.mouse.move(from, y);
        await page.mouse.down();
      }
      const tops = new Set<number>();
      for (let i = 1; i <= 20; i++) {
        const x = from + ((strip.x + 1 - from) * i) / 20;
        await (by === 'a finger' ? finger('touchMove', x) : page.mouse.move(x, y));
        tops.add(await top());
      }
      // Few events are left: it did move.
      expect(Number((await brush.getAttribute('data-brush'))?.split('-')[1])).toBeLessThan(3);
      expect([...tops]).toEqual([before]);
      await (by === 'a finger' ? finger('touchEnd') : page.mouse.up());
    });
  }
});

/* What the page keeps on the panel of the changes and on what is under it. */
const kept = (page: Page) =>
  page.locator('[data-events]').evaluate((all) =>
    [all.querySelector<HTMLElement>('[data-correlations]'), all.querySelector<HTMLElement>('[data-timeline]')?.parentElement].map((el) => [el?.style.height, el?.style.minHeight, el?.style.getPropertyValue('overflow-anchor')].join('')),
  );

/* A press takes the keyboard from a handle: the height a key had kept stayed on
   the panel, with nothing in it. */
for (const width of [320, 390]) {
  test(`a key, then a press on the chart, leave no empty room, at ${String(width)}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-events-nodes');
    const handle = page.getByRole('slider', { name: 'Time: from' });
    await handle.focus();
    await handle.evaluate((el) => el.scrollIntoView({ block: 'center' }));
    const height = () => page.locator('[data-correlations]').evaluate((el) => el.getBoundingClientRect().height);
    const whole = await height();
    for (let i = 0; i < 38 && (await height()) <= whole; i++) await page.keyboard.press('ArrowRight');
    expect(await height()).toBeGreaterThan(whole);
    const strip = await page.locator('[data-brush] > div').first().boundingBox();
    if (strip === null) throw new Error('no chart');
    await page.mouse.click(strip.x + 1, strip.y + 10);
    await expect(page.locator('[data-brush]')).toHaveAttribute('data-brush', /^0-/);
    expect(await height()).toBe(whole);
    expect(await kept(page)).toEqual(['', '']);
  });
}

/* At the top of the page nothing above can be scrolled back, and the browser holds nothing by itself. */
for (const width of [320, 390]) {
  test(`the chart stays still under the keys from the top of the page, at ${String(width)}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 1000 });
    await page.goto('/?scene=console-extra-events-nodes');
    await page.waitForSelector('[data-brush]');
    // The three panels stand at one distance from each other, held or not.
    const [changes, line, causes] = await Promise.all(['[data-correlations]', '[data-timeline]', 'section[aria-label="Causes"]'].map((at) => page.locator(at).evaluate((el) => el.getBoundingClientRect().toJSON() as { top: number; bottom: number })));
    if (changes === undefined || line === undefined || causes === undefined) throw new Error('a panel is missing');
    expect(Math.round(causes.top - line.bottom)).toBe(Math.round(line.top - changes.bottom));
    const top = () => page.locator('[data-brush]').evaluate((el) => Math.round(el.getBoundingClientRect().top));
    for (const [name, there] of [['Time: to', 'ArrowLeft'], ['Time: from', 'ArrowRight']] as const) {
      await page.locator('#page').evaluate((el) => el.scrollTo(0, 0));
      const handle = page.getByRole('slider', { name });
      await handle.evaluate((el) => el.focus({ preventScroll: true }));
      const before = await top();
      const tops = new Set<number>();
      for (let i = 0; i < 39; i++) {
        await page.keyboard.press(there);
        tops.add(await top());
      }
      expect([...tops], name).toEqual([before]);
      await page.keyboard.press(there === 'ArrowLeft' ? 'End' : 'Home');
      await handle.blur();
    }
  });
}

/* A key may bring longer lines into the panel, or take them away: neither moves
   the chart between two presses, nor do the rows under it that leave the page,
   and the handle left, the panel has its height. */
for (const scene of ['extra-events', 'extra-events-nodes', 'extra-events-long', 'console-extra-events-nodes']) {
  for (const width of [320, 390]) {
    test(`the chart stays still under the keys in ${scene}, at ${String(width)}px`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=${scene}`);
      await page.waitForSelector('[data-brush]');
      const top = () => page.locator('[data-brush]').evaluate((el) => Math.round(el.getBoundingClientRect().top));
      const height = () => page.locator('[data-correlations]').evaluate((el) => el.getBoundingClientRect().height);
      const whole = await height();
      for (const [name, there, back] of [['Time: to', 'ArrowLeft', 'End'], ['Time: from', 'ArrowRight', 'Home']] as const) {
        const handle = page.getByRole('slider', { name });
        await handle.focus();
        await handle.evaluate((el) => el.scrollIntoView({ block: 'center' }));
        const before = await top();
        const tops: number[] = [];
        const heights = [await height()];
        for (let i = 0; i < 39; i++) {
          await page.keyboard.press(there);
          tops.push(await top());
          heights.push(await height());
        }
        await page.keyboard.press(back);
        tops.push(await top());
        expect([...new Set(tops)], name).toEqual([before]);
        expect(heights, `${name}, the panel only grows`).toEqual([...heights].sort((a, b) => a - b));
        await handle.blur();
        expect(await height(), `${name}, left`).toBe(whole);
        expect(await kept(page), `${name}, left`).toEqual(['', '']);
      }
    });
  }
}

/* Let go, the panel of the changes grows for the lines a part of the time brings
   first: held to its height, it cut the last of them. */
for (const width of [320, 390]) {
  test(`no change is cut while a part of the time is chosen, at ${String(width)}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=extra-events-nodes');
    await page.waitForSelector('[data-correlation]');
    const cut = () =>
      page.locator('[data-correlations]').evaluate((panel) => {
        const more = panel.querySelector('[data-correlations-more]');
        if (more !== null && more.getBoundingClientRect().bottom > panel.getBoundingClientRect().bottom + 1) return ['the rest'];
        const end = (more ?? panel).getBoundingClientRect()[more === null ? 'bottom' : 'top'];
        return [...panel.querySelectorAll('[data-correlation]')].map((line) => Math.trunc(line.getBoundingClientRect().bottom - end)).filter((past) => past > 0);
      });
    for (const [name, key] of [['Time: to', 'ArrowLeft'], ['Time: from', 'ArrowRight']] as const) {
      const handle = page.getByRole('slider', { name });
      for (let i = 0; i < 39; i++) {
        await handle.press(key);
        expect(await page.locator('[data-part] [data-correlation]').count()).toBeGreaterThan(0);
        expect(await cut(), `step ${String(i)} of ${name}`).toEqual([]);
        // A count stays on one line with its sign.
        const lines = await page.locator('[data-part] [data-reason-count]').evaluateAll((all) => all.map((el) => el.getClientRects().length > 1 || el.getBoundingClientRect().height > 1.9 * parseFloat(getComputedStyle(el).fontSize)));
        expect(lines, `counts at step ${String(i)} of ${name}`).not.toContain(true);
      }
      await handle.press(key === 'ArrowLeft' ? 'End' : 'Home');
    }
  });
}
