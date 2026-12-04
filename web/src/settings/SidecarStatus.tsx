import type { TFunction } from 'i18next';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import {
  SIDECARS_QUERY_KEY,
  fetchSidecars,
  sidecarsRefetchInterval,
  type SidecarStatus as Sidecar,
} from './sidecarsApi';
import { cn } from '@/lib/utils';

function stateLabel(t: TFunction, sidecar: Sidecar): string {
  if (sidecar.state === 'running' && sidecar.health === 'unhealthy') {
    return t('settings.sidecars.state.unhealthy');
  }
  return t(`settings.sidecars.state.${sidecar.state}`, { defaultValue: sidecar.state });
}

function tone(sidecar: Sidecar): string {
  switch (sidecar.state) {
    case 'start_failed':
      return 'bg-danger';
    case 'missing':
    case 'unknown':
      return 'bg-warning';
    case 'running':
    case 'starting':
      return 'bg-success';
    default:
      return 'bg-text-faint';
  }
}

// SidecarStatus shows whether each local model sidecar runs. Aura stops one while the cockpit
// routes its backend to the cloud; this is where the operator sees that it did. A member, or a
// native Aura with no loop, gets an error from the route, and the panel shows nothing.
export function SidecarStatus() {
  const { t } = useTranslation();
  const query = useQuery({
    queryKey: SIDECARS_QUERY_KEY,
    queryFn: fetchSidecars,
    retry: false,
    refetchInterval: (q) => sidecarsRefetchInterval(q.state.data),
  });
  const sidecars = query.data ?? [];
  if (sidecars.length === 0) return null;
  return (
    <ul aria-label={t('settings.sidecars.label')} className="flex flex-col gap-1 text-[13px]">
      {sidecars.map((sidecar) => (
        <li key={sidecar.name} className="flex items-center gap-2 text-text-muted">
          <span aria-hidden="true" className={cn('size-2 shrink-0 rounded-full', tone(sidecar))} />
          {t('settings.sidecars.line', {
            backend: t(`settings.sidecars.backend.${sidecar.backend}`, {
              defaultValue: sidecar.backend.toUpperCase(),
            }),
            route: t(
              sidecar.wanted ? 'settings.sidecars.route.local' : 'settings.sidecars.route.cloud',
            ),
            state: stateLabel(t, sidecar),
          })}
        </li>
      ))}
    </ul>
  );
}
