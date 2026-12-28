import { useEffect, useRef, type ReactNode } from 'react';
import { Link } from 'react-router';

import { useNamespaces, useNav, useNavGroupsInHand, type Ref } from '../../api';
import { BreakableName } from '../../components/BreakableName';
import { Icon } from '../../components/Icon';
import { NamespaceMenu, namespaceNote, namespacesOf } from '../../components/NamespaceMenu';
import { Pill } from '../../components/Pill';
import { useUrlList } from '../../components/useUrlList';
import { Emblem } from '../../figures/Emblem';
import { focusRing } from '../../focus';
import { extraKeyOfHref } from '../../shell/favouriteExtras';
import { favouriteOf, favouriteRows } from '../../shell/favourites';
import { glyphForEntry } from '../../shell/kindGlyph';
import { useKindsChoice } from '../../shell/kindsMemory';
import { rememberNamespaces } from '../../shell/namespaceMemory';
import { rememberedGroup } from '../../shell/navMemory';
import { useDeclarePageFacts } from '../../shell/pageFacts';
import { useShell } from '../../shell/ShellContext';
import { kindSlugOf } from '../../shell/unusedKinds';
import { ValueView } from '../../state/Result';
import { useKindFigures, type KindFigures } from './data';
import { KindTile, NAME, TILE, TILES } from './KindTile';

/** A tile per favorite of the menu, in its order, kinds and extras together. */
export function FavouritesPage({ cluster }: { cluster: string }): ReactNode {
  const [namespaces, setNamespaces] = useUrlList('namespace');
  const nav = useNav(cluster);
  const available = useNamespaces(cluster);
  const choice = useKindsChoice(cluster);
  const groups = nav.data?.state === 'ok' ? nav.data.data.groups : [];
  // As the menu's own section: a custom resource is drawn once its heading was
  // opened, and never asked for here.
  const deferred = groups.filter((group) => group.deferred);
  const inHand = useNavGroupsInHand(
    cluster,
    deferred.map((group) => ({ key: group.key, snapshot: rememberedGroup(cluster, group.key) })),
  );
  const rows = favouriteRows([...groups, ...inHand.flatMap((group) => group ?? [])], choice.favourites);
  const slugs = rows.flatMap((row) => kindSlugOf(row.href) ?? []);
  const figures = useKindFigures(cluster, slugs, namespaces);
  const note = figures.data?.state === 'ok' ? figures.data.data.accessNote : undefined;
  // The tiles are there without them: an extra has no figure to wait for.
  // Those of the favorites there were a moment ago hold none for one just marked.
  const reading = (figures.data === undefined && !figures.isError) || figures.isPlaceholderData;
  useDeclarePageFacts({ title: 'Favorites' });
  const title = useRef<HTMLHeadingElement>(null);
  // The tile goes with its star: the keyboard goes to the next one, or the one before.
  const unmark = (favourite: string, star: HTMLElement): void => {
    const stars = [...(star.closest('ul')?.querySelectorAll<HTMLElement>('[data-star]') ?? [])];
    const at = stars.indexOf(star);
    (stars[at + 1] ?? stars[at - 1] ?? title.current)?.focus();
    choice.toggleFavourite(favourite);
  };

  const chosen = namespaces.join(',');
  useEffect(() => {
    if (chosen !== '') rememberNamespaces(cluster, 'pods', chosen.split(','));
  }, [cluster, chosen]);

  const tiles = (kinds: KindFigures['kinds']) => (
    <ul aria-label="Favorites" className={TILES}>
      {rows.map((row) => {
        const slug = kindSlugOf(row.href);
        const star = <Star item={row} onPress={unmark} />;
        return slug === undefined ? (
          <ExtraTile key={row.href} item={row} end={star} />
        ) : (
          <KindTile
            key={row.href}
            slug={slug}
            item={row}
            glyph={glyphForEntry(row.href, groups.find((group) => group.items.includes(row))?.key ?? '')}
            kind={kinds[slug]}
            reading={reading}
            namespaces={row.namespaced === true ? namespaces : []}
            end={star}
          />
        );
      })}
    </ul>
  );
  return (
    <div className="flex w-full min-w-0 flex-col gap-4 p-4" data-group-page="favourites">
      <header className="flex flex-wrap items-center gap-3">
        <span className="text-muted [--icon:calc(var(--spacing)*5)]">
          <Icon name="starred" />
        </span>
        <h1 ref={title} tabIndex={-1} className="text-xl font-medium outline-none">
          Favorites
        </h1>
        {note === undefined ? null : (
          <Pill neutral="muted" title={note}>
            Your namespaces
          </Pill>
        )}
        <span className="ml-auto">
          <NamespaceMenu
            available={namespacesOf(available.data)}
            note={namespaceNote(available.data)}
            selected={namespaces}
            onChange={(next) => {
              setNamespaces(next);
              rememberNamespaces(cluster, 'pods', next);
            }}
          />
        </span>
      </header>
      <ValueView query={nav} what="the menu">
        {() =>
          !choice.ready ? null : rows.length === 0 ? (
            <p className="text-sm text-muted">No favorites</p>
          ) : (
            <>
              {slugs.length === 0 || reading ? null : (
                <ValueView query={figures} what="the figures">
                  {() => null}
                </ValueView>
              )}
              {tiles(figures.data?.state === 'ok' ? figures.data.data.kinds : {})}
            </>
          )
        }
      </ValueView>
    </div>
  );
}

function Star({ item, onPress }: { item: Ref; onPress: (favourite: string, star: HTMLElement) => void }): ReactNode {
  return (
    <button
      type="button"
      data-star=""
      aria-pressed
      aria-label={`Favorite: ${item.text}`}
      title="A favorite. Press to unmark it."
      onKeyDown={(event) => {
        // Held down, Enter would press the star that takes the keyboard next.
        if (event.key === 'Enter' && event.repeat) event.preventDefault();
      }}
      onClick={(event) => {
        onPress(favouriteOf(item) ?? '', event.currentTarget);
      }}
      className={`relative z-10 -mr-1 grid size-8 shrink-0 place-items-center rounded-md text-accent hover:text-fg pointer-coarse:size-11 ${focusRing}`}
    >
      <Icon name="starred" />
    </button>
  );
}

function ExtraTile({ item, end }: { item: Ref; end: ReactNode }): ReactNode {
  const { extensions } = useShell();
  const key = extraKeyOfHref(item.href) ?? '';
  return (
    <li data-extra-tile={key} className={TILE}>
      <span className="grid size-9 shrink-0 place-items-center">
        <Emblem bare name={extensions.find((one) => one.key === key)?.emblem} of={key} />
      </span>
      <Link to={item.href ?? ''} title={item.hint} className={NAME}>
        <BreakableName name={item.text} />
      </Link>
      {end}
    </li>
  );
}
