import { useState } from 'react';
import {
  useMutation,
  useMutationState,
  useQuery,
  useQueryClient,
  type UseQueryResult,
} from '@tanstack/react-query';
import { HttpError } from '../api/json';
import {
  fetchMailFollows,
  MAIL_FOLLOWS_KEY,
  postFollowAnswer,
  type FollowAnswer,
  type MailFollow,
} from './followsApi';

const REFRESH_MS = 60_000;
const ANSWER_KEY = [MAIL_FOLLOWS_KEY, 'answer'];

interface Answer {
  readonly id: number;
  readonly action: FollowAnswer;
}

const LIST = { queryKey: [MAIL_FOLLOWS_KEY], queryFn: fetchMailFollows, retry: false };

export function useMailFollows(): UseQueryResult<readonly MailFollow[]> {
  return useQuery({ ...LIST, refetchInterval: REFRESH_MS });
}

/** Reads the list again now, for a row about to act on it, without watching it a second time. */
export function useRereadFollows(): () => Promise<readonly MailFollow[]> {
  const queryClient = useQueryClient();
  return () => queryClient.query({ ...LIST, staleTime: 0 });
}

/** Why the last answer was not applied: another surface moved the row first, or the save failed. */
export type AnswerFailure = 'gone' | 'failed';

/**
 * Answers a follow-up. `pending` holds the rows with an answer on its way, until the list has been
 * read again. The failure outlives its row, which a refresh may take off the list; a later read that
 * leaves the section nothing else to show (`nothingElse`, as of `readAt`) takes it away.
 */
export function useAnswerFollow(readAt: number, nothingElse: boolean) {
  const queryClient = useQueryClient();
  const [notice, setNotice] = useState<{ kind: AnswerFailure; readAt?: number } | null>(null);
  const lastReadAt = () => queryClient.getQueryState(LIST.queryKey)?.dataUpdatedAt ?? 0;
  const mutation = useMutation({
    mutationKey: ANSWER_KEY,
    mutationFn: ({ id, action }: Answer) => postFollowAnswer(id, action),
    onError: (error) => {
      setNotice({ kind: error instanceof HttpError && error.status === 409 ? 'gone' : 'failed' });
    },
    onSettled: async () => {
      await queryClient.invalidateQueries({ queryKey: LIST.queryKey });
      setNotice((told) => (told === null ? null : { ...told, readAt: lastReadAt() }));
    },
  });
  const pending = useMutationState({
    filters: { mutationKey: ANSWER_KEY, status: 'pending' },
    select: (running) => (running.state.variables as Answer).id,
  });
  const answer = (id: number, action: FollowAnswer) => {
    setNotice(null);
    mutation.mutate({ id, action });
  };
  const gone = () => {
    setNotice({ kind: 'gone', readAt: lastReadAt() });
  };
  if (nothingElse && notice?.readAt !== undefined && readAt > notice.readAt) setNotice(null);
  return { answer, gone, pending, failure: notice?.kind ?? null };
}
