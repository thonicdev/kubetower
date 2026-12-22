import { useEffect, type ReactNode } from 'react';

import { watchPresses } from './lastPress';
import { installKeyboardStack } from './stack';

/**
 * Installs the application's one keyboard listener.
 *
 * Mounted above the router in `createApp`, so the stack exists on every route
 * and survives every navigation. It renders its children unchanged and holds no
 * state of its own - the registry is module level in `stack.ts`, for the reason
 * written there.
 */
export function KeyboardStack({ children }: { children: ReactNode }): ReactNode {
  useEffect(() => installKeyboardStack(), []);
  // After the stack, so a key it claims is still seen here: both listen on the
  // window.
  useEffect(() => watchPresses(), []);
  return children;
}
