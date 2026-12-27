import { useId, type Ref } from 'react';
import { Search, SearchX } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { highlightSegments, searchSnippet } from '@/lib/searchHighlight';
import { SkeletonBlock } from '@/components/skeleton';
import {
  Empty,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from '@/components/ui/empty';
import { Input } from '@/components/ui/input';

// The CHAT-02 / D-08 search over GET /api/conversations/search. ConversationSidebar owns
// the query: while it is non-empty the sidebar lists only the conversations with a hit,
// as ordinary rows, each carrying its SearchSnippet (spec 2026-12-04, so a conversation
// found by search can be renamed, archived and deleted like any other).
//
// Snippets render as React text nodes (auto-escaped); the highlighted match is composed
// from safe <mark> element wrapping, never raw HTML (T-25-15).

export interface SearchPanelProps {
  readonly query: string;
  readonly onQueryChange: (query: string) => void;
  readonly inputRef?: Ref<HTMLInputElement>;
}

// The input id comes from useId: the desktop sidebar and a drawer can both mount a
// SearchPanel, and a fixed id would appear twice.
export function SearchPanel({ query, onQueryChange, inputRef }: SearchPanelProps) {
  const { t } = useTranslation();
  const inputId = useId();
  return (
    <div className="relative">
      <label htmlFor={inputId} className="sr-only">
        {t('conversations.search.label')}
      </label>
      <Search
        data-icon
        aria-hidden="true"
        className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-text-faint"
      />
      <Input
        id={inputId}
        type="search"
        ref={inputRef}
        value={query}
        onChange={(event) => {
          onQueryChange(event.target.value);
        }}
        placeholder={t('conversations.search.placeholder')}
        className="h-[44px] bg-surface-2 pl-9 text-sm"
      />
    </div>
  );
}

/** The part of a hit worth showing, with each occurrence of the query in a <mark>. */
export function SearchSnippet({
  content,
  query,
}: {
  readonly content: string;
  readonly query: string;
}) {
  return highlightSegments(searchSnippet(content, query), query).map((seg, i) =>
    seg.match ? (
      <mark key={i} className="bg-transparent font-medium text-text underline decoration-accent">
        {seg.text}
      </mark>
    ) : (
      <span key={i}>{seg.text}</span>
    ),
  );
}

export function SearchPending() {
  const { t } = useTranslation();
  return (
    <div
      role="status"
      aria-label={t('conversations.search.searching')}
      className="flex flex-col gap-2"
    >
      <SkeletonBlock height="3.5rem" radius="md" />
      <SkeletonBlock height="3.5rem" radius="md" />
    </div>
  );
}

export function SearchNoMatches({ query }: { readonly query: string }) {
  const { t } = useTranslation();
  return (
    <Empty className="flex-none border border-dashed border-border bg-surface-2/40 py-6">
      <EmptyHeader>
        <EmptyMedia variant="icon">
          <SearchX data-icon aria-hidden="true" className="size-5" />
        </EmptyMedia>
        <EmptyTitle className="text-sm">{t('conversations.search.empty.heading')}</EmptyTitle>
        <EmptyDescription className="text-[0.8125rem]">
          {t('conversations.search.empty.body', { query })}
        </EmptyDescription>
      </EmptyHeader>
    </Empty>
  );
}
