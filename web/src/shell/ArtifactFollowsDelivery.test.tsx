import { act, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import '../i18n/i18n';
import { ArtifactPanelView } from '../chat/artifacts/ArtifactPanelView';
import type { Asset } from '../chat/attachments/types';
import { mediaQueryList } from '../test/mediaQuery';
import { SidePanelContext } from './sidePanelContext';
import { useSidePanel } from './useSidePanel';
import { useSurfaceRestore } from './useSurfaceRestore';

vi.mock('../chat/attachments/api', () => ({ listThreadAssets: vi.fn() }));
vi.mock('../chat/artifacts/HtmlArtifactViewer', () => ({
  default: ({ assetId }: { assetId: string }) => <div data-testid={`viewer-${assetId}`} />,
}));

const version = (id: string, day: number): Asset => ({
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
  created_at: `2026-12-${String(day).padStart(2, '0')}T00:00:00Z`,
});

describe('an open artifact and a delivery', () => {
  beforeEach(() => {
    localStorage.clear();
    window.matchMedia = (query: string) => mediaQueryList(query, true);
  });

  it('moves to the new version when the delivery also auto-opens the list', async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, staleTime: Infinity } },
    });
    client.setQueryData(['assets', 't-1'], [version('v1', 1), version('v2', 2)]);
    let side!: ReturnType<typeof useSidePanel>;
    function Harness() {
      const surfaces = useSurfaceRestore();
      side = useSidePanel(surfaces, ['chat-navigation', 'chat-workspace'], 't-1', vi.fn());
      const { tenant } = side;
      return (
        <SidePanelContext.Provider value={side.slot}>
          {tenant?.kind === 'artifact' && (
            <ArtifactPanelView
              artifact={tenant}
              from={tenant.from}
              conversationId="t-1"
              onClose={vi.fn()}
            />
          )}
        </SidePanelContext.Provider>
      );
    }
    render(
      <QueryClientProvider client={client}>
        <Harness />
      </QueryClientProvider>,
    );
    act(() => {
      side.slot.openArtifact(
        { assetId: 'v2', fileName: 'kpi.html', mimeType: 'text/html' },
        'chat',
      );
    });
    await screen.findByTestId('viewer-v2');

    await act(async () => {
      client.setQueryData(
        ['assets', 't-1'],
        [version('v1', 1), version('v2', 2), version('v3', 3)],
      );
      side.autoOpen({ kind: 'list' });
      await new Promise((resolve) => setTimeout(resolve, 0));
    });

    expect(await screen.findByTestId('viewer-v3')).toBeTruthy();
    expect(side.tenant).toMatchObject({ kind: 'artifact', assetId: 'v3' });
  });
});
