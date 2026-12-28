// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { RouterProvider, createBrowserRouter, createMemoryRouter } from 'react-router';
import { afterEach, describe, expect, it } from 'vitest';

import { WayBack } from './WayBack';

const routes = [
  { path: '/list', element: <p>the list</p> },
  { path: '/elsewhere', element: <p>elsewhere</p> },
  { path: '/one', element: <WayBack fallback="/list" /> },
  { path: '/entry/:name', element: <WayBack fallback="/list" /> },
];

afterEach(cleanup);

/** The tab as a fresh one: its first entry, at an address. */
function tab(address: string) {
  window.history.replaceState(null, '', address);
  const router = createBrowserRouter(routes);
  render(<RouterProvider router={router} />);
  return router;
}
const at = () => `${window.location.pathname}${window.location.search}`;

describe('the way back of a detail page', () => {
  it('gives the list back as it was left', async () => {
    const router = tab('/list?q=api');
    await act(() => router.navigate('/one'));
    fireEvent.click(screen.getByRole('button', { name: 'Back' }));
    await waitFor(() => expect(at()).toBe('/list?q=api'));
    router.dispose();
  });

  it('leads to where the page was opened from, whatever it was', async () => {
    const router = tab('/elsewhere');
    await act(() => router.navigate('/one'));
    fireEvent.click(screen.getByRole('button', { name: 'Back' }));
    await waitFor(() => expect(at()).toBe('/elsewhere'));
    router.dispose();
  });

  it('leaves the page at once, past what the page itself pushed', async () => {
    const router = tab('/list');
    await act(() => router.navigate('/one'));
    await act(() => router.navigate('/one?tab=sbom'));
    fireEvent.click(screen.getByRole('button', { name: 'Back' }));
    await waitFor(() => expect(at()).toBe('/list'));
    router.dispose();
  });

  it('gives the entry before, then the list, from one entry straight to another', async () => {
    const router = tab('/list');
    for (const to of ['/entry/a', '/entry/a?tab=sbom', '/entry/b', '/entry/b?tab=sbom']) await act(() => router.navigate(to));
    fireEvent.click(screen.getByRole('button', { name: 'Back' }));
    await waitFor(() => expect(at()).toBe('/entry/a?tab=sbom'));
    fireEvent.click(screen.getByRole('button', { name: 'Back' }));
    await waitFor(() => expect(at()).toBe('/list'));
    router.dispose();
  });

  it('gives back an entry that was the first page of the tab, whose own way back stays the link', async () => {
    const router = tab('/entry/a');
    await act(() => router.navigate('/entry/b'));
    fireEvent.click(screen.getByRole('button', { name: 'Back' }));
    await waitFor(() => expect(at()).toBe('/entry/a'));
    expect((await screen.findByRole('link', { name: 'Back' })).getAttribute('href')).toBe('/list');
    router.dispose();
  });

  it('is a link to the list on the first page of a tab, and stays one', async () => {
    const router = tab('/one');
    expect(screen.getByRole('link', { name: 'Back' }).getAttribute('href')).toBe('/list');
    await act(() => router.navigate('/one?tab=sbom', { replace: true }));
    expect(screen.getByRole('link', { name: 'Back' }).getAttribute('href')).toBe('/list');
    router.dispose();
  });

  it('reads the arrival where the router keeps no position', () => {
    window.history.replaceState(null, '', '/');
    render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: ['/one'] })} />);
    expect(screen.getByRole('link', { name: 'Back' })).toBeTruthy();
  });
});
