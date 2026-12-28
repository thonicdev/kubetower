import { NON_KIND_SEGMENTS } from '../router/routes';
import { kindOfHref } from './kindGlyph';

/** The kind a menu row opens, or `undefined` where it is not a kind: Overview
 *  (no segment), and Helm, port-forwards and an extension's pages, which the
 *  route table mounts under the cluster (`NON_KIND_SEGMENTS`). Only a kind has
 *  an occupancy. An extension's page can be a favorite too, kept beside the
 *  kinds (`favouriteExtras.ts`). */
export function kindSlugOf(href: string | undefined): string | undefined {
  const slug = kindOfHref(href);
  return slug === undefined || NON_KIND_SEGMENTS.includes(slug) ? undefined : slug;
}

/** Whether the menu leaves a kind out: the answer says it holds nothing the
 *  person may see, and it is not a favorite. The heading's page asks the same,
 *  so its tiles are the menu's rows. */
export function unusedKind(
  slug: string | undefined,
  kinds: Readonly<Record<string, { state: string }>>,
  isFavourite: (slug: string) => boolean,
): boolean {
  return slug !== undefined && kinds[slug]?.state === 'none' && !isFavourite(slug);
}
