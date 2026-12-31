import type { ReactNode } from 'react';
import { act, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { vi } from 'vitest';
import { ArtifactPanelView } from '../chat/artifacts/ArtifactPanelView';
import type { Asset } from '../chat/attachments/types';
import { SidePanelContext, type SidePanelSlot } from '../shell/sidePanelContext';
import { idleHands } from './idleHands';
import { htmlVersion } from './htmlArtifactVersions';

// One artifact in the side panel, over a slot the test reads. The suite mocks the viewer and the
// attachments' API itself: a mock belongs to the file that declares it.

export const V1 = htmlVersion('v1', 1, 'A');
export const V2 = htmlVersion('v2', 2, 'B');
export const V3 = htmlVersion('v3', 3, 'C');

export const shown = (assetId: string) => ({
  assetId,
  fileName: 'kpi.html',
  mimeType: 'text/html',
});

export function setup(
  assets: Asset[] | undefined,
  assetId: string,
  from: 'chat' | 'list' = 'chat',
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  });
  if (assets !== undefined) client.setQueryData(['assets', 't-1'], assets);
  const openArtifact = vi.fn();
  const sendToChat = vi.fn<(text: string, undelivered: () => void) => boolean>(() => true);
  let slot: SidePanelSlot = {
    shownSession: null,
    openBrowser: vi.fn(),
    autoOpenBrowser: vi.fn(),
    openArtifact,
    sendToChat,
    ...idleHands(),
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
    /** Mounts the view again, as crossing the `lg` breakpoint does. */
    remount: (id: string) => {
      utils.unmount();
      render(view(id), { wrapper });
    },
    client,
    openArtifact,
    sendToChat,
    show: (id: string) => {
      utils.rerender(view(id));
    },
    /** Gives the view a new slot object, as the shell does when what the slot shows changes. */
    newSlot: (id: string) => {
      slot = { ...slot, openArtifact: vi.fn() };
      utils.rerender(view(id));
      return slot.openArtifact;
    },
    unmount: utils.unmount,
  };
}

// react-query tells its observers on a zero-delay timer: a fake clock runs it inside act.
export async function deliver(client: QueryClient, assets: Asset[]) {
  vi.useFakeTimers({ toFake: ['setTimeout'] });
  try {
    await act(async () => {
      client.setQueryData(['assets', 't-1'], assets);
      await vi.advanceTimersByTimeAsync(0);
    });
  } finally {
    vi.useRealTimers();
  }
}

export const button = (name: string) => screen.getByRole<HTMLButtonElement>('button', { name });
