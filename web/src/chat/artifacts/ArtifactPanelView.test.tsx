import { type ReactNode } from 'react';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n/i18n';
import { SidePanelContext, type SidePanelSlot } from '../../shell/sidePanelContext';
import type { Asset } from '../attachments/types';
import { ArtifactPanelView } from './ArtifactPanelView';

vi.mock('../attachments/api', () => ({ listThreadAssets: vi.fn() }));
vi.mock('./HtmlArtifactViewer', () => ({
  default: ({
    assetId,
    headerExtra,
    closeLabel,
  }: {
    assetId: string;
    headerExtra?: ReactNode;
    closeLabel?: string;
  }) => (
    <div data-testid={`viewer-${assetId}`}>
      <span data-testid="close-label">{closeLabel}</span>
      {headerExtra}
    </div>
  ),
}));

const BOX = { box_path: '/workspace/artifacts/kpi.html' };
const version = (id: string, day: number, hash: string): Asset => ({
  id,
  status: 'accepted',
  modality: 'document',
  file_name: 'kpi.html',
  mime_type: 'text/html',
  declared_size_bytes: 1,
  size_bytes: 1,
  source_kind: 'agent',
  content_hash: hash,
  metadata: BOX,
  created_at: `2026-12-${String(day).padStart(2, '0')}T00:00:00Z`,
});
const V1 = version('v1', 1, 'A');
const V2 = version('v2', 2, 'B');
const V3 = version('v3', 3, 'C');

const shown = (assetId: string) => ({ assetId, fileName: 'kpi.html', mimeType: 'text/html' });

function setup(assets: Asset[] | undefined, assetId: string, from: 'chat' | 'list' = 'chat') {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  });
  if (assets !== undefined) client.setQueryData(['assets', 't-1'], assets);
  const openArtifact = vi.fn();
  const slot: SidePanelSlot = {
    shownSession: null,
    openBrowser: vi.fn(),
    autoOpenBrowser: vi.fn(),
    shownArtifactId: assetId,
    openArtifact,
  };
  const wrapper = ({ children }: { children: ReactNode }) => (
    <SidePanelContext.Provider value={slot}>
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    </SidePanelContext.Provider>
  );
  const view = (id: string) => (
    <ArtifactPanelView artifact={shown(id)} from={from} conversationId="t-1" onClose={vi.fn()} />
  );
  const utils = render(view(assetId), { wrapper });
  return {
    client,
    openArtifact,
    show: (id: string) => {
      utils.rerender(view(id));
    },
    unmount: utils.unmount,
  };
}

const button = (name: string) => screen.getByRole<HTMLButtonElement>('button', { name });

describe('ArtifactPanelView stepper', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en');
  });
  afterEach(async () => {
    await i18n.changeLanguage('en');
  });

  it('shows the version stepper for a grouped artifact', async () => {
    setup([V1, V2, V3], 'v2');
    expect(await screen.findByText('v2 of 3')).toBeTruthy();
    expect(button('Previous version')).toBeTruthy();
    expect(button('Next version')).toBeTruthy();
  });

  it('speaks Italian', async () => {
    await i18n.changeLanguage('it');
    setup([V1, V2, V3], 'v2');
    expect(await screen.findByText('v2 di 3')).toBeTruthy();
    expect(button('Versione precedente')).toBeTruthy();
    expect(button('Versione successiva')).toBeTruthy();
  });

  it('opens the version the card delivered', async () => {
    setup([V1, V2], 'v1');
    expect(await screen.findByText('v1 of 2')).toBeTruthy();
  });

  it('finds a delivery collapsed into the run of an older version', async () => {
    setup([V1, version('v1-again', 2, 'A'), version('v2', 3, 'B')], 'v1-again');
    expect(await screen.findByText('v1 of 2')).toBeTruthy();
  });

  it('steps to the next version, keeping where the artifact was opened from', async () => {
    const { openArtifact } = setup([V1, V2, V3], 'v2', 'list');
    await screen.findByText('v2 of 3');
    fireEvent.click(button('Next version'));
    expect(openArtifact).toHaveBeenCalledWith(shown('v3'), 'list');
    fireEvent.click(button('Previous version'));
    expect(openArtifact).toHaveBeenLastCalledWith(shown('v1'), 'list');
  });

  it('disables previous on v1 and next on the newest', async () => {
    const { show } = setup([V1, V2], 'v1');
    await screen.findByText('v1 of 2');
    expect(button('Previous version').disabled).toBe(true);
    expect(button('Next version').disabled).toBe(false);
    show('v2');
    expect(button('Previous version').disabled).toBe(false);
    expect(button('Next version').disabled).toBe(true);
  });

  it('hides the stepper for a single version, an unknown asset and a missing list', () => {
    for (const [assets, id] of [
      [[V1], 'v1'],
      [[V1, V2], 'elsewhere'],
      [undefined, 'v1'],
    ] as const) {
      const { unmount } = setup(assets ? [...assets] : undefined, id);
      expect(screen.queryByRole('button', { name: 'Next version' })).toBeNull();
      expect(screen.queryByText(/ of /)).toBeNull();
      unmount();
    }
  });
});

