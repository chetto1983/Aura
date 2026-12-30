import { useTranslation } from 'react-i18next';
import { useUpdateCenter } from './updateCenterContext';

/** What the header's indicator says, and whatever leads to it; undefined while there is none. */
export function useUpdateLabel(): string | undefined {
  const { t } = useTranslation();
  const center = useUpdateCenter();
  if (center?.status === undefined || !center.indicatorVisible) return undefined;
  if (center.status.state === 'failed') return t('update.indicator.failed');
  if (center.status.state === 'current') return t('update.notice.title');
  return t('update.indicator.pending');
}
