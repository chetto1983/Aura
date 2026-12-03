import { useCallback, useState } from 'react';
import { useNavigate } from 'react-router';
import { authulaPostHeaders, fetchAuthulaConfig } from '../auth/authConfig';

// Kept out of AppShell.tsx, which sits at the 600-line cap.

interface LogoutTarget {
  path: string;
  headers: Record<string, string>;
  body: string;
}

async function loadLogoutTarget(): Promise<LogoutTarget | null> {
  const config = await fetchAuthulaConfig();
  const headers = config === null ? null : authulaPostHeaders(config);
  if (config === null || headers === null) return null;
  return { path: `${config.basePath}/sign-out`, headers, body: '{}' };
}

// A 401 means the server holds no session for this cookie, so there is nothing left to end.
async function endSession(target: LogoutTarget): Promise<boolean> {
  const res = await fetch(target.path, {
    method: 'POST',
    credentials: 'same-origin',
    headers: target.headers,
    body: target.body,
  });
  return res.ok || res.status === 401;
}

export interface LogoutSession {
  readonly logoutPending: boolean;
  readonly logout: () => Promise<void>;
}

// Posts the Authula sign-out with its CSRF header and routes to /login only once the server
// has ended the session. A non-Authula provider, a load failure or a refused sign-out leaves
// the operator in the cockpit: navigating away would show a logout while the session lives on.
export function useLogoutSession(): LogoutSession {
  const navigate = useNavigate();
  const [logoutPending, setLogoutPending] = useState(false);

  const logout = useCallback(async () => {
    if (logoutPending) return;
    setLogoutPending(true);
    try {
      const target = await loadLogoutTarget();
      if (target !== null && (await endSession(target))) {
        void navigate('/login', { replace: true });
        return;
      }
    } catch {
      // A network failure is a refused sign-out too.
    }
    setLogoutPending(false);
  }, [logoutPending, navigate]);

  return { logoutPending, logout };
}
