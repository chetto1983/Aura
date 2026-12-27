import { useCallback, useState } from 'react';
import { useNavigate } from 'react-router';
import { useQueryClient } from '@tanstack/react-query';
import { authPost } from '../auth/authConfig';
import { forgetUnsent } from '../chat/unsentText';
import { dropPush, keepPushSaved, leavePush } from '../settings/notifications/pushDevice';
import { PUSH_SUPPORT_KEY } from '../settings/notifications/usePushSupport';
import { leaveInUse } from './useInUse';

// Kept out of AppShell.tsx, which sits at the 600-line cap.

// A 401 means the server holds no session for this cookie, so there is nothing left to end.
async function endSession(): Promise<boolean> {
  const res = await authPost('/sign-out', {});
  return res.ok || res.status === 401;
}

export interface LogoutSession {
  readonly logoutPending: boolean;
  readonly logout: () => Promise<void>;
}

// Removes this device's notifications and ends its "in use", which need the session, then posts the Authula sign-out
// with its CSRF header. Only once the server has ended the session does it route to /login and drop
// what was read in it. A non-Authula provider, a load failure or a refused sign-out leaves the
// operator in the cockpit: navigating away would show a logout while the session lives on.
export function useLogoutSession(): LogoutSession {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [logoutPending, setLogoutPending] = useState(false);

  const logout = useCallback(async () => {
    if (logoutPending) return;
    setLogoutPending(true);
    await leavePush();
    // While the session holds, and not awaited: a reminder due now belongs on their other devices.
    leaveInUse();
    try {
      if (await endSession()) {
        await dropPush();
        // The signed-in page goes first: still on screen, it would ask again for what was cleared.
        await navigate('/login', { replace: true, flushSync: true });
        // A page guarding unsaved work holds the navigation back, and `navigate` resolves anyway:
        // what is on screen stays read. The sign-in page empties the cache at the next sign-in.
        if (window.location.pathname === '/login') {
          queryClient.clear();
          forgetUnsent();
        } else setLogoutPending(false);
        return;
      }
    } catch {
      // No Authula config, no CSRF token or a network failure: a refused sign-out too.
    }
    // Still signed in, with this device off: whatever was read of it is not so any more, and it
    // comes back on whether or not something on the page reads it again.
    void queryClient.resetQueries({ queryKey: PUSH_SUPPORT_KEY });
    void keepPushSaved();
    setLogoutPending(false);
  }, [logoutPending, navigate, queryClient]);

  return { logoutPending, logout };
}
