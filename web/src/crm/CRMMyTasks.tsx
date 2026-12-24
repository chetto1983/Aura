import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { fieldText, updateCRMRecord, type CRMEntity, type CRMRecord } from './crmApi';
import { crmErrorText } from './crmModel';
import { ownerOf } from './crmSearch';
import { DUE_GROUPS } from './myTasks';
import { useMyTasks } from './useMyTasks';
import { useOpenOwner } from './useOpenOwner';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { formatDay } from '@/lib/day';

/** "Le mie attività": the open tasks assigned to the person who reads, by due day in their own
 * time zone, as Atomic CRM's dashboard lists them. A task opens the record it belongs to; ticking
 * it sets the workspace's done status, and it leaves the list. */
export function CRMMyTasks({
  onOpen,
}: {
  readonly onOpen: (entity: CRMEntity, id: string) => void;
}) {
  const { t } = useTranslation();
  const mine = useMyTasks();
  const owner = useOpenOwner(onOpen);

  if (mine.error !== null) {
    return (
      <div className="flex flex-1 flex-col items-center justify-center gap-2">
        <p role="alert" className="text-sm text-danger">
          {crmErrorText(mine.error, t)}
        </p>
        <Button type="button" size="sm" variant="ghost" onClick={mine.retry}>
          {t('crm.retry')}
        </Button>
      </div>
    );
  }
  const { groups, done } = mine;
  if (groups === undefined) {
    return (
      <p role="status" className="grid flex-1 place-items-center text-sm text-text-muted">
        {t('crm.loading')}
      </p>
    );
  }
  if (mine.count === 0) {
    return (
      <p role="status" className="grid flex-1 place-items-center text-sm text-text-muted">
        {t('crm.mine.empty')}
      </p>
    );
  }
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto px-4 py-4 [scrollbar-gutter:stable]">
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
                  overdue={group === 'overdue'}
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

/** A task, the record it belongs to under its title (UI audit 2026-12-08, M7): Relaticle's list
 * does not expand a task's to-many links, so each row reads its own, as a click would. */
function MyTask({
  task,
  overdue,
  done,
  busy,
  onOpen,
}: {
  readonly task: CRMRecord;
  readonly overdue: boolean;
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
  const owner = useQuery({
    queryKey: ['crm', 'tasks', task.id, 'owner'],
    queryFn: () => ownerOf('tasks', task.id),
    retry: false,
    staleTime: 60_000,
  });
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
      <div className="flex min-w-0 flex-1 flex-col">
        <button
          type="button"
          className="text-left text-sm break-words text-text hover:underline disabled:opacity-60"
          disabled={busy}
          onClick={onOpen}
        >
          {title}
        </button>
        {owner.data?.name !== undefined && (
          <span className="truncate text-xs text-text-muted">{owner.data.name}</span>
        )}
      </div>
      {priority !== '' && <span className="aura-crm-badge text-xs">{priority}</span>}
      {due !== '' && (
        <span
          className={`shrink-0 text-xs ${overdue ? 'font-medium text-danger' : 'text-text-muted'}`}
        >
          {formatDay(due, i18n.language)}
        </span>
      )}
      {complete.isError && (
        <span role="alert" className="text-xs text-danger">
          {crmErrorText(complete.error, t)}
        </span>
      )}
    </li>
  );
}
