import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { createMemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import '../../i18n/i18n';
import type { Asset } from '../../chat/attachments/types';
import { PreviewModal } from '../../chat/artifacts/PreviewModal';
import { ImageZoom } from '../../components/image';
import { ConfirmDialog } from '../../components/ui/confirm-dialog';
import { Dialog, DialogContent, DialogTitle } from '../../components/ui/dialog';
import { Drawer } from '../Drawer';
import { closeRequest, liveWatchers, stubCloseWatcher } from './closeWatcherStub';

vi.mock('../../chat/artifacts/renderers/ImagePreview', () => ({
  default: () => <div data-testid="r-image" />,
}));
// The Craft app reports an edit to its host, as the real frame does.
vi.mock('../../chat/artifacts/renderers/CraftFrame', async () => {
  const { useContext } = await import('react');
  const { PreviewCloseGuardContext } =
    await import('../../chat/artifacts/renderers/previewCloseGuardContext');
  return {
    default: function CraftApp() {
      const guard = useContext(PreviewCloseGuardContext);
      return (
        <button type="button" onClick={() => guard?.setUnsaved(true)}>
          edit
        </button>
      );
    },
  };
});

beforeEach(() => {
  stubCloseWatcher();
});

afterEach(() => {
  vi.unstubAllGlobals();
});

function back() {
  act(() => {
    closeRequest();
  });
}

function asset(file_name: string, mime_type: string): Asset {
  return {
    id: 'a1',
    status: 'accepted',
    modality: 'document',
    file_name,
    mime_type,
    declared_size_bytes: 0,
    size_bytes: 0,
  };
}

/** The side panel on a phone: its list opens a preview over the drawer. */
function PanelWithPreview({
  file,
  onDrawer,
}: {
  readonly file: Asset;
  readonly onDrawer: () => void;
}) {
  const [active, setActive] = useState<Asset>();
  return (
    <Drawer open side="right" title="Artifacts" onClose={onDrawer}>
      <button
        type="button"
        onClick={() => {
          setActive(file);
        }}
      >
        {file.file_name}
      </button>
      <PreviewModal
        active={active}
        onClose={() => {
          setActive(undefined);
        }}
      />
    </Drawer>
  );
}

function preview(name: string) {
  return screen.queryByRole('dialog', { name });
}

describe('a preview over the drawer', () => {
  it('one Back closes the preview and leaves the drawer', async () => {
    const onDrawer = vi.fn();
    render(<PanelWithPreview file={asset('photo.png', 'image/png')} onDrawer={onDrawer} />);
    fireEvent.click(screen.getByRole('button', { name: 'photo.png' }));
    await screen.findByTestId('r-image');
    back();
    expect(preview('photo.png')).toBeNull();
    expect(onDrawer).not.toHaveBeenCalled();
    expect(liveWatchers()).toHaveLength(1);
  });

  it('holds the first Back over unsaved edits, and closes on the second', async () => {
    const onDrawer = vi.fn();
    const panel = (
      <PanelWithPreview file={asset('report.pdf', 'application/pdf')} onDrawer={onDrawer} />
    );
    render(<RouterProvider router={createMemoryRouter([{ path: '*', element: panel }])} />);
    fireEvent.click(screen.getByRole('button', { name: 'report.pdf' }));
    fireEvent.click(await screen.findByRole('button', { name: 'edit' }));
    back();
    expect(preview('report.pdf')).toBeTruthy();
    expect(onDrawer).not.toHaveBeenCalled();
    back();
    expect(preview('report.pdf')).toBeNull();
    expect(onDrawer).not.toHaveBeenCalled();
  });
});

describe('the shared Dialog', () => {
  it('a question is one layer: one watcher', () => {
    render(
      <ConfirmDialog
        open
        onOpenChange={vi.fn()}
        title="Delete?"
        cancelLabel="Keep"
        confirmLabel="Delete"
        onConfirm={vi.fn()}
      />,
    );
    expect(liveWatchers()).toHaveLength(1);
  });

  it('a dialog nothing can close takes no watcher', () => {
    render(
      <Dialog open>
        <DialogContent aria-describedby={undefined}>
          <DialogTitle>Updating</DialogTitle>
        </DialogContent>
      </Dialog>,
    );
    expect(screen.getByRole('dialog', { name: 'Updating' })).toBeTruthy();
    expect(liveWatchers()).toHaveLength(0);
  });

  it('Back closes a zoomed image', () => {
    render(
      <ImageZoom src="blob:x" alt="A chart" labels={{ open: 'Zoom', close: 'Close' }}>
        thumbnail
      </ImageZoom>,
    );
    expect(liveWatchers()).toHaveLength(0);
    fireEvent.click(screen.getByRole('button', { name: 'Zoom' }));
    expect(screen.getByRole('dialog', { name: 'A chart' })).toBeTruthy();
    back();
    expect(screen.queryByRole('dialog')).toBeNull();
  });
});
