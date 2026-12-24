import { createElement, type ComponentType, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useAdminIdentities } from '../admin/useAdmin';
import { THEME_CHOICE_LABELS } from '../theme/applyTheme';
import { useThemeChoice } from '../theme/useThemeMode';
import { PROVIDER_OPTIONS, resolveProvider, type ProviderChoice } from './modelSettingsDefs';
import type { PushSupport } from './notifications/pushDevice';
import { usePushSupport } from './notifications/usePushSupport';
import { fetchSettings, SERVICE_KEY } from './settingsApi';
import type { SettingsPageId } from './settingsSections';
import { useProfile } from './useProfile';

// What a row of the list says on its right, for the pages whose state Aura can read from her own
// data. The other pages would have to ask OpenRouter or Cloudflare at each visit. A read that is
// on its way, or failed, says nothing: the page tells it. Components, so that a row nobody sees
// asks nothing.

const PUSH_STATES: Record<PushSupport, string> = {
  on: 'settings.state.on',
  ready: 'settings.state.off',
  blocked: 'settings.state.blocked',
  address: 'settings.state.unavailable',
  'home-screen': 'settings.state.unavailable',
  unsupported: 'settings.state.unavailable',
};

function NotificationsState(): ReactNode {
  const { t } = useTranslation();
  // On a desktop the page's switch is beside the list: a read on focus would come between a press
  // and its answer (DeviceNotificationsSection).
  const { data } = usePushSupport({ refetchOnWindowFocus: false });
  return data === undefined || data === null ? null : t(PUSH_STATES[data]);
}

function AppearanceState(): ReactNode {
  const { t } = useTranslation();
  const choice = useThemeChoice();
  // Shorter than the page's "Same as the device": the row's label has the room first.
  return t(choice === 'system' ? 'settings.appearance.automatic' : THEME_CHOICE_LABELS[choice]);
}

function ProfileState(): ReactNode {
  const name = useProfile().data?.name;
  return name === undefined ? null : createElement('span', { className: 'wrap-anywhere' }, name);
}

async function fetchService(): Promise<ProviderChoice> {
  const { settings } = await fetchSettings();
  const valueOf = (key: string) => settings.find((row) => row.key === key)?.value ?? '';
  return resolveProvider(valueOf('AURA_LLM_PROVIDER'), valueOf('AURA_LLM_BASE_URL'));
}

function ModelState(): ReactNode {
  const { t } = useTranslation();
  const { data } = useQuery({ queryKey: SERVICE_KEY, queryFn: fetchService, retry: false });
  const service = PROVIDER_OPTIONS.find((option) => option.id === data);
  return service === undefined ? null : t(service.plainLabelKey ?? service.labelKey);
}

function PeopleState(): ReactNode {
  return useAdminIdentities().data?.length;
}

export const PAGE_STATES: Partial<Record<SettingsPageId, ComponentType>> = {
  notifications: NotificationsState,
  appearance: AppearanceState,
  profile: ProfileState,
  model: ModelState,
  identities: PeopleState,
};
