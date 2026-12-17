import type { ReactNode } from 'react';
import { Link } from 'react-router';

import { btnSecondary } from '../components/buttons';
import { Icon } from '../components/Icon';
import { CLUSTER_PARAM, EXTRA_PARAM } from '../pages/settings/data';
import { useOpenSettings } from './settingsOrigin';

/** One extra's window in Settings › Extra, on one cluster. */
export function extraSettingsHref(cluster: string, extra: string): string {
  return `/settings/extra?${CLUSTER_PARAM}=${encodeURIComponent(cluster)}&${EXTRA_PARAM}=${encodeURIComponent(extra)}`;
}

/**
 * The button an extra's own page or tab draws to its settings, where something
 * it reads is to be set. It opens the extra's window in Settings › Extra for
 * this cluster, and Settings' Back returns to the page it was pressed on.
 */
export function ExtraSettingsLink({ cluster, extra, label }: { cluster: string; extra: string; label: string }): ReactNode {
  const to = extraSettingsHref(cluster, extra);
  const onClick = useOpenSettings().onClick;
  const where = `Settings › Extra › ${label}`;
  return (
    <Link to={to} onClick={onClick(to)} title={where} aria-label={where} data-extra-settings={extra} className={`flex shrink-0 items-center gap-1.5 ${btnSecondary}`}>
      <Icon name="settings" />
      Settings
    </Link>
  );
}
