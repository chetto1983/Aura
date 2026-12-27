import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useCapabilities } from '../admin/useAdmin';
import {
  MODULES_QUERY_KEY,
  fetchModules,
  lastDay,
  type ModuleStatus,
} from '../settings/modulesApi';

const HOUR_MS = 60 * 60 * 1000;
const WARNING_MS = 7 * 24 * HOUR_MS;

type Ending = 'trial' | 'licensed' | 'grace';
const ENDS: readonly string[] = ['trial', 'licensed', 'grace'] satisfies readonly Ending[];

interface EndingModule {
  readonly name: string;
  readonly reason: Ending;
  readonly until: string;
}

function endsSoon(module: ModuleStatus): module is ModuleStatus & EndingModule {
  const { on, reason, state, until } = module;
  return (
    on &&
    state !== 'missing' &&
    until !== undefined &&
    ENDS.includes(reason) &&
    Date.parse(until) - Date.now() < WARNING_MS
  );
}

/** For administrators, in the last week of a module's trial, of its licence, and of the days it
 * works after the licence expired: what ends and when. The day it ends the module goes for
 * everyone, and until then nothing but the page Moduli says so. */
export function ModulesEnding() {
  const { t, i18n } = useTranslation();
  const { isAdmin } = useCapabilities();
  const { data: ending = [] } = useQuery({
    queryKey: MODULES_QUERY_KEY,
    queryFn: fetchModules,
    // Here and not in the render: an answer it cannot read is a failed query, not a failed shell.
    select: ({ modules }): EndingModule[] => modules.filter(endsSoon),
    enabled: isAdmin,
    retry: false,
    staleTime: HOUR_MS,
    refetchInterval: 6 * HOUR_MS, // a cockpit left open for days
    refetchOnWindowFocus: true,
  });
  if (!isAdmin || ending.length === 0) return null;
  const sentences = ending.map(({ name, reason, until }) =>
    t(`settings.modulesPage.ending.${reason}`, {
      name: t(`settings.modulesPage.names.${name}`),
      date: lastDay(until, i18n.language),
    }),
  );
  return (
    <p
      role="status"
      className="shrink-0 border-b border-warning/60 bg-warning/10 px-4 py-2 text-center text-[0.9rem] leading-snug text-text"
    >
      {sentences.join(' ')}{' '}
      <Link to="/?settings=modules" className="font-medium whitespace-nowrap underline">
        {t('settings.modulesPage.ending.open')}
      </Link>
    </p>
  );
}
