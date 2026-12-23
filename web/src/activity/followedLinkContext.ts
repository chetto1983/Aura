import { createContext } from 'react';

/** What a followed link leaves behind: below `lg`, the drawer the panel is in. */
export const FollowedLinkContext = createContext<() => void>(() => undefined);
