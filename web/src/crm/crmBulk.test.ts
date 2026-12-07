import { describe, expect, it } from 'vitest';
import { runEach } from './crmBulk';

describe('a bulk action', () => {
  it('acts on each record in turn, and names those that failed', async () => {
    const order: string[] = [];
    const progress: number[] = [];
    const result = await runEach(
      ['a', 'b', 'c'],
      (id) => {
        order.push(id);
        return id === 'b' ? Promise.reject(new Error('refused')) : Promise.resolve();
      },
      () => false,
      (done) => {
        progress.push(done);
      },
    );
    expect(order).toEqual(['a', 'b', 'c']);
    expect(progress).toEqual([1, 2, 3]);
    expect(result.succeeded).toEqual(['a', 'c']);
    expect(result.failed.map((failure) => failure.id)).toEqual(['b']);
    expect(result.stopped).toBe(false);
  });

  it('stops before the next record', async () => {
    let stop = false;
    const result = await runEach(
      ['a', 'b', 'c'],
      () => {
        stop = true;
        return Promise.resolve();
      },
      () => stop,
      () => undefined,
    );
    expect(result).toEqual({ succeeded: ['a'], failed: [], stopped: true });
  });
});
