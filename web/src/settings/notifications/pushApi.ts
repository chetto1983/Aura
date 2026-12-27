import { HttpError, getJSON, sendJSON } from '../../api/json';

// pushApi.ts is the server's side of the notifications (internal/agui/push_api.go). The devices are
// the signed-in person's own, so no call names anyone.

/** A device as the list shows it. */
export interface PushDevice {
  readonly id: string;
  /** "Chrome · Android"; empty for a browser the server does not know. */
  readonly name: string;
  /** Absent until it was reached. */
  readonly reachedAt?: string;
  /** Absent while it answers. */
  readonly failingSince?: string;
}

export async function fetchPushDevices(): Promise<readonly PushDevice[]> {
  return (await getJSON<{ readonly devices: readonly PushDevice[] }>('/api/push/devices')).devices;
}

/** The key this install's notices are signed with; null where the server cannot send any. */
export async function fetchPushKey(): Promise<string | null> {
  try {
    return (await getJSON<{ readonly publicKey: string }>('/api/push/key')).publicKey;
  } catch (error) {
    if (error instanceof HttpError && error.status === 503) return null;
    throw error;
  }
}

/** The server takes the address and the two keys, and refuses a subscription that lacks any. A
 * renewal is a device saving itself: for one its person removed it is refused (wasRemoved). */
export function savePushDevice(
  id: string,
  subscription: PushSubscription,
  renew: boolean,
): Promise<void> {
  const { endpoint, keys } = subscription.toJSON();
  return sendJSON('PUT', `/api/push/devices/${id}${renew ? '?renew=1' : ''}`, {
    endpoint,
    keys: { p256dh: keys?.p256dh, auth: keys?.auth },
  });
}

export function wasRemoved(error: unknown): boolean {
  return error instanceof HttpError && error.reason === 'push_device_removed';
}

/** Off until the person turns it on again; `leaving` is a sign-out, after which it may come back by
 * itself. */
export function removePushDevice(id: string, leaving = false, signal?: AbortSignal): Promise<void> {
  const query = leaving ? '?leaving=1' : '';
  return sendJSON('DELETE', `/api/push/devices/${id}${query}`, undefined, signal);
}

/** Says that the person is using this page now. */
export function pingInUse(): Promise<void> {
  return sendJSON('POST', '/api/push/in-use');
}

/** Says that this page is no longer in front of the person; it is sent even as the page closes. */
export async function endInUse(): Promise<void> {
  await fetch('/api/push/in-use', {
    method: 'DELETE',
    headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
    credentials: 'same-origin',
    keepalive: true,
  });
}

/** Whether the server sends no notices at all. Its database away for a moment answers 503 too. */
export function sendsNoNotices(error: unknown): boolean {
  return error instanceof HttpError && error.reason === 'push_unavailable';
}
