import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { optionColorClass } from './optionColors';
import { stagesSource } from './settings/settingsApi';

/** Each stage's colour class, by stage id, where the stage field shows colours. The schema carries
 * none, so this reads the stage settings, which every CRM identity may read; without them the
 * stages stay plain. */
export function useStageColors(): ReadonlyMap<string, string | undefined> {
  const settings = useQuery({
    queryKey: stagesSource.key,
    queryFn: stagesSource.fetch,
    retry: false,
  });
  return useMemo(
    () =>
      new Map(
        settings.data?.colors === true
          ? settings.data.options.map((stage) => [stage.id, optionColorClass(stage.color)])
          : [],
      ),
    [settings.data],
  );
}
