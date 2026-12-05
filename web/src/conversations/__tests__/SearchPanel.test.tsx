import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import '../../i18n/i18n';
import { SearchPanel, SearchSnippet } from '../SearchPanel';
import { highlightSegments, searchSnippet } from '@/lib/searchHighlight';

describe('highlightSegments', () => {
  it('splits the snippet around the match (case-insensitive) into safe segments', () => {
    const segs = highlightSegments('The Meteo report', 'meteo');
    expect(segs).toEqual([
      { text: 'The ', match: false },
      { text: 'Meteo', match: true },
      { text: ' report', match: false },
    ]);
  });
  it('returns the whole content as one segment for an empty query', () => {
    expect(highlightSegments('hello', '')).toEqual([{ text: 'hello', match: false }]);
  });
  it('returns the whole content unmatched when the query is absent', () => {
    expect(highlightSegments('hello world', 'zzz')).toEqual([
      { text: 'hello world', match: false },
    ]);
  });
  it('handles a match at the very start (no leading segment)', () => {
    expect(highlightSegments('meteo today', 'meteo')).toEqual([
      { text: 'meteo', match: true },
      { text: ' today', match: false },
    ]);
  });
  it('handles back-to-back matches (no gap segment between)', () => {
    expect(highlightSegments('aa', 'a')).toEqual([
      { text: 'a', match: true },
      { text: 'a', match: true },
    ]);
  });
  it('handles a trailing match (no trailing unmatched segment)', () => {
    expect(highlightSegments('say meteo', 'meteo')).toEqual([
      { text: 'say ', match: false },
      { text: 'meteo', match: true },
    ]);
  });
});

// The message measured on 2026-10-04 (prd.md §7): the word sits 70 characters in.
const LONG_MESSAGE =
  'Ciao Aura, ti scrivo per organizzare la settimana prossima: lunedì devo mandare la fattura a ' +
  "Bianchi per il lavoro di ristrutturazione del bagno, martedì c'è la riunione con il " +
  'commercialista per la dichiarazione dei redditi.';

describe('searchSnippet', () => {
  it('starts a few words before a word deep in a long message, at a word boundary', () => {
    const snippet = searchSnippet(LONG_MESSAGE, 'commercialista');
    expect(snippet.startsWith('…')).toBe(true);
    expect(snippet.indexOf('commercialista')).toBeLessThanOrEqual(21);
    expect(LONG_MESSAGE).toContain(` ${snippet.slice(1, 12)}`);
    expect(snippet).not.toContain('Ciao Aura');
  });
  it('keeps the start, without a leading ellipsis, when the word is near it', () => {
    const snippet = searchSnippet(LONG_MESSAGE, 'scrivo');
    expect(snippet.startsWith('Ciao Aura, ti scrivo')).toBe(true);
    expect(snippet.endsWith('…')).toBe(true);
  });
  it('shows the start when only a fuzzy match found the message', () => {
    expect(searchSnippet(LONG_MESSAGE, 'fatura')).toBe(`${LONG_MESSAGE.slice(0, 120)}…`);
  });
  it('flattens whitespace and matches without regard to case or surrounding spaces', () => {
    expect(searchSnippet('\n one\n\n  Two   three ', ' TWO ')).toBe('one Two three');
    expect(searchSnippet(LONG_MESSAGE, '  commercialista ').startsWith('…')).toBe(true);
  });
  it('never starts after the match when the word before it has no space to cut at', () => {
    const text = `aaaa ${'b'.repeat(30)}needle and more`;
    expect(searchSnippet(text, 'needle')).toBe(`…${'b'.repeat(20)}needle and more`);
  });
  it('never cuts a surrogate pair in half', () => {
    const emoji = '😀';
    // With no space to cut at, the window starts on the first emoji's second half and ends
    // on the second emoji's.
    const text = `${emoji}${'a'.repeat(19)}needle${'b'.repeat(93)}${emoji}tail`;
    expect(searchSnippet(text, 'needle')).toBe(`…${'a'.repeat(19)}needle${'b'.repeat(93)}…`);
  });
});

describe('SearchPanel (CHAT-02 / D-08)', () => {
  it('is a labelled search input that reports each change to its owner', () => {
    const onQueryChange = vi.fn();
    render(<SearchPanel query="met" onQueryChange={onQueryChange} />);
    const search = screen.getByRole('searchbox', { name: 'Search conversations' });
    expect(search.getAttribute('data-slot')).toBe('input');
    expect((search as HTMLInputElement).value).toBe('met');
    fireEvent.change(search, { target: { value: 'meteo' } });
    expect(onQueryChange).toHaveBeenCalledWith('meteo');
  });
});

describe('SearchSnippet', () => {
  it('shows the matched word of a long message in a <mark>, not just its start', () => {
    const { container } = render(<SearchSnippet content={LONG_MESSAGE} query="commercialista" />);
    // Safe element composition: the match is a <mark> element, never raw HTML.
    expect(container.querySelector('mark')?.textContent).toBe('commercialista');
    expect(container.textContent).not.toContain('Ciao Aura');
  });
});
