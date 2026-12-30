import { useSearchParams } from 'react-router';
import type { PassageMatch } from './documentsApi';
import { termSegments, termSnippet } from '@/lib/searchHighlight';

/** Where the search matched a document's text: its best passage cut around the first query word,
 * every query word marked. Composed of elements, never of HTML text. */
export function DocumentMatch({ match }: { readonly match?: PassageMatch | undefined }) {
  return match === undefined ? null : <MatchSnippet match={match} />;
}

function MatchSnippet({ match }: { readonly match: PassageMatch }) {
  const [params] = useSearchParams();
  const query = params.get('q') ?? '';
  if (query.trim() === '') return null;
  return (
    <span className="mt-0.5 line-clamp-2 text-xs font-normal break-normal whitespace-normal text-text-muted">
      {termSegments(termSnippet(match.text, query), query).map((segment, i) =>
        segment.match ? (
          <mark key={i} className="rounded-sm bg-warning/30 px-0.5 text-text">
            {segment.text}
          </mark>
        ) : (
          segment.text
        ),
      )}
    </span>
  );
}
