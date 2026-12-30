import { describe, expect, it } from 'vitest';
import { documentsEn, documentsIt } from '../i18n/resources.documents';

/** Words of the old page and of the machine that a person must not read in either language. */
const BANNED =
  /contropart|counterpart|indicizz|indexing|suggeriment|suggestion|inbox|da rivedere|to review/i;
/** Italian calls a tag "etichetta". */
const BANNED_IT = /\btag\b/i;

function leaves(node: unknown, path: string): readonly (readonly [string, string])[] {
  if (typeof node === 'string') return [[path, node]];
  return Object.entries(node as Record<string, unknown>).flatMap(([key, value]) =>
    leaves(value, path === '' ? key : `${path}.${key}`),
  );
}

const sources = Object.values(
  import.meta.glob<string>(['../**/*.{ts,tsx}', '!../i18n/**', '!../**/*.test.{ts,tsx}'], {
    query: '?raw',
    import: 'default',
    eager: true,
  }),
).join('\n');

/** The keys the code puts together: `documents.detail.${way}Title` gives its start and its end. */
const composed = [...sources.matchAll(/(documents(?:\.\w+)*\.)\$\{[^}]*\}(\w*)/g)].map(
  ([, start = '', end = '']) => ({ start, end }),
);

/**
 * A key is used when the code names it whole, or names what differs in a key it puts together.
 * `documents.` alone composes only the two views' titles.
 */
function used(key: string): boolean {
  const whole = key.replace(/_(one|other|feminine)$/, '');
  if (new RegExp(`${whole.replaceAll('.', '\\.')}(?![\\w.])`).test(sources)) return true;
  const last = whole.slice(whole.lastIndexOf('.') + 1);
  return composed.some(
    ({ start, end }) =>
      start !== 'documents.' &&
      whole.startsWith(start) &&
      last.endsWith(end) &&
      new RegExp(`\\b${last.slice(0, last.length - end.length)}\\b`).test(sources),
  );
}

describe('the words of the Documents area', () => {
  it.each([
    ['en', documentsEn],
    ['it', documentsIt],
  ] as const)('says nothing of the old page or of the machine in %s', (language, words) => {
    const said = leaves(words, '').filter(
      ([, value]) => BANNED.test(value) || (language === 'it' && BANNED_IT.test(value)),
    );
    expect(said).toEqual([]);
  });

  it('has no sentence that nothing shows', () => {
    const unused = leaves(documentsEn, '')
      .map(([key]) => key)
      .filter((key) => !used(key));
    expect(unused).toEqual([]);
  });
});
