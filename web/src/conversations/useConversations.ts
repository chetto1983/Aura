import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { getJSON, postJSON } from '../api/json';

// useConversations is the CHAT-02 / D-07/D-08 data layer over the plan-25-01 thin
// REST adapter (/api/conversations…). It mirrors useRuntimeHealth.ts exactly:
// React Query useQuery/useMutation, ALWAYS credentials: 'same-origin' (the SPA is
// served by the very binary exposing the routes, behind the Phase-24 RequireAuth
// whole-origin gate), retry: false so a transient failure surfaces immediately.
//
// Wire shapes are the Go store projections serialised with their Go field names
// (the structs carry no json tags): Conversation, SearchResult, RotEvent below.

/** GET /api/conversations row — conversations.Store.Conversation projection. */
export interface Conversation {
  readonly ID: string;
  /** Empty when the DB title is NULL; TitleSet distinguishes "" from unset. */
  readonly Title: string;
  readonly TitleSet: boolean;
  readonly IdentityID: string;
  readonly Status: string;
  readonly Model: string;
  /** `main` for the one chat a person cannot remove, `chat` for the others. */
  readonly Kind?: 'chat' | 'main';
  readonly TotalInputTokens: number;
  readonly TotalOutputTokens: number;
  readonly TotalCachedTokens: number;
  /** input_tokens of the most recent request-bearing turn = the CURRENT context-window
   *  fill. Distinct from the cumulative TotalInputTokens (which sums every turn and so
   *  climbs far past the window on a long chat). The context gauge reads this on reload
   *  so it shows real fill, not the lifetime sum (BUG-8). 0 when no request yet. */
  readonly LastInputTokens?: number;
  readonly TotalCostUSD: number;
  /** Answers with no honest price, which TotalCostUSD leaves out. */
  readonly UnpricedTurns?: number;
  /** RFC3339 created-at; drives recent-first ordering + the untitled fallback. */
  readonly CreatedAt: string;
  /** 37E per-conversation reasoning-effort symbol persisted in metadata jsonb (empty/absent ⇒
   * "" ⇒ the selector hydrates as auto). Populated by the store's conversationFromRow. */
  readonly ReasoningEffort?: string;
  /** The turn the last /clear stands after: the model reads nothing up to it. Absent without one. */
  readonly ClearedSeq?: number;
  /** RFC3339 time the chat was last written to. */
  readonly LastActiveAt?: string;
  /** An answer or a result stands after the last turn the person had on screen, on any device. Only
   *  in the list. */
  readonly Unread?: boolean;
  /** Set on the thread of a linked channel account, `ChannelAccount` being its name. */
  readonly Channel?: 'telegram';
  readonly ChannelAccount?: string;
  /** Total turn count for the conversation (plan 37F-15's stale-share detection, paired with
   *  ShareLink.snapshot_turn_count). Optional and forward-compatible: not yet projected
   *  server-side. */
  readonly TurnCount?: number;
  /** RS-07 §4.2: the id of this thread's live detached run, for reload-attach via
   *  GET /agent/runs/{id}/events. snake_case by design — an additive gateway field,
   *  unlike the Go-named projection keys above; absent when no run is live (or
   *  AURA_AGUI_RUN_DETACH is off). */
  readonly live_run_id?: string;
  /** The seq of the turn written last, whoever wrote it. Only on the single conversation; absent
   *  while it has no turn. */
  readonly last_seq?: number;
}

/** GET /api/conversations/search hit — conversations.Store.SearchResult projection. */
export interface SearchResult {
  readonly ConversationID: string;
  readonly Seq: number;
  readonly Content: string;
  readonly Similarity: number;
}

/** GET /api/conversations/{id}/rot-events — microcompact ladder audit row (D-11). */
export interface RotEvent {
  readonly TS: string;
  readonly Action: string;
  readonly PairsDropped: number;
  readonly TokensBefore: number;
  readonly TokensAfter: number;
}

export const CONVERSATION_STATUS_ARCHIVED = 'archived';

/** Conversation status as the store reports it (active is the unarchived default). */
export function isArchived(conv: Conversation): boolean {
  return conv.Status === CONVERSATION_STATUS_ARCHIVED;
}

export function isMain(conv: Conversation): boolean {
  return conv.Kind === 'main';
}

