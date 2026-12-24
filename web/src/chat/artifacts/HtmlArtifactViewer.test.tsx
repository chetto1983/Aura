import { createRef } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import '../../i18n/i18n';
import HtmlArtifactViewer from './HtmlArtifactViewer';
import { ArtifactCopyButton } from './ArtifactCopyButton';
import { AssetSourceContext } from './renderers/assetSourceContext';

vi.mock('../displays/shiki', () => ({
  highlightCode: () => Promise.resolve(null),
  canHighlight: () => true,
}));

const artifact = { assetId: 'html-1', fileName: 'weather.html', mimeType: 'text/html' };
const source = '<html><script>parent.secret = true</script><h1>Weather</h1></html>';
function sourceFetch() {
  const fetcher = vi.fn(() => Promise.resolve(new Response(source)));
  vi.stubGlobal('fetch', fetcher);
  return fetcher;
}

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('HTML artifact workflow', () => {
  it('shows the sealed preview inline and keeps its frame when switching to escaped source', async () => {
    sourceFetch();
    const { container } = render(<HtmlArtifactViewer {...artifact} />);
    const frame = container.querySelector('iframe');
    if (!frame) throw new Error('Preview iframe missing');
    expect(frame.getAttribute('sandbox')).toBe('allow-scripts');
    expect(frame.getAttribute('src')).toBe('/api/assets/html-1/render');
    expect(frame.hasAttribute('srcdoc')).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: 'Show code' }));
    await screen.findByText(source);
    expect(container.querySelector('script')).toBeNull();
    expect(container.querySelector('iframe')).toBe(frame);
    fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
    expect(screen.queryByText(source)).toBeNull();
    expect(container.querySelector('iframe')).toBe(frame);
  });

  it('shows source beside the preview in the expanded workspace without restarting the frame', async () => {
    // jsdom gives every panel offsetLeft=0. The library orders registered panels by
    // that offset; prepending source would otherwise leave preview first internally.
    vi.spyOn(HTMLElement.prototype, 'offsetLeft', 'get').mockImplementation(function (
      this: HTMLElement,
    ) {
      return Array.from(this.parentElement?.children ?? []).indexOf(this) * 100;
    });
    sourceFetch();
    const { container } = render(<HtmlArtifactViewer {...artifact} expanded />);
    const frame = container.querySelector('iframe');
    if (!frame) throw new Error('Preview iframe missing');
    fireEvent.click(screen.getByRole('button', { name: 'Show code' }));
    await screen.findByText(source);
    expect(container.querySelector('iframe')).toBe(frame);
    expect(screen.getByRole('separator', { name: 'Resize code and preview' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Hide code' }));
    expect(screen.queryByText(source)).toBeNull();
    expect(container.querySelector('iframe')).toBe(frame);
  });

  it('asks for the pin picker only in the expanded frame it is told to, and renders the footer', () => {
    const frameRef = createRef<HTMLIFrameElement>();
    const { container, rerender } = render(
      <HtmlArtifactViewer
        {...artifact}
        expanded
        annotate
        frameRef={frameRef}
        footer={<p>pins</p>}
      />,
    );
    const frame = container.querySelector('iframe');
    expect(frame?.getAttribute('src')).toBe('/api/assets/html-1/render?annotate=1');
    expect(frameRef.current).toBe(frame);
    expect(screen.getByText('pins')).toBeTruthy();

    rerender(<HtmlArtifactViewer {...artifact} annotate frameRef={frameRef} />);
    expect(container.querySelector('iframe')?.getAttribute('src')).toBe(
      '/api/assets/html-1/render',
    );
  });

  it('copies original bytes through the active asset source, with truthful failure and retry', async () => {
    const fetcher = sourceFetch();
    const writeText = vi
      .fn()
      .mockRejectedValueOnce(new Error('Denied'))
      .mockResolvedValue(undefined);
    vi.stubGlobal('navigator', { clipboard: { writeText } });
    render(
      <AssetSourceContext.Provider
        value={{
          assetUrl: () => '/share/token/file',
          streamUrl: () => '/share/token/file/stream',
          renderUrl: () => '',
          credentials: 'omit',
        }}
      >
        <ArtifactCopyButton assetId="html-1" />
      </AssetSourceContext.Provider>,
    );
    fireEvent.click(screen.getByRole('button', { name: 'Copy code' }));
    await screen.findByRole('alert');
    fireEvent.click(screen.getByRole('button', { name: 'Copy code' }));
    await screen.findByRole('button', { name: 'Copied' });
    expect(writeText).toHaveBeenLastCalledWith(source);
    expect(fetcher).toHaveBeenCalledWith('/share/token/file', { credentials: 'omit' });
    expect(screen.queryByRole('alert')).toBeNull();
  });
});
