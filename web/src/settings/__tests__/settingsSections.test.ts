import { describe, expect, it } from 'vitest';
import { resources } from '../../i18n/resources';
import { SETTINGS_PAGES, settingsPage, visiblePages } from '../settingsSections';

const rows = (isAdmin: boolean, authula: boolean) =>
  visiblePages(isAdmin, authula).filter((page) => page.group !== undefined);

describe('the registry of the settings', () => {
  it('has fourteen rows for an admin and eight for a member, one fewer without Authula', () => {
    expect(rows(true, true)).toHaveLength(14);
    expect(rows(false, true).map((page) => page.id)).toEqual([
      'notifications',
      'appearance',
      'profile',
      'mail',
      'permissions',
      'sharing',
      'security',
      'budget',
    ]);
    expect(rows(true, false)).toHaveLength(13);
    expect(rows(false, false)).toHaveLength(7);
  });

  it('opens a page without a row from a page that has one, seen by the same people', () => {
    const lone = SETTINGS_PAGES.filter((page) => page.group === undefined);
    expect(lone.map((page) => page.id)).toEqual(['reminders']);
    for (const page of lone) {
      const parent = settingsPage(page.parent);
      expect(parent?.group).toBeDefined();
      expect(parent?.adminOnly).toBe(page.adminOnly);
    }
  });

  it('opens the notifications where the page of the mail alerts was, and nothing for no id', () => {
    expect(settingsPage('mail-alerts')?.id).toBe('notifications');
    expect(settingsPage('nowhere')).toBeUndefined();
    expect(settingsPage(undefined)).toBeUndefined();
  });

  it('names every page in both languages', () => {
    for (const language of ['en', 'it'] as const) {
      const names: Record<string, string> = resources[language].translation.settings.pages;
      for (const page of SETTINGS_PAGES) {
        expect(page.labelKey).toBe(`settings.pages.${page.id}`);
        expect(names[page.id]).toBeTruthy();
      }
    }
  });
});
