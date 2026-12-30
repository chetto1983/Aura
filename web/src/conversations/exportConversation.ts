// Conversation export (fix-plan 2.10 "wire export UI"): the server owns
// GET /api/conversations/{id}/export — owner-scoped (foreign/absent -> 404),
// read-only, the raw Markdown dump of every persisted turn (prd.md §7). This
// module is the client leg: fetch the body and hand it to the browser as a
// download named by the server's Content-Disposition (RFC-6266: quoted ASCII
// fallback + filename*=UTF-8'' extended param — internal/agui/content_disposition.go).

import { downloadBlob, filenameFromContentDisposition } from '@/lib/download';

/**
 * GET the Markdown export for a conversation and trigger a browser download.
 * Read-only, same-origin credentials, no Idempotency-Key. Throws on a non-2xx
 * response (404 for foreign/absent ids) — the caller decides how to surface it.
 */
export async function exportConversationMarkdown(conversationId: string): Promise<void> {
  const res = await fetch(`/api/conversations/${encodeURIComponent(conversationId)}/export`, {
    method: 'GET',
    credentials: 'same-origin',
  });
  if (!res.ok) {
    throw new Error(`HTTP ${String(res.status)}`);
  }
  const blob = await res.blob();
  const filename = filenameFromContentDisposition(
    res.headers.get('Content-Disposition'),
    'conversation.md',
  );
  downloadBlob(blob, filename);
}
