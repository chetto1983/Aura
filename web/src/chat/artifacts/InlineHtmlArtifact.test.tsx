import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import '../../i18n/i18n';
import { SidePanelContext, type SidePanelSlot } from '../../shell/sidePanelContext';
import { idleHands } from '../../test/idleHands';
import InlineHtmlArtifact from './InlineHtmlArtifact';

vi.mock('../displays/shiki', () => ({
  highlightCode: () => Promise.resolve(null),
  canHighlight: () => true,
}));

const artifact = { assetId: 'html-1', fileName: 'weather.html', mimeType: 'text/html' };

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('InlineHtmlArtifact', () => {
  it('the expand button opens the panel', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('<h1>Weather</h1>'))),
    );
    const slot: SidePanelSlot = {
      shownSession: null,
      openBrowser: vi.fn(),
      autoOpenBrowser: vi.fn(),
      openArtifact: vi.fn(),
      sendToChat: vi.fn(() => true),
      ...idleHands(),
    };
    render(
      <SidePanelContext.Provider value={slot}>
        <InlineHtmlArtifact {...artifact} />
      </SidePanelContext.Provider>,
    );
    fireEvent.click(screen.getByRole('button', { name: 'Expand artifact' }));
    expect(slot.openArtifact).toHaveBeenCalledWith(artifact, 'chat');
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('falls back to the dialog outside the shell', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('<h1>Weather</h1>'))),
    );
    render(<InlineHtmlArtifact {...artifact} />);
    fireEvent.click(screen.getByRole('button', { name: 'Expand artifact' }));
    expect(await screen.findByRole('dialog')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Back to conversation' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
  });
});