// The store renders a NULL title as "(untitled …)" via DisplayTitle on the CLI/
// channel side, but the REST projection returns the raw Title (empty when unset).
// The sidebar shows the operator-facing label, falling back to a localised
// "Untitled" caller-side so the row is never blank.
export function displayTitle(conv: Conversation, untitled: string): string {
  return conv.TitleSet && conv.Title.length > 0 ? conv.Title : untitled;
}

/** What a row's button is described by: its time of last use and its dot, of those it has. */
export function describedBy(
  conv: Conversation,
  timeId: string,
  unreadId: string,
): string | undefined {
  const ids = [conv.LastActiveAt ? timeId : '', conv.Unread ? unreadId : ''].filter(Boolean);
  return ids.length > 0 ? ids.join(' ') : undefined;
}

export function createConversation(): Promise<Conversation> {
  // The runner generates the title from the first persisted message. A client
  // preview stored as a real title would prevent that conditional update.
  return postJSON<Conversation>('/api/conversations', {});
}

// A 204 No Content POST/DELETE: no body to parse, a non-2xx is a thrown error the
// mutation surfaces (React Query sets isError; the UI shows the failure copy).
async function mutate(url: string, method: 'POST' | 'DELETE', body?: unknown): Promise<void> {
  const init: RequestInit = {
    method,
    credentials: 'same-origin',
    ...(body !== undefined
      ? { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }
      : {}),
  };
  const res = await fetch(url, init);
  if (!res.ok) {
    throw new Error(`HTTP ${String(res.status)}`);
  }
}

export const CONVERSATIONS_KEY = 'conversations';
export const CONVERSATION_KEY = 'conversation';
export const CONVERSATION_SEARCH_KEY = 'conversation-search';
export const CONVERSATION_ROT_EVENTS_KEY = 'conversation-rot-events';

export function fetchConversation(
  conversationId: string,
  signal?: AbortSignal,
): Promise<Conversation> {
  return getJSON<Conversation>(`/api/conversations/${encodeURIComponent(conversationId)}`, signal);
}

/**
 * GET /api/conversations/{id} — the single row incl. session-cumulative token/cost
 * aggregates (D-10 footer reload seed). Disabled (no fetch) for an empty id.
 */
export function useConversation(conversationId: string) {
  return useQuery({
    queryKey: [CONVERSATION_KEY, conversationId],
    queryFn: ({ signal }) => fetchConversation(conversationId, signal),
    enabled: conversationId.length > 0,
    refetchInterval: (query) => (query.state.data?.live_run_id ? 2000 : false),
    retry: false,
  });
}

/** How often the list is asked again while the page is in front: a scheduled result, or a look on
 *  another device, moves the dots of the chats with nothing done here. */
const LIST_EVERY_MS = 10_000;

/** GET /api/conversations(?archived=true) — recent-first list (the store orders it). */
export function useConversations(includeArchived: boolean) {
  return useQuery({
    queryKey: [CONVERSATIONS_KEY, includeArchived],
    queryFn: () =>
      getJSON<Conversation[]>(
        includeArchived ? '/api/conversations?archived=true' : '/api/conversations',
      ),
    refetchInterval: LIST_EVERY_MS,
    retry: false,
  });
}

/** Whether Aura wrote in a chat the person has not looked at, the one on screen apart. */
export function useAnyUnread(onScreenId: string): boolean {
  const { data } = useConversations(false);
  return data?.some((conv) => conv.Unread === true && conv.ID !== onScreenId) ?? false;
}

/** Tells the server the last turn the person had on screen, and takes the dot off the lists read so
 *  far. */
export async function seeConversation(client: QueryClient, id: string, seq: number): Promise<void> {
  await mutate(`/api/conversations/${encodeURIComponent(id)}/seen`, 'POST', { seq });
  client.setQueriesData<Conversation[] | null>({ queryKey: [CONVERSATIONS_KEY] }, (list) =>
    list?.map((conv) => (conv.ID === id && conv.Unread ? { ...conv, Unread: false } : conv)),
  );
}

/** The list's main chat, undefined until the list has answered. `failed` is a list that has
 *  answered without one, or not answered at all. */
