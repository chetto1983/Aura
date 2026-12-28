import { vi } from 'vitest';
import type { SchedulerRun, SchedulerTask } from '../governance/schedulerApi';
import { TASK } from './activityServer';

// A fake of one person's scheduled tasks at the fetch boundary: the list, a task's runs and its
// verbs, which change the list as the real ones do.

export const ID = '01a2b809-0ae9-70f3-a2ca-7c2534206164';

export const REMINDER: SchedulerTask = {
  ...TASK,
  ID,
  Payload: { title: 'Innaffiare il basilico', text: 'innaffia il basilico' },
};

export function run(over: Partial<SchedulerRun>): SchedulerRun {
  return {
    ID: 'r1',
    TaskID: ID,
    Status: 'completed',
    StepBudget: 0,
    StartedAt: '2026-12-20T07:30:00Z',
    LastHeartbeatAt: '',
    CompletedWithHash: '',
    Summary: 'task 01a221d9-2502-7170-afd4-b4ae70dbd81c done',
    LastError: '',
    MissedSince: '',
    CompletedAt: '',
    ...over,
  };
}

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'content-type': 'application/json' },
  });

export function serveScheduler(tasks: SchedulerTask[] = [REMINDER], runs: SchedulerRun[] = []) {
  const server = {
    tasks,
    runs,
    calls: [] as string[],
    /** Answers the next verbs with this status. */
    refuse: 0,
    /** Holds the next verb until the test lets it go. */
    hold: undefined as Promise<void> | undefined,
    /** Holds the reads of the runs, and fails them. */
    holdRuns: undefined as Promise<void> | undefined,
    failRuns: false,
  };
  const change = (id: string, over: Partial<SchedulerTask>) => {
    server.tasks = server.tasks.map((task) => (task.ID === id ? { ...task, ...over } : task));
  };
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: string, init?: RequestInit) => {
      const { pathname, searchParams } = new URL(input, 'http://x');
      const method = init?.method ?? 'GET';
      if (!pathname.startsWith('/api/governance/scheduler')) return json({});
      const [, , , , id = '', verb = ''] = pathname.split('/');
      if (method === 'GET') {
        if (id === '') {
          // The real list holds only what a person can cancel.
          const listed = ['reminder', 'agent_job', 'message'];
          return json({ tasks: server.tasks.filter((task) => listed.includes(task.Kind)) });
        }
        await server.holdRuns;
        if (server.failRuns) return json({ error: 'boom' }, 502);
        const limit = Number(searchParams.get('limit'));
        return json({ runs: server.runs.slice(0, limit) });
      }
      server.calls.push(`${method} ${verb}`.trim());
      await server.hold;
      if (server.refuse !== 0) return json({ error: `task ${id} is not active` }, server.refuse);
      if (method === 'DELETE') server.tasks = server.tasks.filter((task) => task.ID !== id);
      if (verb === 'pause') change(id, { Status: 'paused', PausedReason: 'operator' });
      if (verb === 'resume') change(id, { Status: 'active' });
      return json({ status: 'ok' });
    }),
  );
  return server;
}
