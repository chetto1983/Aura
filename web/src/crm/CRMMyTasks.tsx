import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import {
  accountQuery,
  fetchAllRecords,
  fetchCRMSchema,
  fieldText,
  updateCRMRecord,
  type CRMEntity,
  type CRMRecord,
} from './crmApi';
import { crmErrorText, formatDay } from './crmModel';
import { dayIn, doneOption, dueGroup, DUE_GROUPS, mineFilter, type DueGroup } from './myTasks';
import { useOpenOwner } from './useOpenOwner';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';

/** "Le mie attività": the open tasks assigned to the person who reads, by due day in their own
 * time zone, as Atomic CRM's dashboard lists them. A task opens the record it belongs to; ticking
 * it sets the workspace's done status, and it leaves the list. */
export function CRMMyTasks({
  onOpen,
}: {
  readonly onOpen: (entity: CRMEntity, id: string) => void;
}) {
  const { t } = useTranslation();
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
  const owner = useOpenOwner(onOpen);
  // The day is read once, as the view opens: a render never moves a task between groups.
  const [openedAt] = useState(() => new Date());

  const failed = account.error ?? schema.error ?? tasks.error;
  if (failed !== null) {
    return (
      <div className="flex flex-1 flex-col items-center justify-center gap-2">
        <p role="alert" className="text-sm text-danger">
          {crmErrorText(failed, t)}
        </p>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          onClick={() => {
            for (const query of [account, schema, tasks]) if (query.isError) void query.refetch();
          }}
        >
          {t('crm.retry')}
        </Button>
      </div>
    );
  }
  if (account.data === undefined || tasks.data === undefined) {
    return (
      <p role="status" className="grid flex-1 place-items-center text-sm text-text-muted">
        {t('crm.loading')}
      </p>
    );
  }
  if (tasks.data.length === 0) {
    return (
      <p role="status" className="grid flex-1 place-items-center text-sm text-text-muted">
        {t('crm.mine.empty')}
      </p>
    );
  }
  const today = dayIn(account.data.user.timezone, openedAt);
  const groups = new Map<DueGroup, CRMRecord[]>();
  for (const task of tasks.data) {
    const group = dueGroup(task.attributes.custom_fields.due_date, today);
    groups.set(group, [...(groups.get(group) ?? []), task]);
  }
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto px-4 py-4">
      {owner.isError && (
        <p role="alert" className="text-sm text-danger">
          {crmErrorText(owner.error, t)}
        </p>
      )}
      {owner.data === null && (
        <p role="status" className="text-sm text-text-muted">
          {t('crm.find.unlinked')}
        </p>
      )}
      {DUE_GROUPS.map((group) => {
        const items = groups.get(group);
        if (items === undefined) return null;
        return (
          <section
            key={group}
            aria-label={t(`crm.mine.groups.${group}`)}
            className="flex max-w-3xl flex-col gap-1"
          >
            <h2
              className={`text-xs font-medium tracking-wide uppercase ${group === 'overdue' ? 'text-danger' : 'text-text-muted'}`}
            >
              {t(`crm.mine.groups.${group}`)} · {items.length}
            </h2>
            <ul className="flex flex-col">
              {items.map((task) => (
                <MyTask
                  key={task.id}
                  task={task}
                  done={done}
                  busy={owner.isPending}
                  onOpen={() => {
                    owner.mutate({ entity: 'tasks', id: task.id });
                  }}
                />
              ))}
            </ul>
          </section>
        );
      })}
    </div>
  );
}

function MyTask({
  task,
  done,
  busy,
  onOpen,
}: {
  readonly task: CRMRecord;
  readonly done: string | null;
  readonly busy: boolean;
  readonly onOpen: () => void;
}) {
  const { t, i18n } = useTranslation();
  const client = useQueryClient();
  const complete = useMutation({
    mutationFn: (status: string) =>
      updateCRMRecord('tasks', task.id, { custom_fields: { status } }),
    onSettled: () => client.invalidateQueries({ queryKey: ['crm'] }),
  });
  const fields = task.attributes.custom_fields;
  const due = typeof fields.due_date === 'string' ? fields.due_date.slice(0, 10) : '';
  const priority = fieldText(fields.priority);
  const title = task.attributes.title ?? '';
  return (
    <li className="flex items-center gap-2 border-b border-border py-1">
      {done !== null && (
        <Checkbox
          aria-label={t('crm.mine.complete', { title })}
          checked={complete.isPending}
          disabled={complete.isPending}
          onCheckedChange={() => {
            complete.mutate(done);
          }}
        />
      )}
      <button
        type="button"
        className="min-w-0 flex-1 text-left text-sm break-words text-text hover:underline disabled:opacity-60"
        disabled={busy}
        onClick={onOpen}
      >
        {title}
      </button>
      {priority !== '' && <span className="aura-crm-badge text-xs">{priority}</span>}
      {due !== '' && (
        <span className="shrink-0 text-xs text-text-muted">{formatDay(due, i18n.language)}</span>
      )}
      {complete.isError && (
        <span role="alert" className="text-xs text-danger">
          {crmErrorText(complete.error, t)}
        </span>
      )}
    </li>
  );
}
