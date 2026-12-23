import { HttpError, getJSON, sendJSON } from '../../api/json';

// pushApi.ts is the server's side of the notifications on this device (internal/agui/push_api.go).
// The device is the signed-in person's own, so no call names anyone.

/** The key this install's notices are signed with; null where the server cannot send any. */
export async function fetchPushKey(): Promise<string | null> {
  try {
    return (await getJSON<{ readonly publicKey: string }>('/api/push/key')).publicKey;
  } catch (error) {
    if (error instanceof HttpError && error.status === 503) return null;
    throw error;
  }
}

/** The server takes the address and the two keys, and refuses a subscription that lacks any. */
export function savePushDevice(id: string, subscription: PushSubscription): Promise<void> {
  const { endpoint, keys } = subscription.toJSON();
  return sendJSON('PUT', `/api/push/devices/${id}`, {
    endpoint,
    keys: { p256dh: keys?.p256dh, auth: keys?.auth },
  });
}

export function removePushDevice(id: string, signal?: AbortSignal): Promise<void> {
  return sendJSON('DELETE', `/api/push/devices/${id}`, undefined, signal);
}
