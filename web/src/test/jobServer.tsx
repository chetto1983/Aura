import { render } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import { vi } from 'vitest';
import { ActivityPanel } from '../activity/ActivityPanel';
import type { ActivityRow } from '../activity/activityApi';
import type { PolicyTool } from '../approvals/useApprovalPolicies';
import { JobSheetProvider } from '../activity/JobSheetProvider';
import { FakeEventSource } from './fakeEventSource';
import { snapshot, urlOf } from './activityServer';

// The panel with its job sheet, at the fetch and EventSource boundaries: the snapshot, the
// stop, and the two swarm event streams the sheet reads.

export const JOB: ActivityRow = {
  at: '2026-12-20T08:30:00Z',
  kind: 'job',
  id: 'f-0123456789abcdef',
  title: 'Tre mini PC a confronto',
  status: 'running',
  conversationId: 'conv-job',
  children: ['w1-feedbeef'],
};

export function serveJobs(rows: ActivityRow[], tools: readonly PolicyTool[] = []) {
  let current = rows;
  const posts: string[] = [];
  let answer = 200;
  const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const url = urlOf(input);
    let body: unknown = [];
    if (init?.method === 'POST') {
      posts.push(url);
      return Promise.resolve(new Response('{"outcome":"stopped"}', { status: answer }));
    } else if (url === '/api/approvals/policies/tools') {
      body = tools;
    } else if (url.startsWith('/api/activity')) {
      const base = snapshot({ upcoming: [] });
      body = { ...base, days: [{ ...base.days[0], rows: current }, base.days[1]] };
    }
    return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }));
  });
  vi.stubGlobal('fetch', fetchMock);
  vi.stubGlobal('EventSource', FakeEventSource);
  return {
    posts,
    /** Has the next requests to change something answered with `status`. */
    refuse: (status: number) => {
      answer = status;
    },
    setRows: (next: ActivityRow[]) => {
      current = next;
    },
  };
}

export function renderJobs(phone?: boolean) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <JobSheetProvider>
          <ActivityPanel onClose={vi.fn()} onOpenBoard={vi.fn()} phone={phone} />
        </JobSheetProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return client;
}
