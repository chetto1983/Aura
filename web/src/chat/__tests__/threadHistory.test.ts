import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import {
  fetchBefore,
  fetchThreadHistory,
  letGoOfParts,
  openHistory,
  putAboveEnd,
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
  const above = fetchBefore('main', 41, never);
  await give(2, part(21, 40));
  expect(ids(putAboveEnd(await above))).toEqual(Array.from({ length: 20 }, (_, i) => 21 + i));
  await give(1, part(41, 46));
  await give(3, part(21, 46));
  expect(ids(await refresh)).toHaveLength(26);
  expect(asked.slice(1)).toEqual([
    '/threads/main/messages?from=41',
    '/threads/main/messages?before=41&turns=60',
    '/threads/main/messages?from=21',
  ]);
});

it('a refresh that the letting go of turns overtakes does not bring them back', async () => {
  const above = fetchBefore('main', 41, never);
  await give(1, part(1, 40));
  putAboveEnd(await above);
  const all = fetchThreadHistory('main');
  await give(2, part(1, 240));
  putOnScreen(await all);

  const refresh = fetchThreadHistory('main');
  expect(letGoOfParts(await all)).toBe('msg-181');
  expect(shownPart()).toMatchObject({ firstSeq: 181, earlier: true });
  await give(3, part(1, 242));
  await give(4, part(181, 242));
  expect(ids(await refresh)[0]).toBe(181);
});

it('three parts are not too many', async () => {
  const above = fetchBefore('main', 41, never);
  await give(1, part(1, 40));
  putAboveEnd(await above);
  const all = fetchThreadHistory('main');
  await give(2, part(1, 180));
  putOnScreen(await all);
  expect(letGoOfParts(await all)).toBeUndefined();
  expect(shownPart()).toMatchObject({ firstSeq: 1 });
});

it('turns read together with some of the end bring only what stands above it', async () => {
  const above = fetchBefore('main', 47, never);
  await give(1, part(31, 46));
  const read = await above;
  expect(shownPart()).toMatchObject({ firstSeq: 41 });
  expect(ids(putAboveEnd(read))).toEqual([31, 32, 33, 34, 35, 36, 37, 38, 39, 40]);
  expect(shownPart()).toMatchObject({ firstSeq: 31, earlier: true });
});

it('a part that nobody waits for any more changes nothing', async () => {
  const left = new AbortController();
  const above = fetchBefore('main', 41, left.signal);
  const refused = expect(above).rejects.toThrow();
  left.abort();
  await give(1, part(21, 40));
  await refused;
  expect(shownPart()).toMatchObject({ firstSeq: 41 });
});

it('a chat left before it was known which it is, is not read', async () => {
  openHistory('main', 'unknown');
  const refused = expect(fetchThreadHistory('main')).rejects.toThrow();
  openHistory('other', false);
  await refused;
  expect(asked).toHaveLength(1);
});
