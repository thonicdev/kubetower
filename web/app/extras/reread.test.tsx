import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { Suspense } from 'react';
import { createMemoryRouter, RouterProvider, type RouteObject } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { EXTRA_CLUSTER, EXTRA_SCENES } from '../../measure/extras.fixture';
import { argocd } from './argocd';
import { netinspect } from './netinspect';
import { security } from './security';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

type Answers = Readonly<Record<string, unknown>>;

/** Draws the page and hands back every address it asks for, in order. */
function draw(routes: RouteObject[], at: string, answers: Answers): string[] {
  const asked: string[] = [];
  vi.stubGlobal('fetch', (input: RequestInfo | URL) => {
    const url = new URL(input instanceof Request ? input.url : String(input), 'http://kubetower.test');
    asked.push(url.pathname);
    const answer = answers[url.pathname + url.search] ?? answers[url.pathname];
    const body = answer === undefined ? { code: 'absent', message: 'nothing here' } : answer;
    return Promise.resolve(new Response(JSON.stringify(body), { status: answer === undefined ? 404 : 200, headers: { 'Content-Type': 'application/json' } }));
  });
  const router = createMemoryRouter([{ path: 'c/:cluster', children: routes }], { initialEntries: [`/c/${EXTRA_CLUSTER}/${at}`] });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false, refetchInterval: false } } })}>
      <Suspense>
        <RouterProvider router={router} />
      </Suspense>
    </QueryClientProvider>,
  );
  return asked;
}

const X = `/x/${EXTRA_CLUSTER}`;

/** A page made of several reads reads all of them again on one press. */
describe('Refresh', () => {
  it.each([
    ['Delivery Center', argocd.routes, 'x/argocd', EXTRA_SCENES['extra-argocd'].answers, ['/argocd/', '/argocd/flux', '/argocd/report']],
    ['Network Inspector', netinspect.routes, 'x/netinspect', EXTRA_SCENES['extra-netinspect-many'].answers, ['/netinspect/', '/netinspect/flows']],
    ['the policies', security.routes, 'x/security?view=policies', EXTRA_SCENES['extra-security'].answers, ['/security/policies']],
    ['RBAC', security.routes, 'x/security?view=rbac', EXTRA_SCENES['extra-security'].answers, ['/security/rbac']],
    ['the compliance', security.routes, 'x/security?view=compliance', EXTRA_SCENES['extra-security'].answers, ['/security/compliance']],
  ] as const)('reads again all that is on %s', async (_, routes, at, answers, reads) => {
    const asked = draw(routes, at, answers);
    const button = () => screen.getByRole<HTMLButtonElement>('button', { name: 'Refresh' });
    await waitFor(() => {
      for (const read of reads) expect(asked).toContain(X + read);
      expect(button().disabled).toBe(false);
    });
    asked.length = 0;
    fireEvent.click(button());
    await waitFor(() => expect([...new Set(asked)].sort()).toEqual(reads.map((read) => X + read).sort()));
  });
});
