import type { ReactNode } from 'react';
import { Pill, btnDanger, btnSecondary } from '@kubetower/ui';

/**
 * The attach signal, asked of the person (`attach.go`): no attach socket is
 * open in the JVM, the cluster allows the one SIGQUIT that opens it, and
 * nothing is sent before Send.
 */
export function SignalConfirm({ message, onSend, onCancel }: { message: string; onSend: () => void; onCancel: () => void }): ReactNode {
  return (
    <div data-jvm-signal-confirm="" className="flex flex-wrap items-center gap-2">
      <Pill tone="warn" title={message}>
        no attach socket
      </Pill>
      <button type="button" data-jvm-signal-send="" className={btnDanger} title={message} onClick={onSend}>
        Send SIGQUIT
      </button>
      <button type="button" className={btnSecondary} onClick={onCancel}>
        Cancel
      </button>
    </div>
  );
}
