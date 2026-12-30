import { afterEach, describe, expect, it, vi } from 'vitest';
import { queuedWorkerTarget } from './workerControlApi';

const answer = (body: unknown, status = 200) =>
  vi.fn(() => Promise.resolve(new Response(JSON.stringify(body), { status })));

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('a queued worker’s target', () => {
  it('reads the queue row of a worker that has not started', async () => {
    const fetcher = answer({ receipts: [], queued_target: { job_id: 'j1', attempt_count: 0 } });
    vi.stubGlobal('fetch', fetcher);
    expect(await queuedWorkerTarget('conversation/one', 'child/two')).toEqual({
      job_id: 'j1',
      attempt_count: 0,
    });
    expect(fetcher).toHaveBeenCalledWith(
      '/api/conversations/conversation%2Fone/swarm/child%2Ftwo/controls',
      { credentials: 'same-origin' },
    );
  });

  it('has none once the worker has started or ended', async () => {
    vi.stubGlobal('fetch', answer({ receipts: [] }));
    expect(await queuedWorkerTarget('c', 'w')).toBeUndefined();
  });

  it.each([
    null,
    'j1',
    { job_id: '', attempt_count: 0 },
    { job_id: 'j1', attempt_count: -1 },
    { job_id: 'j1', attempt_count: 1.5 },
    { job_id: 'j1' },
  ])('refuses a malformed target: %j', async (queued_target) => {
    vi.stubGlobal('fetch', answer({ receipts: [], queued_target }));
    await expect(queuedWorkerTarget('c', 'w')).rejects.toThrow('Invalid worker queued target');
  });

  it('fails with the server’s refusal', async () => {
    vi.stubGlobal('fetch', answer({ error: 'worker not found' }, 404));
    await expect(queuedWorkerTarget('c', 'w')).rejects.toThrow('worker not found');
  });
});
