import { describe, expect, it } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import '../../../i18n/i18n'; // side-effect: initialise i18next so t() resolves keys
import { CitationBubble } from '../CitationBubble';
import type { DisplaySource } from '../types';

const URL = 'https://example.com/weather';

function source(over: Partial<DisplaySource> = {}): DisplaySource {
  return {
    ref_id: 'src-1',
    index: 1,
    type: 'web_result',
    title: 'Weather forecast',
    snippet: 'Sunny with a high of 24C.',
    url: URL,
    cited: false,
    ...over,
  };
}

const chip = () => screen.getByRole('button', { name: /^Source 1/ });

describe('CitationBubble', () => {
  it('a press opens the card and moves to the link that opens the page', async () => {
    render(<CitationBubble number={1} source={source()} />);
    expect(chip().textContent).toBe('1');
    fireEvent.click(chip());

    const link = await screen.findByRole('link', { name: 'Weather forecast' });
    expect(link.getAttribute('href')).toBe(URL);
    expect(link.getAttribute('target')).toBe('_blank');
    expect(link.getAttribute('rel')).toBe('noreferrer');
    await waitFor(() => {
      expect(document.activeElement).toBe(link);
    });
    expect(screen.getByText('Sunny with a high of 24C.')).toBeTruthy();
    expect(screen.queryByText(/^(Cited|Consulted)$/)).toBeNull();
  });

  it('Escape closes the card and gives focus back to the number', async () => {
    render(<CitationBubble number={1} source={source()} />);
    fireEvent.click(chip());
    fireEvent.keyDown(await screen.findByRole('link'), { key: 'Escape' });
    await waitFor(() => {
      expect(screen.queryByRole('link')).toBeNull();
    });
    expect(document.activeElement).toBe(chip());
  });

  it('a mouse opens the card without taking focus, and leaving closes it', async () => {
    render(<CitationBubble number={1} source={source()} />);
    fireEvent.pointerEnter(chip(), { pointerType: 'mouse' });
    expect(await screen.findByRole('link')).toBeTruthy();
    expect(document.activeElement).toBe(document.body);

    fireEvent.pointerLeave(chip(), { pointerType: 'mouse' });
    await waitFor(() => {
      expect(screen.queryByRole('link')).toBeNull();
    });
    expect(document.activeElement).toBe(document.body);
  });

  it('a press on a card the mouse opened keeps it open', async () => {
    render(<CitationBubble number={1} source={source()} />);
    fireEvent.pointerEnter(chip(), { pointerType: 'mouse' });
    const link = await screen.findByRole('link');
    fireEvent.click(chip());
    expect(document.activeElement).toBe(link);

    fireEvent.pointerLeave(chip(), { pointerType: 'mouse' });
    await new Promise((resolve) => setTimeout(resolve, 200));
    expect(screen.getByRole('link')).toBe(link);
  });

  it('says when Aura could not open the page', async () => {
    render(<CitationBubble number={1} source={source({ unread: 'http_error status 403' })} />);
    fireEvent.click(chip());
    expect(await screen.findByText('Aura could not open this page')).toBeTruthy();
    expect(screen.queryByText(/403/)).toBeNull();
  });

  it.each([['javascript:alert(1)'], [''], [undefined]])(
    'shows the card without a link for the address %s',
    async (url) => {
      const { url: _dropped, ...rest } = source();
      render(<CitationBubble number={1} source={url === undefined ? rest : { ...rest, url }} />);
      fireEvent.click(chip());
      expect(await screen.findByText('Weather forecast')).toBeTruthy();
      expect(screen.queryByRole('link')).toBeNull();
    },
  );

  it('names a source that has no title', () => {
    render(<CitationBubble number={1} source={{ ref_id: 'src-x', index: 1, cited: false }} />);
    expect(screen.getByRole('button', { name: 'Source 1: Untitled source' })).toBeTruthy();
  });
});
