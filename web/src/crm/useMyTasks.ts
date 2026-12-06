import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { accountQuery, fetchAllRecords, fetchCRMSchema } from './crmApi';
import { dayIn, doneOption, groupByDue, mineFilter } from './myTasks';

/** The open tasks assigned to the person who reads, grouped by due day in their time zone. */
export function useMyTasks() {
  const account = useQuery(accountQuery);
  const schema = useQuery({
    queryKey: ['crm', 'tasks', 'schema'],
    queryFn: () => fetchCRMSchema('tasks'),
    retry: false,
  });
  const done = doneOption(schema.data);
  const tasks = useQuery({
    queryKey: ['crm', 'tasks', 'mine', done],
    queryFn: ({ signal }) =>
      fetchAllRecords('tasks', { filter: mineFilter(done), sort: 'due_date' }, { signal }),
    enabled: schema.isSuccess,
    retry: false,
  });
  // The day is read once, as the view opens: a render never moves a task between groups.
  const [openedAt] = useState(() => new Date());
  const zone = account.data?.user.timezone;
  return {
    done,
    count: tasks.data?.length,
    groups:
      zone === undefined || tasks.data === undefined
        ? undefined
        : groupByDue(tasks.data, dayIn(zone, openedAt)),
    error: account.error ?? schema.error ?? tasks.error,
    retry: () => {
      for (const query of [account, schema, tasks]) if (query.isError) void query.refetch();
    },
  };
}
