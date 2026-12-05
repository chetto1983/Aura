import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { DocumentRefLink } from './DocumentDuplicates';
import { fetchSimilar } from './documentsApi';
import { useCapabilities } from '@/admin/useAdmin';

/** The "Simili" tab (plan 2026-12-04 Task 2): the documents most like this one, best first, as
 * links. Its exact copies are not among them: the details list those as duplicates. */
export function DocumentSimilar({ id }: { readonly id: string }) {
  const { t } = useTranslation();
  const { identityId } = useCapabilities();
  const similar = useQuery({
    queryKey: ['document-similar', identityId, id],
    enabled: !!identityId,
    queryFn: ({ signal }) => fetchSimilar(id, signal),
  });
  if (similar.isError) return <p role="alert">{t('documents.detail.similarFailed')}</p>;
  if (similar.data === undefined) return null;
  const { documents, legs } = similar.data;
  return (
    <section aria-labelledby="document-similar" className="text-sm">
      <h3 id="document-similar" className="sr-only">
        {t('documents.detail.similar')}
      </h3>
      {documents.length === 0 ? (
        <p className="text-text-muted">{t('documents.detail.similarNone')}</p>
      ) : (
        <ol className="list-decimal space-y-1 pl-5">
          {documents.map((doc) => (
            <li key={doc.id}>
              <DocumentRefLink doc={doc} />
            </li>
          ))}
        </ol>
      )}
      {legs === 'lexical' && (
        <p className="mt-2 text-xs text-text-muted">{t('documents.detail.similarLexical')}</p>
      )}
    </section>
  );
}
