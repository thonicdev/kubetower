import type { ReactNode } from 'react';
import { Pill } from '@kubetower/ui';

/** The pause an action took, measured by the JVM's safepoint counter (`pause.go`). */
export function PausePill({ seconds }: { seconds: number | undefined }): ReactNode {
  if (seconds === undefined) return null;
  return (
    <span data-jvm-pause={seconds.toFixed(3)}>
      <Pill neutral="muted" title="Safepoint time while it ran (sun.rt.safepointTime)">
        {`paused ${pauseText(seconds)}`}
      </Pill>
    </span>
  );
}

export function pauseText(seconds: number): string {
  if (seconds < 0.001) return '<1 ms';
  if (seconds < 1) return `${String(Math.round(seconds * 1000))} ms`;
  return `${seconds.toFixed(seconds < 10 ? 2 : 1)} s`;
}
