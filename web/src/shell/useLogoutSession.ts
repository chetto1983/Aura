import { useCallback, useState } from 'react';
import { useNavigate } from 'react-router';
import { authPost } from '../auth/authConfig';
import { leavePush } from '../settings/notifications/pushDevice';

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

// Removes this device's notifications, which needs the session, then posts the Authula sign-out
// with its CSRF header and routes to /login only once the server has ended the session. A non-Authula provider, a load failure or a refused sign-out leaves
// the operator in the cockpit: navigating away would show a logout while the session lives on.
export function useLogoutSession(): LogoutSession {
  const navigate = useNavigate();
  const [logoutPending, setLogoutPending] = useState(false);

  const logout = useCallback(async () => {
    if (logoutPending) return;
    setLogoutPending(true);
    await leavePush();
    try {
      if (await endSession()) {
        void navigate('/login', { replace: true });
        return;
      }
    } catch {
      // No Authula config, no CSRF token or a network failure: a refused sign-out too.
    }
    setLogoutPending(false);
  }, [logoutPending, navigate]);

  return { logoutPending, logout };
}
