import { useTranslation } from 'react-i18next';
import { changeAppLanguage, normalizeLanguage } from '../i18n/i18n';
import type { AppLanguage } from '../i18n/resources';
import { setAnimate, useAnimateAura } from '../theme/animate';
import { setThemeChoice, THEME_CHOICE_LABELS, THEME_CHOICES } from '../theme/applyTheme';
import { useThemeChoice } from '../theme/useThemeMode';
import { ChoiceRows, SettingsCard, SwitchRow } from './SettingsRows';

// What Aura looks like in this browser: nothing here is in the person's profile, so every choice
// applies at once and is kept here.

// Each language under its own name, which both bundles spell the same.
const LANGUAGES: readonly { readonly value: AppLanguage; readonly labelKey: string }[] = [
  { value: 'it', labelKey: 'language.italian' },
  { value: 'en', labelKey: 'language.english' },
];

export function AppearancePage() {
  const { t, i18n } = useTranslation();
  const theme = useThemeChoice();
  const animate = useAnimateAura();
  return (
    <>
      <SettingsCard title={t('settings.appearance.colors')}>
        <ChoiceRows
          label={t('settings.appearance.colors')}
          value={theme}
          options={THEME_CHOICES.map((choice) => ({
            value: choice,
            label: t(THEME_CHOICE_LABELS[choice]),
          }))}
          onChange={setThemeChoice}
        />
      </SettingsCard>
      <SettingsCard title={t('settings.appearance.language')}>
        <ChoiceRows
          label={t('settings.appearance.language')}
          value={normalizeLanguage(i18n.resolvedLanguage ?? i18n.language) ?? 'en'}
          options={LANGUAGES.map(({ value, labelKey }) => ({ value, label: t(labelKey) }))}
          onChange={(language) => void changeAppLanguage(language)}
        />
      </SettingsCard>
      <SettingsCard title={t('settings.appearance.aura')}>
        <SwitchRow
          label={t('settings.appearance.animate')}
          hint={t('settings.appearance.animateHint')}
          checked={animate}
          onChange={setAnimate}
        />
      </SettingsCard>
    </>
  );
}
