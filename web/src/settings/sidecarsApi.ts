import { getJSON } from '../api/json';

// GET /api/admin/sidecars: the local model sidecars Aura stops while the cockpit routes their
// backend to the cloud (internal/localsidecars). Admin-only; a native Aura answers 503.

export type SidecarBackend = 'stt' | 'tts';

export type SidecarState =
  'running' | 'stopped' | 'starting' | 'missing' | 'unknown' | 'start_failed';

export type SidecarHealth = 'healthy' | 'starting' | 'unhealthy' | 'none';

export interface SidecarStatus {
  readonly name: string;
  readonly backend: SidecarBackend;
  readonly wanted: boolean;
  readonly state: SidecarState;
  readonly health: SidecarHealth;
}

export const SIDECARS_QUERY_KEY = ['settings', 'sidecars'] as const;

// The daemon re-checks a starting container every 5 s; the cockpit follows it at the same pace.
const STARTING_POLL_MS = 5000;

export async function fetchSidecars(): Promise<readonly SidecarStatus[]> {
  const body = await getJSON<{ sidecars?: unknown }>('/api/admin/sidecars');
  return Array.isArray(body.sidecars) ? (body.sidecars as SidecarStatus[]) : [];
}

/** Poll while a container is starting, so the line turns "running" without a reload. */
export function sidecarsRefetchInterval(
  sidecars: readonly SidecarStatus[] | undefined,
): number | false {
  return sidecars?.some((sidecar) => sidecar.state === 'starting') === true
    ? STARTING_POLL_MS
    : false;
}
