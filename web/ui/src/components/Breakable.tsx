import { Fragment, type ReactNode } from 'react';

/** A name, an image or a message that, on a phone, goes to the next line after a `/`, `.`, `:`, `=` or `@`, rather than in the middle of a word. */
export function Breakable({ text }: { text: string }): ReactNode {
  return text.split(/(?<=[:=@])|(?<=[/.])(?=\p{L})/u).map((piece, i) => (
    <Fragment key={i}>
      {i === 0 ? null : <wbr className="sm:hidden" />}
      {piece}
    </Fragment>
  ));
}
