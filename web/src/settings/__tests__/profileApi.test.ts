import { afterEach, describe, expect, it, vi } from 'vitest';
import { emptyProfile, patchProfile, type ProfileDoc } from '../profileApi';

function serve(read: () => Response, write = 200) {
  const sent: ProfileDoc[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) => {
      if (init?.method !== 'PUT') return Promise.resolve(read());
      sent.push(JSON.parse(init.body as string) as ProfileDoc);
      return Promise.resolve(new Response(init.body as string, { status: write }));
    }),
  );
  return sent;
}

describe('patchProfile', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('sends the document as it is now, with only the given fields changed', async () => {
    const first = { ...emptyProfile(), name: 'Ada', stack: ['Go'], voiceMode: true };
    // Changed on another device between the two writes.
    const second = { ...first, name: 'Ada Lovelace', stack: ['Go', 'SQL'] };
    const stored = [first, second];
    const sent = serve(() => new Response(JSON.stringify(stored.shift())));
    await patchProfile({ defaultNotify: 'telegram' });
    const last = await patchProfile({ defaultNotify: 'none' });
    expect(sent).toEqual([
      { ...first, defaultNotify: 'telegram' },
      { ...second, defaultNotify: 'none' },
    ]);
    expect(last.name).toBe('Ada Lovelace');
  });

  it.each([
    ['refused', () => new Response('{}', { status: 502 })],
    ['not a document', () => new Response('<html>', { status: 200 })],
  ])('writes nothing when the read is %s', async (_case, read) => {
    const sent = serve(read);
    await expect(patchProfile({ defaultNotify: 'telegram' })).rejects.toThrow();
    expect(sent).toEqual([]);
  });

  it.each([
    ['text/plain; charset=utf-8', 'profile: list entry too long\n', 'profile: list entry too long'],
    ['text/html', '<h1>Bad gateway</h1>', 'HTTP 400'],
    ['application/json', '{"error":"profile: field too long"}', 'profile: field too long'],
  ])('says why a write was refused, from %s', async (type, body, why) => {
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) =>
        Promise.resolve(
          init?.method === 'PUT'
            ? new Response(body, { status: 400, headers: { 'Content-Type': type } })
            : new Response(JSON.stringify(emptyProfile())),
        ),
      ),
    );
    await expect(patchProfile({ name: 'Ada' })).rejects.toThrow(why);
  });

  it('rejects when the write is refused', async () => {
    serve(() => new Response(JSON.stringify(emptyProfile())), 400);
    await expect(patchProfile({ defaultNotify: 'telegram' })).rejects.toThrow('HTTP 400');
  });
});