export function useMainChatQuery() {
  const list = useConversations(false);
  const chat = list.data?.find(isMain);
  return {
    chat,
    // Offline the read is paused, neither failed nor answered.
    failed: chat === undefined && (list.isError || list.isSuccess || list.isPaused),
    retry: () => {
      void list.refetch();
    },
  };
}

/**
 * GET /api/conversations/search?q= — FTS snippet hits (D-08). Disabled (no fetch)
 * for an empty/whitespace query so the panel shows its idle state, not a 400.
 */
export function useConversationSearch(query: string) {
  const trimmed = query.trim();
  return useQuery({
    queryKey: [CONVERSATION_SEARCH_KEY, trimmed],
    queryFn: () =>
      getJSON<SearchResult[]>(`/api/conversations/search?q=${encodeURIComponent(trimmed)}`),
    enabled: trimmed.length > 0,
    retry: false,
  });
}

/** GET /api/conversations/{id}/rot-events — microcompact markers for the gauge (D-11). */
export function useCreateConversation() {
  const queryClient = useQueryClient();
  return useMutation({
    // The effort picked before the chat existed is the chat's: the selector reads it from here,
    // and the first run stores it.
    mutationFn: (_effort: string) => createConversation(),
    onSuccess: (conversation, effort) => {
      queryClient.setQueryData(
        [CONVERSATION_KEY, conversation.ID],
        effort ? { ...conversation, ReasoningEffort: effort } : conversation,
      );
      void queryClient.invalidateQueries({ queryKey: [CONVERSATIONS_KEY] });
    },
  });
}

export function useConversationRotEvents(conversationId: string) {
  return useQuery({
    queryKey: [CONVERSATION_ROT_EVENTS_KEY, conversationId],
    queryFn: () =>
      getJSON<RotEvent[]>(`/api/conversations/${encodeURIComponent(conversationId)}/rot-events`),
    enabled: conversationId.length > 0,
    retry: false,
  });
}

export interface RenameVars {
  readonly id: string;
  readonly title: string;
}

/** POST /api/conversations/{id}/rename — inline title edit; invalidates the list. */
export function useRenameConversation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ id, title }: RenameVars) =>
      mutate(`/api/conversations/${encodeURIComponent(id)}/rename`, 'POST', { title }),
    onSuccess: (_, { id }) => {
      void queryClient.invalidateQueries({ queryKey: [CONVERSATIONS_KEY] });
      // The phone's bar titles the chat from the single row.
      void queryClient.invalidateQueries({ queryKey: [CONVERSATION_KEY, id], exact: true });
    },
  });
}

/** POST /api/conversations/{id}/archive — D-07 reversible primary action. */
export function useArchiveConversation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      mutate(`/api/conversations/${encodeURIComponent(id)}/archive`, 'POST'),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: [CONVERSATIONS_KEY] });
    },
  });
}

/** POST /api/conversations/{id}/unarchive — restores an archived row to active. */
export function useUnarchiveConversation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      mutate(`/api/conversations/${encodeURIComponent(id)}/unarchive`, 'POST'),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: [CONVERSATIONS_KEY] });
    },
  });
}

/** DELETE /api/conversations/{id} — D-07 hard delete (gated behind the confirm UI). */
export function useDeleteConversation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => mutate(`/api/conversations/${encodeURIComponent(id)}`, 'DELETE'),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: [CONVERSATIONS_KEY] });
    },
  });
}

export type BulkConversationAction = 'archive' | 'unarchive' | 'delete';

export function useBulkConversationAction() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({
      action,
      ids,
    }: {
      action: BulkConversationAction;
      ids: readonly string[];
    }) => {
      const succeeded: string[] = [],
        failed: string[] = [];
      // Use the same owner-scoped lifecycle as a single action, with bounded load.
      for (const id of new Set(ids)) {
        const path = `/api/conversations/${encodeURIComponent(id)}`;
        try {
          await mutate(
            action === 'delete' ? path : `${path}/${action}`,
            action === 'delete' ? 'DELETE' : 'POST',
          );
          succeeded.push(id);
        } catch {
          failed.push(id);
        }
      }
      return { action, succeeded, failed };
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: [CONVERSATIONS_KEY] });
      void queryClient.invalidateQueries({ queryKey: [CONVERSATION_SEARCH_KEY] });
    },
    retry: false,
  });
}
