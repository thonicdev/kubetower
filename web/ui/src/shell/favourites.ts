import type { NavGroup, Ref } from '../api';
import { extraFavouriteOfHref } from './favouriteExtras';
import { kindSlugOf } from './unusedKinds';

/** The rows of `slugs`, in that order, found among the groups and their
 *  sub-groups. A slug no group holds is skipped. */
export function favouriteRows(groups: readonly NavGroup[], slugs: readonly string[]): Ref[] {
  const found = new Map<string, Ref>();
  const walk = (group: NavGroup): void => {
    for (const item of group.items) {
      const slug = kindSlugOf(item.href) ?? extraFavouriteOfHref(item.href);
      if (slug !== undefined && !found.has(slug)) found.set(slug, item);
    }
    (group.groups ?? []).forEach(walk);
  };
  groups.forEach(walk);
  return slugs.flatMap((slug) => {
    const item = found.get(slug);
    return item === undefined ? [] : [item];
  });
}

/** The favorite entry a row of the Favorites section stands for: a kind's slug
 *  or an extra's `extra:<key>`. */
export function favouriteOf(item: Ref): string | undefined {
  return kindSlugOf(item.href) ?? extraFavouriteOfHref(item.href);
}
