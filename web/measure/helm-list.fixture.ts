import type { Answer } from './answer';
import { OVERVIEW_ANSWERS, OVERVIEW_CLUSTER as CLUSTER } from './overview.fixture';
import { podsAnswers } from './pods.fixture';
import { onTheFirstBar } from './site.fixture';

const NOTE = 'Running: revision 40 is the one Helm marks deployed';

/** The Helm releases with one whose last upgrade failed, one that could not be read, and two that are well. All invented. */
const RELEASES = {
  state: 'ok',
  items: [
    { name: 'catalog', namespace: 'shop', revision: 12, deployedRevision: 12, status: 'deployed', state: 'ok', chart: 'catalog', chartVersion: '2.0.1', appVersion: '7.1.0', age: '3d' },
    { name: 'search', namespace: 'shop', revision: 3, deployedRevision: 3, status: 'deployed', state: 'ok', chart: 'search', chartVersion: '0.9.4', appVersion: '1.12.0', age: '21d' },
    // Listed by the name of its Secret: nothing else of it could be read.
    { name: 'sh.helm.release.v1.ledger.v7', namespace: 'payments', state: 'unreadable', reason: { code: 'undecodable', message: 'un-base64ing the release: illegal base64 data at input byte 4' } },
    { name: 'storefront', namespace: 'shop', revision: 41, deployedRevision: 40, status: 'failed', state: 'ok', chart: 'storefront', chartVersion: '1.4.2', appVersion: '4.2.0', age: '4m', note: NOTE },
  ],
} satisfies Answer<'/api/c/{cluster}/helm'>;

const listOf = (releases: Answer<'/api/c/{cluster}/helm'>) => ({
  at: `/c/${CLUSTER}/helm`,
  answers: { ...podsAnswers(false), ...onTheFirstBar(OVERVIEW_ANSWERS), [`/api/c/${CLUSTER}/helm`]: releases },
});

/** `count` releases, the first `kept` in the namespace shop, the others in payments: a search for shop keeps those. */
const many = (count: number, kept: number, noted: (at: number) => boolean) =>
  listOf({
    state: 'ok',
    items: Array.from({ length: count }, (_, at) => ({
      name: `app-${String(at).padStart(4, '0')}`,
      namespace: at < kept ? 'shop' : 'payments',
      revision: 41,
      chart: 'web',
      chartVersion: '1.4.2',
      appVersion: '4.2.0',
      age: '3d',
      state: 'ok' as const,
      ...(noted(at) ? { deployedRevision: 40, status: 'failed', note: NOTE } : { deployedRevision: 41, status: 'deployed' }),
    })),
  });

const column = (label: string, order: number) => ({
  key: label.toLowerCase(), label, order, visible: true, width: null, sortable: true, secondary: false, gauged: false, copyable: false, prose: false, role: order === 0 ? ('name' as const) : ('other' as const), filterable: order > 0,
});

export const HELM_LIST_SCENES = {
  'console-helm-list': listOf(RELEASES),
  'console-helm-two-columns': listOf({ ...RELEASES, columns: [column('Name', 0), column('Status', 1)], columnsCustomised: true }),
  // Longer than the list draws whole, with rows of two heights.
  'console-helm-one-note': many(150, 100, (at) => at === 80),
  'console-helm-notes-150': many(150, 100, () => true),
  'console-helm-notes-500': many(500, 100, () => true),
  'console-helm-notes-80': many(80, 65, () => true),
  'console-helm-some-notes': many(300, 100, (at) => at % 7 === 3),
};
