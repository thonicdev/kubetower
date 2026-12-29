import type { Cell as ExtraCell, ObjectAnswer } from '../app/extras/certmanager/data';
import type { Answer } from './answer';
import { CERTMANAGER_OVERVIEW } from './certmanager.fixture';
import { OVERVIEW_ANSWERS, OVERVIEW_CLUSTER } from './overview.fixture';
import { wordyAnswers } from './pods.fixture';
import { SITE_FAVOURITES, onTheFirstBar, shellReads, underTheSiteMenu } from './site.fixture';

/**
 * The Secrets list with Cert Manager's Expires column, and one Secret's page
 * with its Certificate tab, in the whole console: the two pictures of
 * `docs/EXTRAS.md`. The certificates are those of the extra's own page
 * (`certmanager.fixture.ts`), found by the Secret each one names; every other
 * Secret has no cell, as the server answers it. Fabricated.
 */

const CLUSTER = OVERVIEW_CLUSTER;
const LIST = `/api/c/${CLUSTER}/r/secrets`;
const TLS = 'ca.crt, tls.crt, tls.key';

/** Namespace, name, type, number of keys, their names, age. */
const SECRETS: readonly (readonly [string, string, string, string, string, string])[] = [
  ['payments', 'checkout-api-tls', 'kubernetes.io/tls', '3', TLS, '92d'],
  ['payments', 'invoices-tls', 'kubernetes.io/tls', '3', TLS, '78d'],
  ['payments', 'ledger-database', 'Opaque', '3', 'host, password, username', '130d'],
  ['identity', 'login-tls', 'kubernetes.io/tls', '3', TLS, '72d'],
  ['shop', 'images-tls', 'kubernetes.io/tls', '3', TLS, '85d'],
  ['shop', 'registry-pull', 'kubernetes.io/dockerconfigjson', '1', '.dockerconfigjson', '130d'],
  ['shop', 'search-tls', 'kubernetes.io/tls', '3', TLS, '64d'],
  ['shop', 'service-01-tls', 'kubernetes.io/tls', '3', TLS, '56d'],
  ['shop', 'storefront-session', 'Opaque', '1', 'signing-key', '41d'],
  ['shop', 'storefront-tls', 'kubernetes.io/tls', '3', TLS, '87d'],
];

const OPENED = { namespace: 'shop', name: 'storefront-tls' };

/** The certificate that names each Secret, as `extras/certmanager/objects.go` finds it. */
const certificateOf = (namespace: string, secret: string) =>
  CERTMANAGER_OVERVIEW.certificates.find((one) => one.namespace === namespace && one.secretName === secret);

const TONES: Readonly<Record<string, string>> = { expired: 'bad', week: 'bad', month: 'warn', later: 'ok' };

const CELLS = Object.fromEntries(
  SECRETS.flatMap(([namespace, name]): [string, ExtraCell][] => {
    const found = certificateOf(namespace, name);
    if (found === undefined) return [];
    return [[`${namespace}/${name}`, { text: found.band === 'expired' ? 'expired' : `${String(found.daysLeft)} d`, tone: TONES[found.band] ?? 'neutral' }]];
  }),
);

const plain = wordyAnswers('secrets');
const list = plain[LIST] as { data: object };

export const CERT_SECRETS_PATH = `/c/${CLUSTER}/secrets`;
export const CERT_SECRET_PATH = `${CERT_SECRETS_PATH}/${OPENED.namespace}/${OPENED.name}`;

const NAV = `/api/c/${CLUSTER}/nav`;
const shell = underTheSiteMenu({ ...OVERVIEW_ANSWERS, ...shellReads([CLUSTER]) }, CLUSTER, SITE_FAVOURITES);
const menu = shell[NAV] as { data: { groups: readonly { key: string; items: readonly unknown[] }[] } };

/** The site's menu, Cert Manager among its extras: on for the cluster. */
const NAV_ON = {
  ...menu,
  data: {
    ...menu.data,
    groups: menu.data.groups.map((one) => (one.key === 'extra' ? { ...one, items: [...one.items, { text: 'Cert Manager', href: `/c/${CLUSTER}/x/certmanager` }] } : one)),
  },
};

export const CERT_SECRETS_ANSWERS: Readonly<Record<string, unknown>> = {
  ...shell,
  [NAV]: NAV_ON,
  '/api/preferences': plain['/api/preferences'],
  ...onTheFirstBar(OVERVIEW_ANSWERS),
  [LIST]: {
    ...list,
    data: {
      ...list.data,
      bulk: { scope: `${CLUSTER}|secrets`, verbs: [{ verb: 'delete', label: 'Delete', permitted: true, destructive: true }] },
      rows: SECRETS.map(([namespace, name, type, keys, names, age]) => ({
        id: `${namespace}/${name}`,
        name,
        namespace,
        cells: {
          'name-0': { text: name },
          'namespace-1': { text: namespace },
          'type-2': { text: type },
          'keys-3': { text: keys },
          'key-names-4': { text: names },
          'age-5': { text: age },
        },
      })),
    },
  },
  [`${LIST}/${OPENED.namespace}/${OPENED.name}`]: {
    state: 'ok',
    data: {
      kind: 'secrets',
      ...OPENED,
      title: 'Secret',
      tabs: [
        { key: 'events', label: 'Events', lazy: false },
        { key: 'changes', label: 'Changes', lazy: true },
        { key: 'manifest', label: 'Manifest', lazy: true },
      ],
      sections: [],
      annotations: { 'cert-manager.io/certificate-name': 'storefront' },
      actions: [{ verb: 'delete', label: 'Delete', permitted: true, destructive: true, irreversible: true }],
    },
  } satisfies Answer<'/api/c/{cluster}/r/{kind}/{namespace}/{name}'>,
};

const opened = certificateOf(OPENED.namespace, OPENED.name);

export const CERT_SECRETS_EXTRA: Readonly<Record<string, unknown>> = {
  [`/x/${CLUSTER}/certmanager/cells?kind=secrets`]: CELLS,
  [`/x/${CLUSTER}/certmanager/objects/secrets/${OPENED.namespace}/${OPENED.name}`]: {
    now: CERTMANAGER_OVERVIEW.now,
    certificates: opened === undefined ? [] : [opened],
    chains: {},
  } satisfies ObjectAnswer,
};
