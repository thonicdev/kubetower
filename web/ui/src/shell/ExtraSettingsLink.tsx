import type { ReactNode } from 'react';
import { Link } from 'react-router';

import { useExtensions } from '../api/queries';
import { btnSecondary } from '../components/buttons';
import { Icon } from '../components/Icon';
import { Pill } from '../components/Pill';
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
 *
 * With `setting`, it is drawn only for a person who may change that one here.
 * Where the deployment sets it, its variable is named instead, as in the
 * window; otherwise nothing is drawn.
 */
export function ExtraSettingsLink({ setting, ...link }: { cluster: string; extra: string; label: string; setting?: string }): ReactNode {
  return setting === undefined ? <SettingsButton {...link} /> : <OneSetting setting={setting} {...link} />;
}

function OneSetting({ setting, ...link }: { cluster: string; extra: string; label: string; setting: string }): ReactNode {
  const listing = useExtensions(link.cluster).data;
  const item = listing?.state !== 'ok' ? undefined : listing.items.find((one) => one.key === link.extra);
  const found = item?.settings.find((one) => one.key === setting);
  if (item === undefined || found === undefined) return null;
  if (found.pinned === true) {
    return (
      <Pill neutral="muted" title={`${found.label}: set by the deployment`}>
        {found.env ?? 'environment'}
      </Pill>
    );
  }
  return item.writable ? <SettingsButton {...link} /> : null;
}

function SettingsButton({ cluster, extra, label }: { cluster: string; extra: string; label: string }): ReactNode {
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
