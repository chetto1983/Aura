import { useState } from 'react';
import { Code, FileText, Film, Image as ImageIcon, Music } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { DocumentMatch } from './DocumentMatch';
import type { DocumentRow } from './documentsApi';
import { proposedName, titleOf, valuesFor, type LabelNames } from './documentsModel';
import { Checkbox } from '@/components/ui/checkbox';
import { formatDay } from '@/lib/day';
import { cn } from '@/lib/utils';

const ICONS: Readonly<Partial<Record<string, typeof FileText>>> = {
  code: Code,
  audio: Music,
  video: Film,
  image: ImageIcon,
};

const PICTURED = ['pdf', 'word', 'spreadsheet', 'presentation', 'image', 'video'];

/** The pills a picture has room for. */
const SHOWN_TAGS = 2;

/** What a picture was made from: a new one is asked for again after a failure. */
const revisionOf = (row: DocumentRow) => row.raw_sha256 ?? row.indexed_at;

/** The paper's first page, or its kind when there is none to show. */
function Thumbnail({
  row,
  small,
  failed,
  onFail,
}: {
  readonly row: DocumentRow;
  readonly small: boolean;
  readonly failed: boolean;
  readonly onFail: () => void;
}) {
  const { t } = useTranslation();
  const kind = row.file_type ?? 'other';
  const Icon = ICONS[kind] ?? FileText;
  if (PICTURED.includes(kind) && !failed) {
    return (
      <img
        loading="lazy"
        src={`/api/documents/${encodeURIComponent(row.id)}/thumbnail?v=${encodeURIComponent(revisionOf(row))}`}
        alt=""
        onError={onFail}
        className="size-full object-cover object-top"
      />
    );
  }
  return (
    <span className="grid size-full place-content-center justify-items-center gap-2 text-text-muted">
      <Icon aria-hidden="true" className={small ? 'size-5' : 'size-9'} />
      <span className={small ? 'sr-only' : 'text-xs'}>
        {t(`documents.workspace.fileTypes.${kind}`)}
      </span>
    </span>
  );
}

function Tags({ tags }: { readonly tags: readonly string[] }) {
  if (tags.length === 0) return null;
  const rest = tags.slice(SHOWN_TAGS);
  // An edge and a shadow: on a scanned page a flat grey pill was lost.
  const pill =
    'max-w-full truncate rounded-full border border-border-strong bg-surface px-2.5 py-0.5 text-xs text-text shadow-sm';
  return (
    <span className="absolute inset-x-2 bottom-2 flex flex-wrap justify-end gap-1">
      {tags.slice(0, SHOWN_TAGS).map((tag, index) => (
        <span key={index} className={pill} title={tag}>
          {tag}
        </span>
      ))}
      {rest.length > 0 && (
        <span className={pill} title={rest.join(', ')}>
          <span aria-hidden="true">+{rest.length}</span>
          <span className="sr-only">{rest.join(', ')}</span>
        </span>
      )}
    </span>
  );
}

interface DocumentCardProps {
  readonly row: DocumentRow;
  readonly names: LabelNames;
  /** A picture in a grid, or a line with a small picture. */
  readonly shape: 'card' | 'row';
  readonly selecting: boolean;
  readonly selected: boolean;
  /** Dims the picture of a paper left out while others are picked. */
  readonly dimmed: boolean;
  readonly onToggle: () => void;
  readonly onOpen: () => void;
}

/**
 * One paper: its picture, who it is from, its title, its type and day. A tap opens it. While
 * selecting, the whole paper is its checkbox's label and a tap picks it.
 */
export function DocumentCard(props: DocumentCardProps) {
  const { row, names, shape, selecting, selected, dimmed, onToggle, onOpen } = props;
  const { t, i18n } = useTranslation();
  const card = shape === 'card';
  // Held here: selecting draws the paper anew, and must not ask for a picture that already failed.
  const [failedRevision, setFailedRevision] = useState<string>();
  const named = (field: 'type' | 'counterparty' | 'tags') =>
    valuesFor(row, field).map(
      ({ value_key: key }) =>
        proposedName(key) ?? names[field].get(key) ?? t('documents.unknownLabel'),
    );
  const [correspondent] = named('counterparty');
  const title = titleOf(row.file_name);
  const day = valuesFor(row, 'document_date')[0]?.value_key ?? '';
  // A value that is no day is printed as it is: formatting it would throw, and take the list down.
  const shownDay = Number.isNaN(Date.parse(`${day}T12:00:00`))
    ? day
    : formatDay(day, i18n.language);
  const known = [named('type')[0], shownDay].filter(Boolean).join(' · ');
  const bold = 'truncate text-sm font-semibold text-text';
  const plain = 'truncate text-xs text-text-muted';

  const body = (
    <>
      <span className={cn('flex min-w-0 flex-col', card ? 'w-full px-3 py-2.5' : 'flex-1')}>
        {correspondent !== undefined && (
          <span data-line className={bold} title={correspondent}>
            {correspondent}
          </span>
        )}
        <span
          data-line
          data-title
          className={correspondent === undefined ? bold : plain}
          title={row.file_name}
        >
          {title}
        </span>
        {known !== '' && (
          <span data-line className={plain}>
            {known}
          </span>
        )}
        <DocumentMatch match={row.match} />
      </span>
      <span
        data-picture
        className={cn(
          // Drawn first, read last: the tags on it follow the paper's name.
          'relative order-first block shrink-0 overflow-hidden bg-surface-2',
          card
            ? 'aspect-[5/4] border-b border-border'
            : 'h-14 w-12 rounded-md border border-border',
          dimmed && 'opacity-50',
        )}
      >
        <Thumbnail
          row={row}
          small={!card}
          failed={failedRevision === revisionOf(row)}
          onFail={() => {
            setFailedRevision(revisionOf(row));
          }}
        />
        {card && <Tags tags={named('tags')} />}
      </span>
    </>
  );
  const layout = cn(
    'flex size-full min-w-0 text-left',
    card ? 'flex-col' : 'items-center gap-3 p-2.5',
  );
  const boxId = `pick-${row.id}`;

  return (
    <li
      className={cn(
        'relative min-w-0 overflow-hidden rounded-2xl border bg-surface',
        selected ? 'border-primary ring-1 ring-primary' : 'border-border',
      )}
    >
      {selecting ? (
        <>
          <label htmlFor={boxId} className={cn(layout, 'cursor-pointer', !card && 'pr-12')}>
            {body}
          </label>
          <Checkbox
            id={boxId}
            data-document-open
            aria-label={t('documents.bulk.selectRow', { name: row.file_name })}
            checked={selected}
            onCheckedChange={onToggle}
            className={cn(
              // The target is 44 px; the disc behind the box is smaller, to leave the letterhead.
              'absolute isolate h-[44px] w-[44px] rounded-full before:absolute before:inset-2 before:-z-10 before:rounded-full before:bg-surface/90',
              card ? 'top-1 left-1' : 'top-1/2 right-1 -translate-y-1/2',
            )}
          />
        </>
      ) : (
        <button
          type="button"
          data-document-open
          onClick={onOpen}
          className={cn(
            layout,
            'outline-none hover:bg-surface-2 focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset',
          )}
        >
          {body}
        </button>
      )}
    </li>
  );
}
