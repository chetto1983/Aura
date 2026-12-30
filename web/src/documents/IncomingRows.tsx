import { useEffect, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Check, Clock, FileText, X } from 'lucide-react';
import { Thumbnail } from './DocumentCard';
import { UploadDuplicates } from './DocumentDuplicates';
import { paperWords, titleOf, type LabelNames } from './documentsModel';
import type { IncomingFile, useDocumentUploads } from './useDocumentUploads';
import type { IngestionState } from './workspaceApi';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

/** More rows than these would push the documents off the screen (twenty uploads at once). */
const SHOWN = 3;

type Phase =
  | 'queued'
  | 'uploading'
  | 'reading'
  | 'unreadable'
  | 'understood'
  | 'unrecognised'
  | 'done'
  | 'failed'
  | 'needs_file';

/** The indexer answers for the whole library, not for one file: it has answered since the upload,
 * stopped with errors, and the file has still no document. If one appears later, the row follows. */
function unreadable(item: IncomingFile, ingestion: IngestionState | null | undefined): boolean {
  return (
    item.observedAt !== undefined &&
    ingestion?.status === 'ready' &&
    ingestion.in_progress === 0 &&
    ingestion.errors > 0 &&
    (ingestion.observed_at ?? '') > item.observedAt
  );
}

function phaseOf(
  item: IncomingFile,
  correspondent: string | undefined,
  ingestion: IngestionState | null | undefined,
): Phase {
  if (item.status !== 'waiting') return item.status;
  const { row } = item;
  if (!row) return unreadable(item, ingestion) ? 'unreadable' : 'reading';
  if (row.fill === 'skipped' || row.fill === 'before') return 'done';
  if (row.fill === 'filled' || row.reviewed_at !== undefined)
    return correspondent === undefined ? 'unrecognised' : 'understood';
  return 'reading';
}

function Picture({ item }: { readonly item: IncomingFile }) {
  const [failed, setFailed] = useState(false);
  return (
    <span className="order-first grid h-14 w-12 shrink-0 place-content-center overflow-hidden rounded-md border border-border bg-surface-2">
      {item.row ? (
        <Thumbnail
          row={item.row}
          small
          failed={failed}
          onFail={() => {
            setFailed(true);
          }}
        />
      ) : (
        <FileText aria-hidden="true" className="size-5 text-text-muted" />
      )}
    </span>
  );
}

interface IncomingRowsProps {
  readonly uploads: ReturnType<typeof useDocumentUploads>;
  readonly ingestion: IngestionState | null | undefined;
  readonly names: LabelNames;
  readonly onOpen: (documentId: string, key: string) => void;
}

/** The files being taken in, each saying in words what Aura has understood of it. */
export function IncomingRows({ uploads, ingestion, names, onOpen }: IncomingRowsProps) {
  const { t, i18n } = useTranslation();
  const [all, setAll] = useState(false);
  const rows = uploads.items.slice(0, all ? undefined : SHOWN).map((item) => {
    const words =
      item.row && paperWords(item.row, names, t('documents.unknownLabel'), i18n.language);
    return { item, words, phase: phaseOf(item, words?.correspondent, ingestion) };
  });
  const understood = rows
    .filter(({ phase }) => phase === 'understood' || phase === 'done')
    .map(({ item }) => item.key);
  // Seen is on the screen: a row drawn in a hidden tab was not.
  useEffect(() => {
    const look = () => {
      if (document.visibilityState !== 'hidden' && understood.length > 0)
        uploads.markSeen(understood);
    };
    look();
    document.addEventListener('visibilitychange', look);
    return () => {
      document.removeEventListener('visibilitychange', look);
    };
  });
  if (uploads.items.length === 0) return null;
  const rest = uploads.items.length - rows.length;
  return (
    <section aria-label={t('documents.workspace.justUploaded')} className="shrink-0 px-3 py-2">
      {uploads.lookupFailed && (
        <p role="alert" className="pb-2 text-sm text-warning">
          {t('documents.workspace.lookupFailed')}
        </p>
      )}
      <ul className="grid gap-2 lg:grid-cols-2 2xl:grid-cols-3">
        {rows.map(({ item, words, phase }) => (
          <IncomingRow
            key={item.key}
            item={item}
            phase={phase}
            words={words}
            uploads={uploads}
            onOpen={onOpen}
          />
        ))}
      </ul>
      {rest > 0 && (
        <Button
          variant="ghost"
          size="sm"
          className="mt-1 min-h-[44px] text-info md:min-h-8"
          onClick={() => {
            setAll(true);
          }}
        >
          {t('documents.workspace.more_rows', { count: rest })}
        </Button>
      )}
    </section>
  );
}

