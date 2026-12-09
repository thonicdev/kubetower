// The website's screenshots: one entry per picture the site shows, the
// harness scene that draws it, and the size the site shows it at. Read by
// `shot-site.mjs`, which photographs them, and by `site.spec.ts`, which
// measures the same scenes at 1280 and 390.
//
// Each entry: `file`, the picture's name on the site; `scene`; `viewport`;
// `clock`, the instant the scene's fixture measures every time from; `ready`,
// selectors for the part of the page that arrives last; `act`, what a person
// does before the picture (open a menu, a shell), run on a Playwright page;
// and `layout`, a scene drawn for the site, which `site.spec.ts` measures.

/** The overview fixture's instant: every console scene dates from it. */
export const CONSOLE_CLOCK = '2026-09-18T09:14:20Z';
/** The extras fixture's instant (`shot-extras.mjs`). */
export const EXTRAS_CLOCK = '2026-03-11T09:40:00Z';

/** The two sizes the site shows: the hero's slider, and a card's preview. */
const HERO = { width: 1440, height: 860 };
const CARD = { width: 1708, height: 653 };

/** The pod the dock scenes open a shell or a log on (`site.fixture.ts`). */
const POD = 'checkout/checkout-api-7c9d5f8b6-2xk4p';

/** Opens the `⋯` of `POD`'s row and picks `entry`. */
async function fromRowMenu(page, entry) {
  const row = page.locator(`[data-rowid="${POD}"]`);
  await row.hover();
  await row.locator('[data-row-menu]').click();
  await page.getByRole('menuitem', { name: entry, exact: true }).click();
}

/** Moves the pointer to the empty middle of the top bar, over nothing that
 *  answers a hover, and takes the focus off the terminal, whose cursor would
 *  otherwise blink between two runs. */
async function settle(page) {
  await page.mouse.move(900, 18);
  await page.evaluate(() => {
    if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
  });
}

export const SITE_SHOTS = [
  { file: 'overview.png', scene: 'site-overview', viewport: HERO, clock: CONSOLE_CLOCK, ready: ['text=Kubernetes v1.31.4', 'text=Cluster totals over the last 6 hours'] },
  { file: 'drawer.png', scene: 'site-drawer', viewport: HERO, clock: CONSOLE_CLOCK, ready: ['text=checkout-api-config'], layout: true },
  {
    file: 'logs.png',
    scene: 'site-logs',
    viewport: HERO,
    clock: CONSOLE_CLOCK,
    ready: [`[data-rowid="${POD}"]`],
    layout: true,
    async act(page) {
      await fromRowMenu(page, 'Logs');
      await page.waitForSelector('text=api/shipping/quote', { timeout: 15_000 });
      await settle(page);
    },
  },
  { file: 'pods-arranged.png', scene: 'site-pods', viewport: CARD, clock: CONSOLE_CLOCK, ready: [`[data-rowid="${POD}"]`], layout: true },
  { file: 'clusters.png', scene: 'site-clusters', viewport: CARD, clock: CONSOLE_CLOCK, ready: ['[data-capacity="Memory"]'], layout: true },
  { file: 'reachability.png', scene: 'site-reachability', viewport: CARD, clock: CONSOLE_CLOCK, ready: ['[data-cluster-remedy]', '[data-capacity="Memory"]'], layout: true },
  { file: 'eks-nodes.png', scene: 'site-eks-nodes', viewport: CARD, clock: CONSOLE_CLOCK, ready: ['text=Ready,SchedulingDisabled'], layout: true },
  { file: 'helm-release.png', scene: 'site-helm-release', viewport: CARD, clock: CONSOLE_CLOCK, ready: ['text=Rollback to 10'], layout: true },
  {
    file: 'assistant.png',
    scene: 'site-assistant',
    viewport: CARD,
    clock: CONSOLE_CLOCK,
    ready: [`[data-rowid="${POD}"]`],
    layout: true,
    async act(page) {
      await page.getByRole('button', { name: 'Shell', exact: true }).click();
      await page.waitForSelector('.xterm-rows >> text=rollout undo', { timeout: 15_000 });
      await settle(page);
    },
  },
  {
    file: 'pod-shell.png',
    scene: 'site-pod-shell',
    viewport: CARD,
    clock: CONSOLE_CLOCK,
    ready: [`[data-rowid="${POD}"]`],
    layout: true,
    async act(page) {
      await fromRowMenu(page, 'Shell');
      await page.waitForSelector('.xterm-rows >> text=10.96.142.18', { timeout: 15_000 });
      await settle(page);
    },
  },
  { file: 'in-cluster.png', scene: 'site-in-cluster', viewport: CARD, clock: CONSOLE_CLOCK, ready: ['text=Kubernetes v1.31.4'], layout: true },
  { file: 'delivery-center.png', scene: 'extra-argocd', viewport: CARD, clock: EXTRAS_CLOCK, ready: ['[data-argo-project] [data-app]', '[data-argo-catalogue]'] },
];
