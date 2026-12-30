import type { DocumentRow } from './documentsApi';
import { previewKind, type PreviewKind } from '@/chat/artifacts/artifactMeta';
import type { CraftApp } from '@/chat/artifacts/renderers/CraftFrame';

/** How a document's file is shown beside its fields. */
export function paperKind(doc: DocumentRow): PreviewKind {
  return previewKind('', doc.file_name, doc.file_type);
}

const EDITORS: Readonly<Partial<Record<PreviewKind, CraftApp>>> = {
  pdf: 'pdfcraft',
  image: 'photocraft',
  video: 'filmcraft',
};

/** The app that edits a file the page shows without one. A Word, Excel or PowerPoint file is in its
 * app from the start. */
export function editorOf(doc: DocumentRow): CraftApp | undefined {
  return EDITORS[paperKind(doc)];
}
