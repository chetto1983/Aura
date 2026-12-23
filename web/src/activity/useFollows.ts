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

export function useMailFollows(): UseQueryResult<readonly MailFollow[]> {
  return useQuery({
    queryKey: [MAIL_FOLLOWS_KEY],
    queryFn: fetchMailFollows,
    refetchInterval: REFRESH_MS,
    retry: false,
  });
}

/** Why the last answer was not applied: another surface moved the row first, or the save failed. */
export type AnswerFailure = 'gone' | 'failed';

/**
 * Answers a follow-up. `pending` holds the rows with an answer on its way, until the list has been
 * read again; the failure outlives its row, which a refresh may take off the list.
 */
export function useAnswerFollow() {
  const queryClient = useQueryClient();
  const [failure, setFailure] = useState<AnswerFailure | null>(null);
  const mutation = useMutation({
    mutationKey: ANSWER_KEY,
    mutationFn: ({ id, action }: Answer) => postFollowAnswer(id, action),
    onError: (error) => {
      setFailure(error instanceof HttpError && error.status === 409 ? 'gone' : 'failed');
    },
    onSettled: () => queryClient.invalidateQueries({ queryKey: [MAIL_FOLLOWS_KEY] }),
  });
  const pending = useMutationState({
    filters: { mutationKey: ANSWER_KEY, status: 'pending' },
    select: (running) => (running.state.variables as Answer).id,
  });
  const answer = (id: number, action: FollowAnswer) => {
    setFailure(null);
    mutation.mutate({ id, action });
  };
  return { answer, pending, failure };
}
