import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { SaveFileLink } from '@/chat/artifacts/SaveFileLink';

/** Why the paper's side shows no paper, and the file itself when there is one to give. */
export function NoPaper({
  text,
  download,
  fileName,
  onRetry,
}: {
  readonly text: string;
  readonly download?: string | undefined;
  readonly fileName: string;
  /** For a file that did not arrive. */
  readonly onRetry?: (() => void) | undefined;
}) {
  const { t } = useTranslation();
  return (
    <div
      role="alert"
      className="relative z-[2] grid h-full place-content-center justify-items-center gap-3 p-6 text-center text-sm"
    >
      <p>{text}</p>
      {onRetry && (
        <button
          type="button"
          onClick={onRetry}
          className="inline-flex min-h-[44px] items-center rounded-full border border-border bg-surface px-4 font-semibold hover:bg-surface-2"
        >
          {t('documents.workspace.retry')}
        </button>
      )}
      {download !== undefined && (
        <SaveFileLink
          href={download}
          fileName={fileName}
          mimeType=""
          label={t('documents.detail.paper.download')}
          className="inline-flex min-h-[44px] items-center gap-2 rounded-full border border-border bg-surface px-4 font-semibold hover:bg-surface-2"
        />
      )}
    </div>
  );
}

/** The kept picture of a file's first page, for a file with no viewer here. */
export function PaperPicture({
  picture,
  download,
  fileName,
  otherwise,
}: {
  readonly picture: string;
  readonly download: string;
  readonly fileName: string;
  /** What stands there when no picture is kept, in place of the sentence. */
  readonly otherwise?: ReactNode;
}) {
  const { t } = useTranslation();
  const [missing, setMissing] = useState(false);
  if (missing)
    return (
      otherwise ?? (
        <NoPaper text={t('documents.detail.paper.none')} download={download} fileName={fileName} />
      )
    );
  return (
    <div className="h-full overflow-auto px-6 pointer-coarse:[scrollbar-width:none]">
      <img
        src={picture}
        alt={fileName}
        onError={() => {
          setMissing(true);
        }}
        className="mx-auto w-full max-w-[820px] bg-white shadow-lg"
      />
    </div>
  );
}
