import { useQuery } from '@tanstack/react-query';
import type { CRMEntity } from './crmApi';
import { fetchCRMFields } from './settings/settingsApi';

/** The ISO code Relaticle formats a currency field in (the field's own, else the workspace's
 * CUSTOM_FIELDS_DEFAULT_CURRENCY); undefined until the fields load, or for a field that is not a
 * currency. Shares its cache with "Impostazioni CRM", so a field changed there is read again. */
export function useCRMCurrency(entity: CRMEntity, code: string): string | undefined {
  const fields = useQuery({
    queryKey: ['crm', 'settings', 'fields', entity],
    queryFn: () => fetchCRMFields(entity),
    staleTime: 5 * 60_000,
  });
  return fields.data?.fields.find((field) => field.code === code)?.currency ?? undefined;
}