const STATUS: Readonly<Partial<Record<Phase, { readonly key: string; readonly tone: string }>>> = {
  queued: { key: 'documents.workspace.queued', tone: 'text-text-muted' },
  uploading: { key: 'documents.workspace.uploading', tone: 'text-text-muted' },
  reading: { key: 'documents.workspace.reading', tone: 'text-text-muted' },
  unrecognised: { key: 'documents.workspace.unrecognised', tone: 'text-warning' },
  unreadable: { key: 'documents.workspace.unreadable', tone: 'text-warning' },
  failed: { key: 'documents.workspace.failed', tone: 'text-danger' },
  needs_file: { key: 'documents.workspace.needs_file', tone: 'text-warning' },
};

function IncomingRow({
  item,
  phase,
  words,
  uploads,
  onOpen,
}: {
  readonly item: IncomingFile;
  readonly phase: Phase;
  readonly words: ReturnType<typeof paperWords> | undefined;
  readonly uploads: ReturnType<typeof useDocumentUploads>;
  readonly onOpen: (documentId: string, key: string) => void;
}) {
  const { t } = useTranslation();
  const name = titleOf(item.name);
  // Who it is from heads the row; failing that, its type and day.
  const heads: Partial<Record<Phase, string | undefined>> = {
    understood: words?.correspondent,
    unrecognised: words?.known === '' ? undefined : words?.known,
  };
  const title = heads[phase] ?? name;
  const status = STATUS[phase];
  const documentId = item.row?.id;
  const body = (
    <>
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate text-sm font-semibold text-text">{title}</span>
        {title !== name && <span className="truncate text-xs text-text-muted">{name}</span>}
        {phase === 'understood' && words?.known ? (
          <Line tone="text-success" icon={<Check aria-hidden="true" className="size-3.5" />}>
            {words.known}
          </Line>
        ) : (
          status && (
            <Line
              tone={status.tone}
              icon={phase === 'reading' && <Clock aria-hidden="true" className="size-3.5" />}
            >
              {t(status.key)}
            </Line>
          )
        )}
      </span>
      {/* Drawn first, read last, as on a card. */}
      <Picture item={item} />
    </>
  );
  const layout = 'flex min-w-0 flex-1 items-center gap-3 rounded-xl p-2 text-left';
  return (
    <li className="min-w-0 rounded-2xl border border-border bg-surface p-0.5">
      <div className="flex items-center gap-1">
        {documentId === undefined ? (
          <div className={layout}>{body}</div>
        ) : (
          <button
            type="button"
            className={cn(
              layout,
              'outline-none hover:bg-surface-2 focus-visible:ring-2 focus-visible:ring-ring',
            )}
            onClick={() => {
              onOpen(documentId, item.key);
            }}
          >
            {body}
          </button>
        )}
        {phase !== 'queued' && phase !== 'uploading' && (
          <Button
            variant="ghost"
            size="icon"
            className="min-h-[44px] min-w-[44px]"
            aria-label={`${t('documents.workspace.dismiss')}: ${item.name}`}
            onClick={() => {
              uploads.dismiss(item.key);
            }}
          >
            <X aria-hidden="true" />
          </Button>
        )}
      </div>
      {phase === 'failed' && (
        <div className="flex flex-wrap items-center gap-2 px-2 pb-2">
          {item.error && (
            <p role="alert" className="min-w-0 flex-1 text-xs break-words text-danger">
              {item.error}
            </p>
          )}
          {item.file && (
            <Button
              variant="outline"
              size="sm"
              className="min-h-[44px] md:min-h-8"
              onClick={() => {
                uploads.retry(item.key);
              }}
            >
              {t('documents.workspace.retry')}
            </Button>
          )}
        </div>
      )}
      {phase === 'needs_file' && (
        <label className="block px-2 pb-2 text-sm text-info">
          {t('documents.workspace.choose')}
          <input
            type="file"
            className="block min-h-[44px] max-w-full text-xs"
            onChange={(event) => {
              const file = event.target.files?.[0];
              if (file) uploads.retry(item.key, file);
            }}
          />
        </label>
      )}
      {documentId !== undefined && (
        <div className="px-2 [&_a]:inline-flex [&_a]:min-h-[44px] [&_a]:items-center md:[&_a]:min-h-8">
          <UploadDuplicates documentId={documentId} />
        </div>
      )}
    </li>
  );
}

function Line({
  tone,
  icon,
  children,
}: {
  readonly tone: string;
  readonly icon: ReactNode;
  readonly children: ReactNode;
}) {
  return (
    <span role="status" className={cn('flex items-center gap-1 text-xs', tone)}>
      {icon}
      <span className="min-w-0">{children}</span>
    </span>
  );
}
