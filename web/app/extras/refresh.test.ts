import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';

// A page is read again by one button, `RefreshButton` from `@kubetower/ui`:
// one name, one arrow. Read from the source, so a page that goes back to a
// button of its own fails here.

const PAGES = [
  'argocd/ApplicationPage.tsx',
  'argocd/DeliveryCenter.tsx',
  'certmanager/CertManager.tsx',
  'events/timeline.tsx',
  'kafka/ClusterPage.tsx',
  'kafka/GroupPage.tsx',
  'kafka/TopicPage.tsx',
  'kubeadjust/KubeAdjust.tsx',
  'kubecron/CronJobPage.tsx',
  'kubecron/KubeCron.tsx',
  'netinspect/NetInspect.tsx',
  'pending/PendingPage.tsx',
  'redis/InstancePage.tsx',
  'runtime/JVMInspector.tsx',
  'security/SecurityPage.tsx',
  'security/WorkloadPage.tsx',
  'storage/Storage.tsx',
];

/** The tabs of a page, which its button reads with it. */
const TABS = ['kafka/AclsView.tsx', 'kafka/GroupsView.tsx'];

describe("the button that reads an extra's page again", () => {
  it.each(PAGES)('is the shared one in %s', (page) => {
    const text = readFileSync(join(__dirname, page), 'utf8');
    expect(text.match(/<RefreshButton\b/g)).toHaveLength(1);
    expect(text).not.toMatch(/Read again|Check again|'Refresh'/);
  });

  it.each(TABS)("is the page's, and not one more in %s", (tab) => {
    expect(readFileSync(join(__dirname, tab), 'utf8')).not.toMatch(/RefreshButton|Read again|Check again|'Refresh'/);
  });
});
