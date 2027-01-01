import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { FileImage } from 'lucide-react';
import { categoryIcon, categoryLabel, formatSize } from '../chat/artifacts/artifactMeta';
import type { FileGroup } from './approvalFiles';
import { cn } from '@/lib/utils';

/** The pictures the server serves (internal/agui/approval_files_api.go). */
const DRAWN = new Set(['image/png', 'image/jpeg', 'image/webp', 'image/gif']);

interface ApprovalFilesProps {
  readonly token: string;
  readonly files: FileGroup['files'];
  /** The approval waits: once it is decided its pictures are no longer served. */
  readonly pictures: boolean;
  /** The card has one file: its picture may be larger. */
  readonly alone: boolean;
}

/** The files a call sends, one under the other: what leaves, and never where it is kept. */
export function ApprovalFiles({ token, files, pictures, alone }: ApprovalFilesProps) {
  const { t, i18n } = useTranslation();
  return (
    <ul data-testid="approval-files" className="flex flex-col gap-2">
      {files.map(({ file, n }) => {
        // By its content: a page named .png is no picture. The name shows its extension anyway.
        const Icon = categoryIcon(file.mime, '');
        const drawn = DRAWN.has(file.mime);
        return (
          <li key={n} className="flex flex-col gap-1">
            {drawn && pictures ? (
              <Picture
                src={`/api/approvals/${encodeURIComponent(token)}/files/${String(n)}`}
                name={file.name}
                alone={alone}
              />
            ) : null}
            <span className="flex items-start gap-1.5">
              <Icon aria-hidden="true" className="size-4 shrink-0 text-text-muted" />
              <span className="min-w-0 wrap-anywhere">
                {file.name}{' '}
                <span className="text-text-muted">
                  {[
                    drawn ? '' : categoryLabel(file.mime, '', t),
                    formatSize(file.size, t, i18n.language),
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </span>
              </span>
            </span>
          </li>
        );
      })}
    </ul>
  );
}

interface PictureProps extends Pick<ApprovalFilesProps, 'alone'> {
  readonly src: string;
  readonly name: string;
}

/** The box keeps its height whatever becomes of the picture: the answers under it would otherwise move
 *  while a finger is on its way to one. */
function Picture({ src, name, alone }: PictureProps) {
  const { t } = useTranslation();
  const [failed, setFailed] = useState(false);
  return (
    <span className={cn('flex items-center', alone ? 'h-40' : 'h-24')}>
      {failed ? (
        <span className="flex aspect-square h-full items-center justify-center rounded-md border border-border">
          <FileImage aria-hidden="true" className="size-6 text-text-muted" />
        </span>
      ) : (
        <img
          src={src}
          alt={t('approval.files.picture', { name })}
          loading="lazy"
          decoding="async"
          onError={() => {
            setFailed(true);
          }}
          className="max-h-full max-w-full rounded-md object-contain"
        />
      )}
    </span>
  );
}
