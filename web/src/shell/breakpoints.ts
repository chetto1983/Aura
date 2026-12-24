import { useWideView } from '../documents/useWideView';
import { PHONE_QUERY } from './mediaQueries';

export { DESKTOP_QUERY, PHONE_QUERY } from './mediaQueries';

export function usePhoneShell(): boolean {
  return !useWideView(PHONE_QUERY);
}
