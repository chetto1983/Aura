import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { accountQuery } from './crmApi';
import { crmErrorText } from './crmModel';
import { Select } from '@/components/ui/select';

/** A task's assignee: the person who writes first, then the workspace's members by name, or
 * nobody. Relaticle refuses anyone outside the workspace. */
export function CRMAssignee({
  id,
  value,
  onChange,
}: {
  readonly id: string;
  readonly value: string;
  readonly onChange: (value: string) => void;
}) {
  const { t } = useTranslation();
  const account = useQuery(accountQuery);
  if (account.isError) {
    return (
      <p role="alert" className="text-sm text-danger">
        {crmErrorText(account.error, t)}
      </p>
    );
  }
  const me = account.data?.user;
  const others = (account.data?.members ?? [])
    .filter((member) => member.id !== me?.id)
    .sort((a, b) => a.name.localeCompare(b.name));
  const options = [
    { value: '', label: t('crm.mine.nobody') },
    ...(me === undefined ? [] : [{ value: me.id, label: t('crm.mine.me', { name: me.name }) }]),
    ...others.map((member) => ({ value: member.id, label: member.name })),
  ];
  // Someone who left the workspace still shows on the tasks they held.
  if (value !== '' && !options.some((option) => option.value === value)) {
    options.push({ value, label: t('crm.mine.former') });
  }
  return (
    <Select
      id={id}
      value={value}
      disabled={account.isPending}
      onValueChange={onChange}
      options={options}
    />
  );
}
