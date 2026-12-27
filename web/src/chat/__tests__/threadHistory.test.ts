import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import {
  fetchEarlierHistory,
  fetchThreadHistory,
  openHistory,
  putOnScreen,
  shownPart,
} from '../threadHistory';
import { jsonResponse } from './chatTestHarness';

// What a refresh asks for while the chat grows upwards.

let asked: string[];
let reads: ((response: Response) => void)[];

const part = (first: number, last: number) =>
  jsonResponse({
    type: 'MESSAGES_SNAPSHOT',
    messages: Array.from({ length: last - first + 1 }, (_, i) => ({
      id: `msg-${String(first + i)}`,
      role: (first + i) % 2 === 1 ? 'user' : 'assistant',
      content: 'x',
    })),
    firstSeq: first,
    earlier: first > 1,
  });
const settle = () => new Promise((resolve) => setTimeout(resolve));
async function give(index: number, response: Response) {
  reads[index]?.(response);
  await settle();
}
const ids = (messages: readonly { readonly id?: string | undefined }[]) =>
  messages.map(({ id }) => Number(id?.slice(4)));
const never = new AbortController().signal;

beforeEach(async () => {
  asked = [];
  reads = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      if (url.startsWith('/api/assets')) return Promise.resolve(jsonResponse([]));
      asked.push(url);
      return new Promise<Response>((resolve) => reads.push(resolve));
    }),
  );
  openHistory('main', true);
  const opened = fetchThreadHistory('main');
  await give(0, part(41, 44));
  putOnScreen(await opened);
});

afterEach(() => {
  openHistory('', false);
  vi.unstubAllGlobals();
});

it('a refresh that an earlier part overtakes asks again for all that is on screen', async () => {
  const refresh = fetchThreadHistory('main');
  const above = fetchEarlierHistory('main', undefined, never);
  await give(2, part(21, 40));
  expect(ids(await above)).toEqual(Array.from({ length: 20 }, (_, i) => 21 + i));
  putOnScreen(await above);
  await give(1, part(41, 46));
  await give(3, part(21, 46));
  expect(ids(await refresh)).toHaveLength(26);
  expect(asked.slice(1)).toEqual([
    '/threads/main/messages?from=41',
    '/threads/main/messages?before=41&turns=60',
    '/threads/main/messages?from=21',
  ]);
});

it('a part read from a turn brings only what stands above', async () => {
  const above = fetchEarlierHistory('main', 31, never);
  await give(1, part(31, 46));
  expect(ids(await above)).toEqual([31, 32, 33, 34, 35, 36, 37, 38, 39, 40]);
  expect(shownPart()).toMatchObject({ firstSeq: 41 });
  putOnScreen(await above);
  expect(shownPart()).toMatchObject({ firstSeq: 31, earlier: true });
});

it('a part that nobody waits for any more changes nothing', async () => {
  const left = new AbortController();
  const above = fetchEarlierHistory('main', undefined, left.signal);
  const refused = expect(above).rejects.toThrow();
  left.abort();
  await give(1, part(21, 40));
  await refused;
  expect(shownPart()).toMatchObject({ firstSeq: 41 });
});
