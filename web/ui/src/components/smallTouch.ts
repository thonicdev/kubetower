/**
 * A control drawn 32px tall under a finger, whose press reaches 44px: the rest
 * of the area is past the drawing and is not seen.
 *
 * For a button or a link with a 1px border. A field and a select draw nothing
 * past themselves: their label takes the press instead, as in `FilterBox`.
 * What stands above or below is at least 6px away, 12px where it is small too,
 * so that no two areas meet.
 */
export const smallTouch =
  "relative pointer-coarse:min-h-8! pointer-coarse:after:absolute pointer-coarse:after:inset-x-0 pointer-coarse:after:-inset-y-1.75 pointer-coarse:after:content-['']";

/** The same for a square of 32px that holds a glyph alone: its area is past the
 *  drawing on its sides too. What stands beside it is 12px away where it is
 *  small as well. */
export const smallTouchSquare = `${smallTouch} pointer-coarse:size-8! pointer-coarse:after:-inset-x-1.75!`;

/** The same for every button and link standing directly in a row, whoever hands
 *  them over; the row's lines stand 12px apart. */
export const smallTouchRow =
  "pointer-coarse:gap-y-3 pointer-coarse:[&>:is(a,button)]:relative pointer-coarse:[&>:is(a,button)]:min-h-8 pointer-coarse:[&>:is(a,button)]:after:absolute pointer-coarse:[&>:is(a,button)]:after:inset-x-0 pointer-coarse:[&>:is(a,button)]:after:-inset-y-1.75 pointer-coarse:[&>:is(a,button)]:after:content-['']";
