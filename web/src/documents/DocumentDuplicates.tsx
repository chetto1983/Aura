import { useQuery } from '@tanstack/react-query';
import { Link } from 'react-router';
import { useTranslation } from 'react-i18next';
import { fetchDocument, type DocumentRef } from './documentsApi';
import { documentHref, readDocumentQuery } from './documentRoute';
import { useCapabilities } from '@/admin/useAdmin';

const LIBRARY = readDocumentQuery('file_type=all');

/** A link that opens another document's detail over the whole library. */
export function DocumentRefLink({ doc }: { readonly doc: DocumentRef }) {
  return (
    <Link
      className="break-all text-info underline"
      to={documentHref(doc.id, '/documents/library', LIBRARY)}
    >
      {doc.file_name}
    </Link>
  );
}

/** The other documents that hold the same bytes, as links; nothing when there are none. */
export function DocumentDuplicates({
  duplicates,
}: {
  readonly duplicates: readonly DocumentRef[];
}) {
  const { t } = useTranslation();
  if (duplicates.length === 0) return null;
  return (
    <section aria-labelledby="document-duplicates" className="mb-4 text-sm">
      <h3 id="document-duplicates" className="font-semibold">
        {t('documents.detail.duplicates')}
      </h3>
      <p className="text-xs text-text-muted">{t('documents.detail.duplicatesHint')}</p>
      <ul className="mt-1 space-y-1">
        {duplicates.map((doc) => (
          <li key={doc.id}>
            <DocumentRefLink doc={doc} />
          </li>
        ))}
      </ul>
    </section>
  );
}

/** The warning an upload shows once its document is indexed and an older one holds the same
 * bytes, naming only the older ones: the most recent copy warns, the first does not (operator,
 * 2026-12-04). The upload is kept: the operator decides what to remove. */
export function UploadDuplicates({ documentId }: { readonly documentId: string }) {
  const { t } = useTranslation();
  const { identityId } = useCapabilities();
  const detail = useQuery({
    queryKey: ['document', identityId, documentId],
    enabled: !!identityId,
    queryFn: ({ signal }) => fetchDocument(documentId, signal),
  });
  const duplicates = (detail.data?.duplicates ?? []).filter((doc) => doc.older);
  if (duplicates.length === 0) return null;
  return (
    <div role="alert" className="basis-full text-sm text-warning">
      <p>{t('documents.workspace.duplicateOf')}</p>
      <ul className="ml-4 list-disc">
        {duplicates.map((doc) => (
          <li key={doc.id}>
            <DocumentRefLink doc={doc} />
          </li>
        ))}
      </ul>
    </div>
  );
}
