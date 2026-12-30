import { useTranslation } from 'react-i18next';
import { sourceOf, type DocumentDetail, type HistoryEvent } from './documentsApi';
import type { DetailNames } from './detailNames';
import { formatMomentDay } from '@/lib/day';

interface DocumentHistoryProps {
  readonly doc: DocumentDetail;
  readonly names: DetailNames;
}

/** The fields whose names are feminine in Italian, which what was done to them agrees with. */
const FEMININE = ['document_date', 'tag', 'note'];

/**
 * A document's history in words: every value set, accepted, rejected or removed, by whom and on what
 * day, oldest first, then whether the person has checked it. It shows no key: a move's is a path.
 */
export function DocumentHistory({ doc, names }: DocumentHistoryProps) {
  const { t, i18n } = useTranslation();
  const day = (at: string) => formatMomentDay(at, i18n.language);
  const did = (event: HistoryEvent) => {
    const who = event.actor === 'operator' ? 'operator' : sourceOf(event.actor);
    const context = FEMININE.includes(event.field) ? 'feminine' : 'masculine';
    if (event.action === 'set' && who === 'aura')
      return t('documents.detail.recognised', { context });
    if (event.action === 'set' && who === 'copied')
      return t('documents.detail.copied', { context });
    const what = t(`documents.detail.action.${event.action}`, { context });
    return who === null ? what : `${what} ${t(`documents.detail.actor.${who}`)}`;
  };
  const line = (event: HistoryEvent) => {
    const words = `${did(event)} · ${day(event.at)}`;
    if (['reviewed', 'moved', 'renamed'].includes(event.action)) return words;
    return `${names.field(event.field)}: ${names.value(event.field, event.value_key)}, ${words}`;
  };

  return (
    <section className="flex flex-col gap-3">
      <ul
        aria-label={t('documents.detail.history')}
        className="flex flex-col gap-2 text-sm text-text"
      >
        {doc.history.map((event) => (
          <li
            key={`${event.at}:${event.action}:${event.field}:${event.value_key}`}
            className="border-l-2 border-border-strong pl-3 break-words"
          >
            {line(event)}
          </li>
        ))}
      </ul>
      <p className="text-sm font-semibold text-text-muted">
        {doc.reviewed_at === undefined
          ? t('documents.detail.notReviewed')
          : t('documents.detail.reviewedAt', { when: day(doc.reviewed_at) })}
      </p>
    </section>
  );
}
