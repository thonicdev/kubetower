import type { Page } from '@playwright/test';

export const CONSOLE_CLOCK: string;
export const EXTRAS_CLOCK: string;

export interface SiteShot {
  readonly file: string;
  readonly scene: string;
  readonly viewport: { readonly width: number; readonly height: number };
  readonly clock: string;
  readonly ready: readonly string[];
  readonly layout?: boolean;
  readonly alert?: string;
  readonly act?: (page: Page) => Promise<void>;
}

export const SITE_SHOTS: readonly SiteShot[];
