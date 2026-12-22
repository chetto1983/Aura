import { describe, expect, it } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import i18n from '../../../i18n/i18n';
import { WebResultDisplay } from '../WebResultDisplay';
import type { DisplayPayload, DisplaySource, WebItem } from '../types';

// WebResultDisplay: a search step's results, five and then the rest on request. Thumbnails go
// through the SSRF-safe image-proxy, NEVER a raw external <img> (T-26-15).

function item(over: Partial<WebItem> = {}): WebItem {
  return {
    title: 'Forecast for Rome',
    url: 'https://weather.example.com/rome',
    snippet: 'Sunny, high of 24C.',
    domain: 'weather.example.com',
    published_at: '2026-12-16T09:44:00Z',
    thumbnail: 'https://cdn.example.com/rome.jpg',
    ref_id: 'src-rome',
    ...over,
  };
}

function payload(items: WebItem[], sources?: DisplaySource[]): DisplayPayload {
  return {
    type: 'web_result',
    tool_call_id: 'call-web',
    web_results: items,
    ...(sources !== undefined ? { sources } : {}),
  };
}

const results = (count: number) =>
  Array.from({ length: count }, (_, i) =>
    item({ title: `Result ${String(i + 1)}`, url: `https://e.test/${String(i + 1)}` }),
  );

describe('WebResultDisplay (DISP-02 / D-09)', () => {
  it('shows five results, then the rest on request', () => {
    render(<WebResultDisplay payload={payload(results(7))} />);
    expect(screen.getAllByRole('link')).toHaveLength(5);

    const more = screen.getByRole('button', { name: 'Show 2 more' });
    expect(more.getAttribute('aria-expanded')).toBe('false');
    fireEvent.click(more);
    expect(screen.getAllByRole('link')).toHaveLength(7);

    fireEvent.click(screen.getByRole('button', { name: 'Show fewer' }));
    expect(screen.getAllByRole('link')).toHaveLength(5);
  });

  it('has no button when every result is shown', () => {
    render(<WebResultDisplay payload={payload(results(5))} />);
    expect(screen.getAllByRole('link')).toHaveLength(5);
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('shows the whole title, the site, up to four lines of excerpt and the number as text', () => {
    const source: DisplaySource = { ref_id: 'src-rome', index: 7 };
    render(<WebResultDisplay payload={payload([item()], [source])} />);
    const title = screen.getByText('Forecast for Rome');
    expect(title.className).not.toContain('truncate');
    expect(title.className).toContain('[overflow-wrap:anywhere]');
    expect(screen.getByText('weather.example.com')).toBeTruthy();
    expect(screen.getByText('Sunny, high of 24C.').className).toContain('line-clamp-4');
    expect(screen.getByText('[7]')).toBeTruthy();
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('writes the date in the cockpit language, and leaves out one it cannot read', async () => {
    await act(() => i18n.changeLanguage('it'));
    try {
      render(
        <WebResultDisplay
          payload={payload([item(), item({ title: 'Other', published_at: 'last week' })])}
        />,
      );
      expect(screen.getByText('16 dic 2026')).toBeTruthy();
      expect(screen.queryByText(/last week|Invalid/)).toBeNull();
    } finally {
      await act(() => i18n.changeLanguage('en'));
    }
  });

  it('shows a result whose address is not a web page without a link', () => {
    render(<WebResultDisplay payload={payload([item({ url: 'javascript:alert(1)' })])} />);
    expect(screen.getByText('Forecast for Rome')).toBeTruthy();
    expect(screen.queryByRole('link')).toBeNull();
  });

  it('routes the thumbnail through /api/image-proxy with referrerpolicy + lazy (T-26-15)', () => {
    const { container } = render(<WebResultDisplay payload={payload([item()])} />);
    const img = container.querySelector('img');
    expect(img).not.toBeNull();
    const src = img?.getAttribute('src') ?? '';
    expect(src.startsWith('/api/image-proxy?url=')).toBe(true);
    expect(src).toContain(encodeURIComponent('https://cdn.example.com/rome.jpg'));
    expect(img?.getAttribute('referrerpolicy')).toBe('no-referrer');
    expect(img?.getAttribute('loading')).toBe('lazy');
    expect(img?.getAttribute('alt')).toBe('Forecast for Rome');
  });

  it('NEVER emits a raw external <img src="http…"> to an arbitrary host (T-26-15)', () => {
    const { container } = render(
      <WebResultDisplay
        payload={payload([item(), item({ thumbnail: 'https://evil.test/x.png' })])}
      />,
    );
    const imgs = [...container.querySelectorAll('img')];
    expect(imgs.length).toBeGreaterThan(0);
    for (const img of imgs) {
      const src = img.getAttribute('src') ?? '';
      // Every external image goes through the proxy — no direct http(s) host src.
      expect(src.startsWith('http://')).toBe(false);
      expect(src.startsWith('https://')).toBe(false);
      expect(src.startsWith('/api/image-proxy?url=')).toBe(true);
    }
  });

  it('drops a broken image and keeps the site and the title', () => {
    const { container } = render(<WebResultDisplay payload={payload([item()])} />);
    const img = container.querySelector('img');
    expect(img).not.toBeNull();
    if (img === null) throw new Error('expected an img');
    fireEvent.error(img);
    expect(container.querySelector('img')).toBeNull();
    expect(screen.getByText('weather.example.com')).toBeTruthy();
    expect(screen.getByText('Forecast for Rome')).toBeTruthy();
  });

  it('shows the empty state when there are no results', () => {
    render(<WebResultDisplay payload={payload([])} />);
    expect(screen.getByText('No results')).toBeTruthy();
    expect(screen.getByText('This search returned no web results.')).toBeTruthy();
  });

  it('links the title to the source url in a new tab', () => {
    render(<WebResultDisplay payload={payload([item()])} />);
    const link = screen.getByRole('link', { name: 'Open Forecast for Rome in a new tab' });
    expect(link.getAttribute('href')).toBe('https://weather.example.com/rome');
    expect(link.getAttribute('target')).toBe('_blank');
    expect(link.getAttribute('rel')).toContain('noreferrer');
  });

  it('renders without a thumbnail when none is provided (no img element)', () => {
    const noThumb: WebItem = {
      title: 'No image result',
      url: 'https://example.com/x',
      snippet: 'A result with no thumbnail.',
      domain: 'example.com',
    };
    const { container } = render(<WebResultDisplay payload={payload([noThumb])} />);
    expect(container.querySelector('img')).toBeNull();
    expect(screen.getByText('No image result')).toBeTruthy();
  });
});
