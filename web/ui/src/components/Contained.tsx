import { Component, type ErrorInfo, type ReactNode } from 'react';

import { describeError } from '../router/RouteError';
import { CloseButton } from './CloseButton';

/**
 * A boundary around one part the console does not control or does not need to
 * draw: an extension's tab or Activity view, the What's new dialog, the
 * suggestions. What it holds failing to render draws one line in its place
 * (nothing, when `quiet`), never the route's error page in place of the whole
 * Shell (#202): the rail, the menu and the dock with its terminals stay.
 *
 * Keyed by its caller where the content changes identity (another object,
 * another tab), so a failure does not follow the person to the next one.
 *
 * `onClose` where what failed held its own way out: the drawer's × is in the
 * object view it draws, so a drawer that failed had none, and on a phone,
 * where the drawer is a sheet over the list, Escape is no answer (#223). The
 * line then carries the console's ×, at the size it has everywhere else;
 * `closesOnEscape` where its caller also closes it with Escape, so the ×'s
 * title names the key only where the key works.
 */
export class Contained extends Component<
  { what: string; quiet?: boolean; resetKey?: unknown; onClose?: () => void; closesOnEscape?: boolean; children?: ReactNode },
  { error: unknown; failed: boolean }
> {
  override state = { error: undefined as unknown, failed: false };

  static getDerivedStateFromError(error: unknown): { error: unknown; failed: boolean } {
    return { error, failed: true };
  }

  /** Another subject in the same place (a drawer opened on another object)
   *  draws again rather than keep the previous one's failure. */
  override componentDidUpdate(previous: Readonly<{ resetKey?: unknown }>): void {
    if (this.state.failed && previous.resetKey !== this.props.resetKey) this.setState({ error: undefined, failed: false });
  }

  override componentDidCatch(error: unknown, info: ErrorInfo): void {
    console.error(`[kubetower] ${this.props.what} failed to render`, error, info.componentStack);
  }

  override render(): ReactNode {
    if (!this.state.failed) return this.props.children;
    if (this.props.quiet === true) return null;
    const { what, onClose, closesOnEscape = false } = this.props;
    const line = (
      <p role="alert" data-contained-failed={what} className={`p-2 text-sm text-bad${onClose === undefined ? '' : ' min-w-0 flex-1'}`} title={describeError(this.state.error)}>
        {what} failed to render.
      </p>
    );
    if (onClose === undefined) return line;
    return (
      <div className="flex items-center gap-2 py-1 pr-2">
        {line}
        <CloseButton onClick={onClose} escape={closesOnEscape} />
      </div>
    );
  }
}
