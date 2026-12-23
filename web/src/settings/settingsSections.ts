import {
  Bell,
  BellRing,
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
  | 'mail-alerts'
  | 'reminders';

export type SettingsGroupId = 'personal' | 'admin';

export interface SettingsPageDef {
  readonly id: SettingsPageId;
  readonly icon: LucideIcon;
  readonly labelKey: string;
  /** Its group in the list; a page without one is opened from its parent. */
  readonly group?: SettingsGroupId;
  readonly parent?: SettingsPageId;
  /** Hidden from a member; the server refuses its routes either way. */
  readonly adminOnly: boolean;
}

export const SETTINGS_GROUPS: readonly SettingsGroupId[] = ['personal', 'admin'];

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
  admin('budget', Wallet),
  admin('identities', Users),
  admin('channels', Send),
  admin('remote-access', Cloud),
  admin('backends', Server),
  under('notifications', 'mail-alerts', BellRing),
  under('notifications', 'reminders', CalendarClock),
];

/** The pages of one person. Security drives Authula's own routes, so it is there only where Aura
 * signs in through Authula. */
export function visiblePages(isAdmin: boolean, authula: boolean): readonly SettingsPageDef[] {
  return SETTINGS_PAGES.filter(
    (page) => (isAdmin || !page.adminOnly) && (authula || page.id !== 'security'),
  );
}

export function settingsPage(id: string | undefined): SettingsPageDef | undefined {
  return SETTINGS_PAGES.find((page) => page.id === id);
}

/** The id of the row that opens a page, where the focus returns. */
export const settingsRowId = (id: SettingsPageId) => `settings-row-${id}`;

/** Undefined for a page of the list. */
export function parentOf(id: SettingsPageId): SettingsPageId | undefined {
  return settingsPage(id)?.parent;
}
