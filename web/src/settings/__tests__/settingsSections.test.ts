import { describe, expect, it } from 'vitest';
import { SETTINGS_SECTIONS, isSettingsSectionId, visibleSections } from '../settingsSections';

describe('settingsSections', () => {
  it('puts security in the personal group, for every identity', () => {
    const security = SETTINGS_SECTIONS.find((section) => section.id === 'security');

    expect(security?.group).toBe('personal');
    expect(security?.adminOnly).toBe(false);
    expect(security?.labelKey).toBe('settings.security.heading');
    expect(visibleSections(false).map((section) => section.id)).toContain('security');
    expect(isSettingsSectionId('security')).toBe(true);
  });
});
