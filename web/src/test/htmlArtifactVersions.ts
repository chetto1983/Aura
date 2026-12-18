import { QueryClient } from '@tanstack/react-query';
import type { SidePanelTenant } from '../shell/useSidePanel';

// One HTML artifact delivered `count` times into conversation conv-1, as the side panel tests
// seed it: versions html-0 … html-<count-1>, oldest first, all from /workspace/kpi.html.

const html = (id: string, day: number) => ({
  id,
  status: 'accepted',
  modality: 'document',
  file_name: 'kpi.html',
  mime_type: 'text/html',
  declared_size_bytes: 1,
  size_bytes: 1,
  source_kind: 'agent',
  content_hash: id,
  metadata: { box_path: '/workspace/kpi.html' },
  created_at: `2026-12-0${String(day)}T00:00:00Z`,
});

export function seededClient(count = 2): QueryClient {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  });
  client.setQueryData(
    ['assets', 'conv-1'],
    Array.from({ length: count }, (_, i) => html(`html-${String(i)}`, i + 1)),
  );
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
