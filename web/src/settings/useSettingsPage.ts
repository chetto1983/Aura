import { useCapabilities } from '../admin/useAdmin';
import { useAuthulaProvider } from './securityApi';
import { visiblePages, type SettingsPageDef } from './settingsSections';

/** The pages of the settings this person may see. `asking` is false off the settings, where how
 * Aura signs in is not worth a request. */
export function useSettingsPages(asking: boolean): readonly SettingsPageDef[] {
  const { isAdmin } = useCapabilities();
  return visiblePages(isAdmin, useAuthulaProvider(asking));
}
