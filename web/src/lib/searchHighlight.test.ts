import { describe, expect, it } from 'vitest';
import { termSegments, termSnippet } from './searchHighlight';

const marked = (content: string, query: string) =>
  termSegments(content, query)
    .filter((segment) => segment.match)
    .map((segment) => segment.text);

describe('termSegments', () => {
  it('marks every query word wherever it occurs, case folded', () => {
    expect(
      marked('La Penale giornaliera: ogni penale ha un massimale.', 'penale giornaliera'),
    ).toEqual(['Penale', 'giornaliera', 'penale']);
  });

  it('keeps accents as the StandardAnalyzer does: résumé is not resume', () => {
    expect(marked('Il résumé e il resume del candidato', 'resume')).toEqual(['resume']);
  });

  it('leaves a URL holding the word as one text node', () => {
    const segments = termSegments('Vedi www.penale.it per la penale', 'penale');
    expect(segments).toEqual([
      { text: 'Vedi www.penale.it per la ', match: false },
      { text: 'penale', match: true },
    ]);
  });

  it("marks only whole words: dell'aria and 0.3 are one word each", () => {
    expect(marked("la pressione dell'aria è 0.3 bar, l'aria", 'aria 3')).toEqual([]);
  });

  it('returns the content whole when nothing matches', () => {
    expect(termSegments('nessuna', 'penale')).toEqual([{ text: 'nessuna', match: false }]);
  });
});

describe('termSnippet', () => {
  it('starts a few words before the first query word', () => {
    const passage = `${'parola '.repeat(60)}Art. 4 Penali: si applica una penale giornaliera dello 0.3%.`;
    const snippet = termSnippet(passage, 'penale giornaliera');
    expect(snippet.startsWith('…')).toBe(true);
    expect(snippet).toContain('penale giornaliera');
    expect(snippet.indexOf('penale')).toBeLessThan(30);
  });
});
