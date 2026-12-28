import type { ReactNode } from 'react';
import { Link } from 'react-router';

import type { Ref } from '../../api';
import { BreakableName } from '../../components/BreakableName';
import { Pill } from '../../components/Pill';
import { Emblem } from '../../figures/Emblem';
import { extraKeyOfHref } from '../../shell/favouriteExtras';
import { useShell } from '../../shell/ShellContext';
import { isRefused } from '../../state/StateNotice';
import { ToneDot } from '../overview/Bits';
import { levelOfExtra, type ExtraAnswer } from './extraStates';
import { NAME, TILE } from './KindTile';

/** An extra under its emblem, in the color of its state, and the first thing it
 *  has to say. One with no state to give has its name alone. */
export function ExtraTile({ item, answer, end }: { item: Ref; answer: ExtraAnswer | undefined; end?: ReactNode }): ReactNode {
  const { extensions } = useShell();
  const key = extraKeyOfHref(item.href) ?? '';
  const level = levelOfExtra(answer);
  return (
    <li data-extra-tile={key} data-level={level} className={TILE}>
      <span className="grid size-9 shrink-0 place-items-center">
        <Emblem bare level={level} name={extensions.find((one) => one.key === key)?.emblem} of={key} />
      </span>
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <Link to={item.href ?? ''} title={item.hint} className={NAME}>
          <BreakableName name={item.text} />
        </Link>
        {answer === undefined ? null : <Said answer={answer} />}
      </span>
      {end}
    </li>
  );
}

function Said({ answer: { state, error } }: { answer: ExtraAnswer }): ReactNode {
  if (error !== undefined) {
    return (
      <span className="relative z-10 flex">
        <Pill neutral="muted" title={error instanceof Error ? error.message : String(error)}>
          {isRefused(error) ? 'Refused' : 'Not read'}
        </Pill>
      </span>
    );
  }
  if (state === undefined) {
    return (
      <span aria-label="Reading" className="text-xs text-muted">
        …
      </span>
    );
  }
  const wrong = state.level === 'bad' || state.level === 'warn';
  return (
    <span className={`flex min-w-0 items-center gap-1.5 text-xs ${wrong ? '' : 'text-muted'}`}>
      {wrong ? <ToneDot tone={state.level} small /> : null}
      <span className="min-w-0 wrap-anywhere">{state.text}</span>
    </span>
  );
}
