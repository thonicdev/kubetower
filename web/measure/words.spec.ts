import { expect, test } from '@playwright/test';
import { brokenWords, cutText } from './words';

/* What the checks of the narrow pages see, on a page made for them. */
test('a text past an edge is seen, one that says it goes on or scrolls is not', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 600 });
  const box = (style: string, text: string) => `<div style="width:60px;white-space:nowrap;${style}"><span>${text}</span></div>`;
  await page.setContent(
    `<body style="margin:0;font:14px sans-serif"><main style="width:300px;overflow:hidden auto">
      <header>${box('overflow:hidden', 'hidden by its own box')}</header>
      ${box('overflow:clip', 'clipped by its own box')}
      <p style="white-space:nowrap;width:10px;margin-left:200px">past the side of the page itself</p>
      ${box('overflow:hidden;text-overflow:ellipsis', 'one that ends in an ellipsis')}
      ${box('overflow:auto', 'one in a box that scrolls')}
      ${box('', 'one drawn over its box')}
      ${box('overflow:hidden;visibility:hidden', 'one that is not drawn')}
      <p>short</p></main></body>`,
  );
  expect(await cutText(page)).toEqual(['hidden by its own box', 'clipped by its own box', 'past the side of the page itself']);
});

test('a short word drawn on two lines is seen, a long one and a line between words are not', async ({ page }) => {
  await page.setContent('<body style="font:14px monospace"><main><p style="width:50px;overflow-wrap:anywhere">certificate</p><p style="width:50px">two words</p><p style="width:50px;overflow-wrap:anywhere">extraordinarily</p></main></body>');
  expect(await brokenWords(page)).toEqual([expect.stringMatching(/^certi.*\|.* in "certificate"$/)]);
});
