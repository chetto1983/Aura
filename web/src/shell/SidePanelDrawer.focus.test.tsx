import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClientProvider } from '@tanstack/react-query';
import { describe, expect, it, vi } from 'vitest';
import '../i18n/i18n';
import { artifactFrom, seededClient } from '../test/htmlArtifactVersions';
import { SidePanelDrawer } from './ChatSidePanel';
import type { SidePanelTenant } from './useSidePanel';

// Keyboard focus in the drawer that holds the side panel below `lg`: it is modal, so focus must
// never fall to <body> or tab out behind it while its content changes.

vi.mock('../chat/attachments/api', () => ({
  listThreadAssets: vi.fn(() => Promise.resolve([])),
}));
vi.mock('../chat/artifacts/ArtifactsPanel', () => ({
  ArtifactsPanel: () => (
    <button type="button" data-testid="artifact-row">
      kpi.html
    </button>
  ),
}));
vi.mock('../chat/artifacts/HtmlArtifactViewer', () => import('../test/htmlArtifactViewerStub'));

describe('the drawer artifact panel keeps focus through a step', () => {
  const steps = seededClient(3);
  const at = (n: number) => ({ ...artifactFrom('chat'), assetId: `html-${String(n)}` });
  function shown(tenant: SidePanelTenant) {
    return (
      <QueryClientProvider client={steps}>
        <input aria-label="composer" />
        <SidePanelDrawer
          open
          tenant={tenant}
          conversationId="conv-1"
          onClose={vi.fn()}
          onOpenBoard={vi.fn()}
          onShowList={vi.fn()}
        />
      </QueryClientProvider>
    );
  }
  const viewRoot = () =>
    screen.getByRole('dialog', { name: 'kpi.html' }).querySelector('[tabindex="-1"]');

  it('a step leaves focus on the new next button, and on the view root when it is disabled', async () => {
    const { rerender } = render(shown(at(0)));
    const next = await screen.findByRole('button', { name: 'Next version' });
    next.focus();
    rerender(shown(at(1)));
    await screen.findByTestId('viewer-html-1');
    const pressed = screen.getByRole('button', { name: 'Next version' });
    expect(pressed).not.toBe(next);
    expect(document.activeElement).toBe(pressed);

    rerender(shown(at(2)));
    await screen.findByTestId('viewer-html-2');
    expect(document.activeElement).toBe(viewRoot());

    screen.getByRole('button', { name: 'Previous version' }).focus();
    rerender(shown(at(1)));
    await screen.findByTestId('viewer-html-1');
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Previous version' }));
  });

  it('Tab from the view root wraps to the first control, Shift+Tab to the last', async () => {
    const { rerender } = render(shown(at(1)));
    (await screen.findByRole('button', { name: 'Next version' })).focus();
    rerender(shown(at(2)));
    await screen.findByTestId('viewer-html-2');
    expect(document.activeElement).toBe(viewRoot());
    fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Tab', shiftKey: true });
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Comment' }));
    (viewRoot() as HTMLElement).focus();
    fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Tab' });
    expect(document.activeElement).toBe(screen.getByTestId('viewer-html-2'));
  });

  it('a follow while focus sits outside the drawer leaves it there', async () => {
    const { rerender } = render(shown(at(1)));
    await screen.findByTestId('viewer-html-1');
    screen.getByRole('textbox', { name: 'composer' }).focus();
    rerender(shown(at(2)));
    await screen.findByTestId('viewer-html-2');
    expect(document.activeElement).toBe(screen.getByRole('textbox', { name: 'composer' }));
  });

  it('Escape after a step still closes the drawer', async () => {
    const onClose = vi.fn();
    const view = (tenant: SidePanelTenant) => (
      <QueryClientProvider client={steps}>
        <SidePanelDrawer
          open
          tenant={tenant}
          conversationId="conv-1"
          onClose={onClose}
          onOpenBoard={vi.fn()}
          onShowList={vi.fn()}
        />
      </QueryClientProvider>
    );
    const { rerender } = render(view(at(0)));
    (await screen.findByRole('button', { name: 'Next version' })).focus();
    rerender(view(at(1)));
    await screen.findByTestId('viewer-html-1');
    fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Escape' });
    expect(onClose).toHaveBeenCalledWith('explicit');
  });
});

describe('the drawer moves focus with a new tenant', () => {
  const client = seededClient(1);
  function shown(tenant: SidePanelTenant) {
    return (
      <QueryClientProvider client={client}>
        <input aria-label="composer" />
        <SidePanelDrawer
          open
          tenant={tenant}
          conversationId="conv-1"
          onClose={vi.fn()}
          onOpenBoard={vi.fn()}
          onShowList={vi.fn()}
        />
      </QueryClientProvider>
    );
  }
  const LIST: SidePanelTenant = { kind: 'list' };

  it('from the list to an artifact and back, focus lands on the first control of each', async () => {
    const { rerender } = render(shown(LIST));
    (await screen.findByTestId('artifact-row')).focus();
    rerender(shown(artifactFrom('list', 'html-0')));
    const viewerClose = await screen.findByTestId('viewer-html-0');
    await waitFor(() => {
      expect(document.activeElement).toBe(viewerClose);
    });

    rerender(shown(LIST));
    const dialog = await screen.findByRole('dialog', { name: 'Artifacts' });
    await waitFor(() => {
      expect(document.activeElement).toBe(
        within(dialog).getByRole('button', { name: 'Close panel' }),
      );
    });
  });

  it('leaves focus that sits outside the drawer', async () => {
    const { rerender } = render(shown(LIST));
    await screen.findByTestId('artifact-row');
    const composer = screen.getByRole('textbox', { name: 'composer' });
    composer.focus();
    rerender(shown(artifactFrom('list', 'html-0')));
    await screen.findByTestId('viewer-html-0');
    expect(document.activeElement).toBe(composer);
  });
});
