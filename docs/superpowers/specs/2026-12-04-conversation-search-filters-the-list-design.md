# Conversation search filters the sidebar list — design (small change)

**Status:** approved by the operator on 2026-12-04 ("sì, falla adesso").

## Why

On 2026-12-04 a user found an old conversation through the sidebar search and could not delete it. The search hits in `web/src/conversations/SearchPanel.tsx` are plain buttons that open the thread. Delete, rename and archive live only in `ConversationRow`'s menu, and the open thread has no delete. With a long list, the matching row is hard to find by scrolling, and the search does not filter the list.

## Goal, non-goals

- **Goal.** While the search box holds a query, the sidebar list shows only the conversations with a hit, each as a normal `ConversationRow`. So the row menu (rename, archive, delete), selection mode and bulk actions work on search results.
- **Non-goals.** No server change: `GET /api/conversations/search` stays as it is. No new ranking. No change to how a hit opens its thread at the matched turn.
- **Anti-goal.** Search results must not become a second row component with its own copy of the menu wiring.

## LibreChat / Hermes

- **LibreChat** (`danny-avila/LibreChat` at `bb99552`, 2026-12-01). In `client/src/components/UnifiedSidebar/ConversationsSection.tsx`, the search query (`search.debouncedQuery`) is passed to the conversation list's own query. Results render as the same `Convo` rows with their `ConvoOptions` menu (`client/src/components/Conversations/Convo.tsx`).
- **Hermes** (`NousResearch/hermes-agent` at `208a7834`, 2026-12-02). The desktop sidebar's search filters the session rows. Hits that come only from the backend's `/api/sessions/search` also appear as sidebar rows (`apps/desktop/e2e/sidebar-search-profile-scope.spec.ts`).
- **What Aura takes:** both filter the list itself and reuse the normal row. Aura does the same.

## Approaches

- **A, chosen: the search filters the sidebar list.** The search box state is lifted so `ConversationSidebar` receives the query. With a non-empty query, it renders the conversations named by the hits, in hit order and once each, as `ConversationRow`s. Each row carries the matched snippet with its highlight under the title, and a click opens the thread at the matched turn. An empty query shows the normal grouped list.
- **B, rejected: add the row menu to each search hit.** It duplicates the rename, archive, delete-dialog and selection wiring that `ConversationSidebar` already owns.

## Decided

- **The snippet** is rendered with the existing `searchSnippet` and `highlightSegments` helpers.
- **Archived conversations** with a hit stay visible while searching, as today's titles do (the list is read with archived included).
- **Loading and empty states.** The current skeleton and "no results" states stay, now inside the list area.
- **Same behaviour on desktop and mobile** (`AppShell.tsx` mounts the search twice).
- **No file goes above 600 LOC.** `AppShell.tsx` is 589 lines, so it must not grow.

## Left to the builder

- **Where the query state lives:** a small hook, or a prop pair from `AppShell`.
- **How the snippet slot enters `ConversationRow`:** an optional prop, or a wrapper.
- **The i18n keys**, it/en, if any new string is needed.