describe('ArtifactPanelView close label', () => {
  it.each([
    ['en', 'list', 'Back to artifacts'],
    ['en', 'chat', 'Close'],
    ['it', 'list', 'Torna agli artefatti'],
    ['it', 'chat', 'Chiudi'],
  ] as const)('%s, opened from the %s: %s', async (lang, from, label) => {
    await i18n.changeLanguage(lang);
    setup([V1], 'v1', from);
    expect((await screen.findByTestId('close-label')).textContent).toBe(label);
    await i18n.changeLanguage('en');
  });
});

describe('ArtifactPanelView following', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en');
  });

  const deliver = async (client: QueryClient, assets: Asset[]) => {
    await act(async () => {
      client.setQueryData(['assets', 't-1'], assets);
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
  };

  it('moves to a new version when the newest one is shown', async () => {
    const { client, openArtifact } = setup([V1, V2], 'v2', 'list');
    await screen.findByText('v2 of 2');
    await deliver(client, [V1, V2, V3]);
    expect(openArtifact).toHaveBeenCalledExactlyOnceWith(shown('v3'), 'list');
  });

  it('stays on an older version when a new one arrives', async () => {
    const { client, openArtifact } = setup([V1, V2], 'v1');
    await screen.findByText('v1 of 2');
    await deliver(client, [V1, V2, V3]);
    expect(openArtifact).not.toHaveBeenCalled();
    expect(screen.getByText('v1 of 3')).toBeTruthy();
  });

  it('follows from a duplicate delivery that folded into the newest run', async () => {
    const dup = version('v2-again', 3, 'B');
    const { client, openArtifact } = setup([V1, V2, dup], 'v2-again');
    await screen.findByText('v2 of 2');
    await deliver(client, [V1, V2, dup, version('v3', 4, 'C')]);
    expect(openArtifact).toHaveBeenCalledExactlyOnceWith(shown('v3'), 'chat');
  });

  it('does not move when an equal delivery repeats the newest', async () => {
    const { client, openArtifact } = setup([V1, V2], 'v2');
    await screen.findByText('v2 of 2');
    await deliver(client, [V1, V2, version('v2-again', 3, 'B')]);
    expect(openArtifact).not.toHaveBeenCalled();
    expect(screen.getByText('v2 of 2')).toBeTruthy();
  });

  it('does not navigate when the list arrives after the first render', async () => {
    const { client, openArtifact } = setup(undefined, 'v2');
    await deliver(client, [V1, V2]);
    await screen.findByText('v2 of 2');
    expect(openArtifact).not.toHaveBeenCalled();
  });

  it('does not follow after stepping back and a newer version lands', async () => {
    const { client, openArtifact, show } = setup([V1, V2], 'v2');
    await screen.findByText('v2 of 2');
    show('v1');
    await deliver(client, [V1, V2, V3]);
    expect(openArtifact).not.toHaveBeenCalled();
  });
});
