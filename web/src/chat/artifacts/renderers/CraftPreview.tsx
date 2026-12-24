import { lazy, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { CraftApp } from './CraftFrame';
import { DownloadCard } from './DownloadCard';
import type { RendererProps } from './PreviewStatus';
import { usePhoneShell } from '@/shell/breakpoints';

const CraftFrame = lazy(() => import('./CraftFrame'));

// The Craft apps are drawn for a desk, and on the operator's phone GridCraft took more than 30 s to
// start: there a file is downloaded instead (operator, 2026-12-24). Decided once, when the preview
// opens: a window that narrows later must not unmount an app that holds an unsaved edit.
export function CraftPreview({
  app,
  asset,
}: {
  readonly app: CraftApp;
  readonly asset: RendererProps;
}) {
  const { t } = useTranslation();
  const phone = usePhoneShell();
  const [openedOnPhone] = useState(phone);
  return openedOnPhone ? (
    <DownloadCard asset={asset} note={t('artifacts.preview.onPhone')} />
  ) : (
    <CraftFrame app={app} {...asset} />
  );
}
