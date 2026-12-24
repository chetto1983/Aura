import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import {
  SIDECARS_QUERY_KEY,
  fetchSidecars,
  sidecarsRefetchInterval,
  type SidecarBackend,
  type SidecarStatus as Sidecar,
} from './sidecarsApi';
import { ValueRow } from './SettingsRows';

interface Said {
  readonly word: 'running' | 'starting' | 'stopped' | 'notNeeded' | 'check';
  readonly why?: 'notAnswering' | 'missing' | 'startFailed';
}

/** A state this page does not know, or none at all, is one to look at. */
function say(sidecar: Sidecar | undefined): Said {
  if (sidecar === undefined) return { word: 'check' };
  switch (sidecar.state) {
    case 'running':
    case 'starting':
    case 'stopped':
    case 'missing':
    case 'start_failed':
      break;
    default:
      return { word: 'check' };
  }
  // Aura stops what the online service replaces.
  if (!sidecar.wanted) return { word: 'notNeeded' };
  switch (sidecar.state) {
    case 'running':
      if (sidecar.health === 'unhealthy') return { word: 'check', why: 'notAnswering' };
      return { word: sidecar.health === 'starting' ? 'starting' : 'running' };
    case 'starting':
      return { word: 'starting' };
    case 'stopped':
      return { word: 'stopped' };
    case 'missing':
      return { word: 'check', why: 'missing' };
    default:
      return { word: 'check', why: 'startFailed' };
  }
}

const SERVICES: readonly (readonly [SidecarBackend, string])[] = [
  ['stt', 'settings.servicesPage.listening'],
  ['tts', 'settings.servicesPage.voice'],
];

// SidecarStatus says how listening and voice stand on Aura's computer. Only an admin may ask, and a
// native Aura has no one to answer: a failed read is said, never shown as a stopped service.
export function SidecarStatus() {
  const { t } = useTranslation();
  const query = useQuery({
    queryKey: SIDECARS_QUERY_KEY,
    queryFn: fetchSidecars,
    retry: false,
    refetchInterval: (q) => sidecarsRefetchInterval(q.state.data),
  });
  return SERVICES.map(([backend, label]) => {
    const said = say(query.data?.find((sidecar) => sidecar.backend === backend));
    // A read that failed keeps the last answer: that is not said as if it still held.
    const word = query.isPending ? 'checking' : query.isError ? 'check' : said.word;
    const why = query.isError ? 'readError' : query.isPending ? undefined : said.why;
    return (
      <ValueRow
        key={backend}
        label={t(label)}
        value={t(`settings.servicesPage.state.${word}`)}
        {...(why === undefined ? {} : { hint: t(`settings.servicesPage.${why}`) })}
      />
    );
  });
}
