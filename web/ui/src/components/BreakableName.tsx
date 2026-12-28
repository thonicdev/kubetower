import { Fragment, type ReactNode } from 'react';

/** A name with the places where a line may end: `HorizontalPodAutoscalers` and
 *  `kafkas.kafka.strimzi.io` are one word each to a browser, and too long for
 *  the narrowest phone. */
export function BreakableName({ name }: { name: string }): ReactNode {
  return name.split(/(?=[A-Z][a-z])|(?<=\.)/).map((word, index) => (
    <Fragment key={index}>
      {index === 0 ? null : <wbr />}
      {word}
    </Fragment>
  ));
}
