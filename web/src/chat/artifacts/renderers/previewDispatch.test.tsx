import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen, waitFor } from '@testing-library/react';
import { Suspense } from 'react';
import '../../../i18n/i18n'; // side-effect: initialise i18next so preview t() keys resolve
import { PreviewByKind } from './previewDispatch';
import { PHONE_QUERY } from '@/shell/mediaQueries';
import { switchableMatchMedia } from '@/test/mediaQuery';

// PreviewByKind is the preview modal's dispatch. A clip and a recording sit centred in the
// space under the header, the clip at its own width rather than a chat card's; the same
// renderers inside a chat message keep their card layout, which is why the stage lives here.

function renderKind(kind: 'video' | 'audio', mimeType: string) {
  return render(
    <Suspense fallback={null}>
      <PreviewByKind
        kind={kind}
        asset={{ assetId: 'clip/1', mimeType, fileName: 'clip' }}
        downloadFallback={null}
      />
    </Suspense>,
  );
}

describe('PreviewByKind', () => {
  it('centres a clip in the preview at its own width', async () => {
    const { container } = renderKind('video', 'video/mp4');
    await waitFor(() => {
      expect(container.querySelector('[data-slot="video-player"]')).not.toBeNull();
    });
    const stage = container.querySelector('[data-slot="media-stage"]');
    const player = container.querySelector('[data-slot="video-player"]');
    expect(stage?.classList.contains('justify-center')).toBe(true);
    expect(stage?.classList.contains('items-center')).toBe(true);
    expect(stage?.contains(player)).toBe(true);
    expect(player?.classList.contains('w-fit')).toBe(true);
  });

  it('centres a recording in the preview', async () => {
    const { container } = renderKind('audio', 'audio/mpeg');
    await waitFor(() => {
      expect(container.querySelector('[data-slot="audio-player"]')).not.toBeNull();
    });
    const stage = container.querySelector('[data-slot="media-stage"]');
    expect(stage?.classList.contains('justify-center')).toBe(true);
    expect(stage?.contains(container.querySelector('[data-slot="audio-player"]'))).toBe(true);
  });
});

// The Craft apps are drawn for a desk (operator, 2026-12-24): on a phone their files are downloaded.
describe('PreviewByKind on a phone', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  const office = [
    ['pdf', 'offer.pdf'],
    ['docx', 'memo.docx'],
    ['xlsx', 'book.xlsx'],
    ['pptx', 'deck.pptx'],
  ] as const;

  function renderOffice(kind: (typeof office)[number][0], fileName: string) {
    return render(
      <Suspense fallback={null}>
        <PreviewByKind
          kind={kind}
          asset={{ assetId: 'file-1', mimeType: '', fileName }}
          downloadFallback={null}
        />
      </Suspense>,
    );
  }

  it.each(office)('offers a %s for download and starts no app', (kind, fileName) => {
    vi.stubGlobal('matchMedia', switchableMatchMedia(true, PHONE_QUERY).matchMedia);
    const { container } = renderOffice(kind, fileName);
    const link = screen.getByRole('link', { name: 'Download file' });
    expect(link.getAttribute('download')).toBe(fileName);
    expect(link.getAttribute('href')).toContain('file-1');
    expect(screen.getByText(fileName)).toBeTruthy();
    expect(container.querySelector('iframe')).toBeNull();
  });

  it('keeps an open app, and what was typed in it, when the window narrows', async () => {
    const media = switchableMatchMedia(false, PHONE_QUERY);
    vi.stubGlobal('matchMedia', media.matchMedia);
    vi.stubGlobal(
      'fetch',
      vi.fn(() => new Promise<Response>(() => undefined)),
    );
    const { container } = renderOffice('xlsx', 'book.xlsx');
    await waitFor(() => {
      expect(container.querySelector('iframe')).not.toBeNull();
    });
    const frame = container.querySelector('iframe');
    act(() => {
      media.set(true);
    });
    expect(container.querySelector('iframe')).toBe(frame);
  });
});
