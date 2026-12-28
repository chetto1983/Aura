import {
  Bell,
  Blocks,
  CalendarClock,
  Cloud,
  Cpu,
  Hand,
  Link,
  Mail,
  Palette,
  Send,
  Server,
  ShieldCheck,
  UserRound,
  Users,
  Wallet,
} from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import { rowId, type Area, type AreaPage } from '../shell/area/areaPages';

// The one registry of the settings' pages: what is in the list, in its order, who sees it, and
// which pages are opened from another page instead. A page's title is its row's label.

export type SettingsPageId =
  | 'notifications'
  | 'appearance'
  | 'profile'
  | 'mail'
  | 'permissions'
  | 'sharing'
  | 'security'
  | 'model'
  | 'budget'
  | 'identities'
  | 'channels'
  | 'remote-access'
  | 'backends'
  | 'modules'
  | 'reminders';

export type SettingsGroupId = 'personal' | 'admin';

export interface SettingsPageDef extends AreaPage<SettingsPageId> {
  /** Its group in the list; a page without one is opened from its parent. */
  readonly group?: SettingsGroupId;
}

const listed =
  (group: SettingsGroupId) =>
  (id: SettingsPageId, icon: LucideIcon): SettingsPageDef => ({
    id,
    icon,
    labelKey: `settings.pages.${id}`,
    group,
    adminOnly: group === 'admin',
  });
const personal = listed('personal');
const admin = listed('admin');

const under = (parent: SettingsPageId, id: SettingsPageId, icon: LucideIcon): SettingsPageDef => ({
  id,
  icon,
  labelKey: `settings.pages.${id}`,
  parent,
  adminOnly: false,
});

export const SETTINGS_PAGES: readonly SettingsPageDef[] = [
  personal('notifications', Bell),
  personal('appearance', Palette),
  personal('profile', UserRound),
  personal('mail', Mail),
  personal('permissions', Hand),
  personal('sharing', Link),
  personal('security', ShieldCheck),
  admin('model', Cpu),
  { ...admin('budget', Wallet), adminOnly: false },
  admin('identities', Users),
  admin('channels', Send),
  admin('remote-access', Cloud),
  admin('backends', Server),
  admin('modules', Blocks),
  under('notifications', 'reminders', CalendarClock),
];

export const SETTINGS_AREA: Area<SettingsPageId> = {
  surface: 'settings',
  pages: SETTINGS_PAGES,
  first: 'notifications',
};

/** The pages of one person. Security drives Authula's own routes, so it is there only where Aura
 * signs in through Authula. */
export function visiblePages(isAdmin: boolean, authula: boolean): readonly SettingsPageDef[] {
  return SETTINGS_PAGES.filter(
    (page) => (isAdmin || !page.adminOnly) && (authula || page.id !== 'security'),
  ).map((page) =>
    // Spending is an administrator's, but its figures chat by chat are each person's own.
    // A member has no limit to set there, so the page does not speak of one.
    !isAdmin && page.id === 'budget'
      ? { ...page, group: 'personal' as const, labelKey: 'settings.pages.ownSpending' }
      : page,
  );
}

/** A page that is gone, and the one an old link to it opens. */
const GONE: ReadonlyMap<string | undefined, SettingsPageId> = new Map([
  ['mail-alerts', 'notifications'],
]);

export function settingsPage(id: string | undefined): SettingsPageDef | undefined {
  const now = GONE.get(id) ?? id;
  return SETTINGS_PAGES.find((page) => page.id === now);
}

/** The id of the row that opens a page, where the focus returns. */
export const settingsRowId = (id: SettingsPageId) => rowId('settings', id);
