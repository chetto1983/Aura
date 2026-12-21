import { afterEach, describe, expect, it, vi } from 'vitest';
import { fetchActivity } from './activityApi';

function answer(body: unknown) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response(JSON.stringify(body), { status: 200 }))),
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('fetchActivity', () => {
  it('reads an empty payload as an empty snapshot', async () => {
    answer({});
    await expect(fetchActivity()).resolves.toEqual({ timeZone: 'UTC', upcoming: [], days: [] });
  });

  it('keeps what the server sent', async () => {
    const days = [{ date: '2026-12-21', rows: [], omitted: 0, approvals: [], approvalsOmitted: 0 }];
    answer({ timeZone: 'Europe/Rome', upcoming: [], days });
    await expect(fetchActivity()).resolves.toEqual({ timeZone: 'Europe/Rome', upcoming: [], days });
  });
});
