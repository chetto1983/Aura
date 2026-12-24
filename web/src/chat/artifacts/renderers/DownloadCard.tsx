import { useTranslation } from 'react-i18next';
import { FileDown } from 'lucide-react';
import { SaveFileLink } from '../SaveFileLink';
import { useAssetSource } from './assetSourceContext';
import type { RendererProps } from './PreviewStatus';

/** A file with no preview here: its name, why, and its download. No renderer is mounted, so
 *  script-bearing or unpreviewable bytes never reach an executing context (T-37B-05). */
export function DownloadCard({
  asset,
  note,
}: {
  readonly asset: RendererProps;
  readonly note: string;
}) {
  const { t } = useTranslation();
  const { assetUrl } = useAssetSource();
  return (
    <div className="flex h-full flex-col items-center justify-center gap-5 p-10 text-center max-md:p-6">
      <span className="grid size-20 place-items-center rounded-2xl bg-surface-2 text-accent-text ring-1 ring-border">
        <FileDown aria-hidden="true" className="size-9" strokeWidth={1.5} />
      </span>
      <div className="flex max-w-full flex-col gap-1">
        <p className="truncate font-mono text-sm text-text md:max-w-[36ch]" title={asset.fileName}>
          {asset.fileName}
        </p>
        <p className="text-[0.9rem] text-text-muted">{note}</p>
      </div>
      <SaveFileLink
        href={assetUrl(asset.assetId)}
        fileName={asset.fileName}
        mimeType={asset.mimeType}
        label={t('artifacts.preview.downloadFallback')}
        className="inline-flex min-h-[44px] items-center gap-2 rounded-full border border-accent/40 bg-surface px-4 py-2 text-sm font-medium text-accent-text transition-colors hover:border-accent hover:bg-surface-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
      />
    </div>
  );
}
