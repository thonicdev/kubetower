import { fireEvent, render, screen } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { describe, expect, it } from 'vitest';

import { ExtraSettingsLink } from './ExtraSettingsLink';
import { originOf } from './settingsOrigin';

describe("the button to an extra's settings", () => {
  it('opens its window on the cluster, carrying the page it was pressed on', () => {
    const router = createMemoryRouter(
      [
        { path: '/c/:cluster/pods', element: <ExtraSettingsLink cluster="a/b" extra="kubecron" label="KubeCron" /> },
        { path: '/settings/extra', element: null },
      ],
      { initialEntries: ['/c/x/pods?pod=shop%2Fapi&tab=kubecron'] },
    );
    render(<RouterProvider router={router} />);
    const link = screen.getByRole('link', { name: 'Settings › Extra › KubeCron' });
    expect(link.getAttribute('href')).toBe('/settings/extra?cluster=a%2Fb&extra=kubecron');
    fireEvent.click(link);
    expect(`${router.state.location.pathname}${router.state.location.search}`).toBe('/settings/extra?cluster=a%2Fb&extra=kubecron');
    expect(originOf(router.state.location)?.path).toBe('/c/x/pods?pod=shop%2Fapi&tab=kubecron');
  });
});
