import { useWideView } from '../documents/useWideView';

// Media queries, not container queries: `rem` in a container query is the root's own font size
// (15.5px here), in a media query it is always 16px, so only this way do CSS and JS cut at the
// same width.
export const PHONE_QUERY = '(max-width: 47.999rem)';
export const DESKTOP_QUERY = '(min-width: 64rem)';

export function usePhoneShell(): boolean {
  return !useWideView(PHONE_QUERY);
}
