import { useMutation } from '@tanstack/react-query';
import type { CRMEntity } from './crmApi';
import { ownerOf } from './crmSearch';

/** Opens the record a task or a note belongs to, which has the panel that shows it. Its data is
 * null once the task or note turned out to belong to none. */
export function useOpenOwner(onOpen: (entity: CRMEntity, id: string) => void) {
  return useMutation({
    mutationFn: ({ entity, id }: { readonly entity: 'tasks' | 'notes'; readonly id: string }) =>
      ownerOf(entity, id),
    onSuccess: (record) => {
      if (record !== null) onOpen(record.entity, record.id);
    },
  });
}
