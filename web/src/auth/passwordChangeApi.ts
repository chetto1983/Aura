import { httpErrorFrom } from '../api/json';
import { expectSessionEnd } from '../api/sessionExpiry';

/** The shortest password the server accepts, by change or by reset. */
export const PASSWORD_MIN_LENGTH = 8;

/**
 * POST /api/me/password: the signed-in person's own password change. The two passwords travel
 * only in this body. A refusal throws the server's HttpError, whose `reason` names it
 * (`wrong_current_password`, `same_password`). A change ends every session, this one included,
 * so a request that meets the ended session sends the page to sign in as "password changed",
 * not "expired". The reason is withdrawn on any failure and kept on success.
 */
export async function changePassword(current: string, next: string): Promise<void> {
  const withdraw = expectSessionEnd('password_changed');
  try {
    const res = await fetch('/api/me/password', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
      body: JSON.stringify({ current_password: current, new_password: next }),
    });
    if (!res.ok) throw await httpErrorFrom(res);
  } catch (err) {
    withdraw();
    throw err;
  }
}

/** A full load of the sign-in page, so nothing this session cached survives into the next. */
export function goToSignIn(): void {
  window.location.assign('/login?password_changed=1');
}
