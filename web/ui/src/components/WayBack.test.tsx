// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { RouterProvider, createBrowserRouter, createMemoryRouter, useLocation, useNavigate } from 'react-router';
import { afterEach, describe, expect, it } from 'vitest';

import { WayBack, keepArrival } from './WayBack';

/** A page that pushes its own moves, as KubeCron's of a CronJob does. */
function Pushing() {
  const navigate = useNavigate();
  const location = useLocation();
  return (
    <>
      <WayBack fallback="/list" />
      <button type="button" onClick={() => void navigate(`?move=${String(location.search.length)}`, { state: keepArrival(location) })}>
        Move
      </button>
    </>
  );
}

const routes = [
  { path: '/list', element: <p>the list</p> },
  { path: '/elsewhere', element: <p>elsewhere</p> },
  { path: '/pushing', element: <Pushing /> },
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

  it('still leaves at once a page come back to, or read again, after moves of its own', async () => {
    let router = tab('/list?q=api');
    await act(() => router.navigate('/pushing', { state: { mine: 1 } }));
    fireEvent.click(screen.getByRole('button', { name: 'Move' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Move' }));
    await waitFor(() => expect(at()).toBe('/pushing?move=7'));
    // What the page kept in its entry for itself is still there.
    expect(router.state.location.state).toMatchObject({ mine: 1 });
    await act(() => router.navigate('/one'));
    fireEvent.click(screen.getByRole('button', { name: 'Back' }));
    await waitFor(() => expect(at()).toBe('/pushing?move=7'));
    // The tab read again: the same history, and nothing of the page.
    router.dispose();
    cleanup();
    router = createBrowserRouter(routes);
    render(<RouterProvider router={router} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Back' }));
    await waitFor(() => expect(at()).toBe('/list?q=api'));
    router.dispose();
  });

  it('stays the link on the first page of a tab that is read again after a move of its own', async () => {
    let router = tab('/pushing');
    fireEvent.click(screen.getByRole('button', { name: 'Move' }));
    await waitFor(() => expect(at()).toBe('/pushing?move=0'));
    router.dispose();
    cleanup();
    router = createBrowserRouter(routes);
    render(<RouterProvider router={router} />);
    expect((await screen.findByRole('link', { name: 'Back' })).getAttribute('href')).toBe('/list');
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

  it('does not take the mark of another page for where it was opened from', async () => {
    const router = tab('/list?q=api');
    for (const to of ['/elsewhere', '/pushing']) await act(() => router.navigate(to));
    await act(() => router.navigate('/one', { state: { 'kubetower.arrival': { path: '/elsewhere', position: 0 } } }));
    fireEvent.click(screen.getByRole('button', { name: 'Back' }));
    await waitFor(() => expect(at()).toBe('/pushing'));
    router.dispose();
  });

  it('does not take a mark further on in the history for a page behind it', async () => {
    const router = tab('/list');
    await act(() => router.navigate('/one', { replace: true, state: { 'kubetower.arrival': { path: '/one', position: 7 } } }));
    expect(screen.getByRole('link', { name: 'Back' }).getAttribute('href')).toBe('/list');
    router.dispose();
  });

  it('reads the arrival where the router keeps no position', () => {
    window.history.replaceState(null, '', '/');
    render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: ['/one'] })} />);
    expect(screen.getByRole('link', { name: 'Back' })).toBeTruthy();
  });
});
