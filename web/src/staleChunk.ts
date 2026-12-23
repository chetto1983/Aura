import { readSessionValue, writeSessionValue } from '@/lib/sessionValue';

// A deploy replaces the hashed chunks and the server answers index.html for the ones that are
// gone, so a cockpit opened before it fails to load a page it had not opened yet. Chromium,
// WebKit, Firefox, Vite's preload helper and WebKit's MIME check each word that differently.
const STALE_CHUNK =
  /failed to fetch dynamically imported module|importing a module script failed|error loading dynamically imported module|unable to preload css|is not a valid javascript mime type/i;

const RELOADED_AT_KEY = 'aura.staleChunk.reloadedAt';
const RELOAD_WINDOW_MS = 60_000;

export function isStaleChunkError(error: unknown): boolean {
  return error instanceof Error && STALE_CHUNK.test(error.message);
}

/** Reloads the page, unless it already did within the last minute. */
export function reloadOnce(now: number = Date.now()): boolean {
  const last = readSessionValue(RELOADED_AT_KEY);
  if (last !== undefined && now - Number(last) < RELOAD_WINDOW_MS) return false;
  writeSessionValue(RELOADED_AT_KEY, String(now));
  // A chunk that stays missing would reload for ever if the stamp did not stick.
  if (readSessionValue(RELOADED_AT_KEY) !== String(now)) return false;
  window.location.reload();
  return true;
}
