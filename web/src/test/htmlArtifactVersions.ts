import { QueryClient } from '@tanstack/react-query';
import type { Asset } from '../chat/attachments/types';
import type { SidePanelTenant } from '../shell/useSidePanel';

/** One delivery of kpi.html from /workspace/kpi.html. Deliveries with the same `hash` fold into
 *  one version. */
export const htmlVersion = (id: string, day: number, hash = id): Asset => ({
  id,
  status: 'accepted',
  modality: 'document',
  file_name: 'kpi.html',
  mime_type: 'text/html',
  declared_size_bytes: 1,
  size_bytes: 1,
  source_kind: 'agent',
  content_hash: hash,
  metadata: { box_path: '/workspace/kpi.html' },
  created_at: `2026-12-${String(day).padStart(2, '0')}T00:00:00Z`,
});

/** kpi.html delivered `count` times: versions html-0 … html-<count-1>, oldest first. */
export const htmlVersions = (count: number): Asset[] =>
  Array.from({ length: count }, (_, i) => htmlVersion(`html-${String(i)}`, i + 1));

/** A client holding htmlVersions(count) as conversation conv-1's assets, as the side panel tests
 *  seed it. */
export function seededClient(count = 2): QueryClient {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  });
  client.setQueryData(['assets', 'conv-1'], htmlVersions(count));
  return client;
}

export const artifactFrom = (
  from: 'chat' | 'list',
  assetId = 'html-1',
): Extract<SidePanelTenant, { kind: 'artifact' }> => ({
  kind: 'artifact',
  assetId,
  fileName: 'kpi.html',
  mimeType: 'text/html',
  from,
});
