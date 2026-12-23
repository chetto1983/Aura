import { useCallback, useEffect } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

export type MessageDraftStatus =
  'pending' | 'approved' | 'dispatching' | 'sent' | 'failed' | 'declined' | 'uncertain' | 'expired';

export interface MessageDraft {
  readonly id: string;
  readonly conversation_id: string;
  readonly status: MessageDraftStatus;
  readonly arguments: Record<string, unknown>;
  readonly effective_arguments?: Record<string, unknown>;
  readonly expires_at: string;
  // When the message goes out; absent on one an older version held to send at once.
  readonly send_at?: string;
}

export interface MessageDraftResolution {
  readonly status: MessageDraftStatus;
  readonly outcome: 'continue' | 'pending' | 'approved' | 'rejected' | 'terminated';
  readonly remaining: number;
}

export interface ResolveMessageDraft {
  readonly id: string;
  readonly action: 'send' | 'decline';
  readonly overrides?: Readonly<Record<string, string | readonly string[]>>;
}

/** An answer with the thread it was given in: the reply can find another one on screen. */
type Answered = ResolveMessageDraft & { readonly threadId: string };

export const MESSAGE_DRAFTS_KEY = 'message-drafts';
export const PENDING_DRAFTS_KEY = [MESSAGE_DRAFTS_KEY, 'pending'] as const;

export async function fetchMessageDrafts(url: string): Promise<MessageDraft[]> {
  const response = await fetch(url, {
    credentials: 'same-origin',
    headers: { Accept: 'application/json' },
  });
  if (!response.ok) throw new Error(`HTTP ${String(response.status)}`);
  const data: unknown = await response.json();
  return Array.isArray(data) ? (data as MessageDraft[]) : [];
}

async function postMessageDraftResolution(
  input: ResolveMessageDraft,
): Promise<MessageDraftResolution> {
  const response = await fetch(`/api/message-drafts/${encodeURIComponent(input.id)}/resolve`, {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(
      input.action === 'send'
        ? { action: 'send', overrides: input.overrides ?? {} }
        : { action: 'decline' },
    ),
  });
  if (!response.ok) throw new Error(`HTTP ${String(response.status)}`);
  return (await response.json()) as MessageDraftResolution;
}

export function useThreadMessageDrafts(
  threadId: string,
  isRunning: boolean,
  resumeRun: (answeredThread: string) => Promise<void>,
  afterAnswer: (answeredThread: string, follow: () => Promise<void>) => Promise<void>,
) {
  const queryClient = useQueryClient();
  const query = useQuery({
    queryKey: [MESSAGE_DRAFTS_KEY, threadId],
    queryFn: () =>
      fetchMessageDrafts(`/api/message-drafts?conversation_id=${encodeURIComponent(threadId)}`),
    enabled: threadId.length > 0,
    refetchInterval: 3000,
    retry: false,
  });
  useEffect(() => {
    if (!isRunning && threadId.length > 0) {
      void queryClient.invalidateQueries({ queryKey: [MESSAGE_DRAFTS_KEY, threadId] });
    }
  }, [isRunning, queryClient, threadId]);
  const mutation = useMutation({
    mutationFn: (answered: Answered) => postMessageDraftResolution(answered),
    // A pending mutation takes the newest options, so this can be the next thread's: whatever it
    // calls is told the thread that was answered.
    onSuccess: async (resolution, answered) => {
      await Promise.all(
        [[MESSAGE_DRAFTS_KEY, answered.threadId], PENDING_DRAFTS_KEY].map((queryKey) =>
          queryClient.invalidateQueries({ queryKey }),
        ),
      );
      await afterAnswer(answered.threadId, async () => {
        if (resolution.outcome === 'continue') await resumeRun(answered.threadId);
      });
    },
  });
  const resolve = useCallback(
    (input: ResolveMessageDraft) => mutation.mutateAsync({ ...input, threadId }),
    [mutation, threadId],
  );
  const drafts = query.data ?? [];
  return {
    drafts,
    isPending: drafts.length > 0,
    /** The thread's drafts have not been read yet. */
    isLoading: query.isLoading,
    isResolving: mutation.isPending,
    error: mutation.error ?? query.error,
    resolve,
  };
}

export type ThreadMessageDrafts = ReturnType<typeof useThreadMessageDrafts>;
