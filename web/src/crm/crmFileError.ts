import type { TFunction } from 'i18next';
import { crmErrorText } from './crmModel';
import { HttpError } from '@/api/json';

/** Why a CRM file was not sent or opened, in words. */
export function crmFileErrorText(error: unknown, t: TFunction): string {
  return error instanceof HttpError
    ? t(`crm.files.errors.${error.reason}`, { defaultValue: crmErrorText(error, t) })
    : crmErrorText(error, t);
}
