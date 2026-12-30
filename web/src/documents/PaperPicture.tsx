import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { SaveFileLink } from '@/chat/artifacts/SaveFileLink';

/** Why the paper's side shows no paper, and the file itself when there is one to give. */
export function NoPaper({
  text,
  download,
  fileName,
}: {
  readonly text: string;
  readonly download?: string | undefined;
  readonly fileName: string;
}) {
  const { t } = useTranslation();
  return (
    <div
      role="alert"
      className="relative z-[2] grid h-full place-content-center justify-items-center gap-3 p-6 text-center text-sm"
    >
      <p>{text}</p>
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

/** The kept picture of a file's first page, for a file the phone has no viewer for. */
export function PaperPicture({
  picture,
  download,
  fileName,
}: {
  readonly picture: string;
  readonly download: string;
  readonly fileName: string;
}) {
  const { t } = useTranslation();
  const [missing, setMissing] = useState(false);
  if (missing)
    return (
      <NoPaper text={t('documents.detail.paper.none')} download={download} fileName={fileName} />
    );
  return (
    <div className="h-full overflow-auto px-6">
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
