import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { textEvents, touchEvent } from './liveInput';
import { openPosts, type LivePosts } from './livePosts';

// What waits while a post is on its way, and in what order it leaves.

let sent: { route: string; body: Record<string, unknown>; viewer: string | null }[];
let answer: (status?: number) => Promise<void>;
let refused: ReturnType<typeof vi.fn<(error: unknown) => void>>;
let textLost: ReturnType<typeof vi.fn<() => void>>;
let posts: LivePosts;

const settle = async () => {
  for (let i = 0; i < 20; i += 1) await Promise.resolve();
};

beforeEach(() => {
  sent = [];
  const waiting: ((response: Response) => void)[] = [];
  answer = async (status = 204) => {
    waiting.shift()?.(
      status === 204 ? new Response(null, { status }) : new Response('{"error":"x"}', { status }),
    );
    await settle();
  };
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init: RequestInit) => {
      const { pathname, searchParams } = new URL(url, 'https://aura.test');
      sent.push({
        route: pathname.slice(pathname.lastIndexOf('/') + 1),
        body: JSON.parse(init.body as string) as Record<string, unknown>,
        viewer: searchParams.get('viewer'),
      });
      return new Promise<Response>((resolve) => {
        waiting.push(resolve);
      });
    }),
  );
  refused = vi.fn<(error: unknown) => void>();
  textLost = vi.fn<() => void>();
  posts = openPosts('portal', 'A B&C', refused, textLost);
});

afterEach(() => {
  vi.unstubAllGlobals();
});

const type = (text: string) => {
  for (const body of textEvents(text)) posts.post({ route: 'input', body });
};
const events = (at: number) => (sent[at]?.body.events ?? []) as Record<string, unknown>[];

describe('the posts of a view', () => {
  it('sends the first key at once, and the thirty that wait behind it in one more post', async () => {
    type('precipitevolment');
    expect(sent).toHaveLength(1);
    expect(sent[0]?.body).toMatchObject({ type: 'input_keyboard', key: 'p' });
    expect(sent[0]?.viewer).toBe('A B&C');
    await answer();
    expect(sent).toHaveLength(2);
    expect(events(1)).toEqual(textEvents('precipitevolment').slice(1));
    await answer();
    expect(sent).toHaveLength(2);
  });

  it('sends no more events than the server takes, and none twice', async () => {
    type('a'.repeat(151));
    await answer();
    await answer();
    await answer();
    expect([1, 2].map((at) => events(at).length)).toEqual([200, 101]);
    expect(sent).toHaveLength(3);
  });

  it('keeps what is typed before a hand-back before it, and what comes after it after', async () => {
    type('ab');
    posts.post({ route: 'control', body: { held: false } });
    type('c');
    posts.post({ route: 'view', body: { leave: true } });
    for (let i = 0; i < 5; i += 1) await answer();
    expect(sent.map(({ route }) => route)).toEqual(['input', 'input', 'control', 'input', 'view']);
    expect(events(1)).toHaveLength(3);
    expect(events(3)).toHaveLength(2);
  });

  it('puts a finger’s end after its moves, which are one', async () => {
    const at = (y: number) => [{ x: 1, y, id: 0 }];
    posts.post({ route: 'input', body: touchEvent('touchStart', at(9), 0) });
    posts.post({ route: 'input', body: touchEvent('touchMove', at(8), 16) });
    posts.post({ route: 'input', body: touchEvent('touchMove', at(7), 17) });
    posts.post({ route: 'input', body: touchEvent('touchEnd', [], 5) });
    await answer();
    expect(events(1)).toEqual([touchEvent('touchMove', at(7), 33), touchEvent('touchEnd', [], 5)]);
  });

  it('tells every event of a post what became of it, and why it was refused once', async () => {
    const done = vi.fn<(accepted: boolean) => void>();
    for (const key of ['a', 'b', 'c'])
      posts.post({ route: 'input', body: { type: 'input_keyboard', key }, done });
    await answer();
    await answer(409);
    expect(done.mock.calls).toEqual([[true], [false], [false]]);
    expect(refused).toHaveBeenCalledExactlyOnceWith('x');
  });

  it('says that text was lost, and sends it no second time', async () => {
    type('ab');
    await answer(503);
    expect(textLost).toHaveBeenCalledOnce();
    // The rest of the word goes on, and one that was refused was not lost.
    await answer(409);
    expect(textLost).toHaveBeenCalledOnce();
    expect(sent).toHaveLength(2);
    posts.post({ route: 'input', body: touchEvent('touchMove', [{ x: 1, y: 1, id: 0 }], 16) });
    await answer(503);
    posts.post({ route: 'input', body: textEvents('a')[1] ?? {} });
    await answer(503);
    expect(textLost).toHaveBeenCalledOnce();
  });

  it('says and sends nothing once another stream has the view', async () => {
    const done = vi.fn<(accepted: boolean) => void>();
    posts.post({ route: 'control', body: { held: true }, done });
    posts.post({ route: 'back', body: {}, done });
    posts.quit();
    posts.post({ route: 'back', body: {}, done });
    await answer(409);
    expect(sent).toHaveLength(1);
    expect(done).not.toHaveBeenCalled();
    expect(refused).not.toHaveBeenCalled();
  });
});
