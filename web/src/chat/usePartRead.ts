import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { HISTORY_READ_MS } from './ExternalStoreChat_history';

export interface PartRead {
  readonly loading: boolean;
  readonly failed: boolean;
  /** Reads a part and hands it over, unless one is on its way or the read was cancelled. */
  readonly start: <T>(read: (signal: AbortSignal) => Promise<T>, put: (part: T) => void) => void;
  readonly cancel: () => void;
}

/** One read of a part of the history at a time. It is cancelled, and a failure forgotten, when what
 *  it is read for changes. */
export function usePartRead(readFor: string): PartRead {
  const [last, setLast] = useState({ readFor, status: 'idle' });
  const status = last.readFor === readFor ? last.status : 'idle';
  const request = useRef<AbortController | null>(null);

  const start = useCallback<PartRead['start']>(
    (read, put) => {
      if (request.current !== null) return;
      const controller = new AbortController();
      request.current = controller;
      setLast({ readFor, status: 'loading' });
      const settle = (now: 'idle' | 'failed') => {
        if (request.current !== controller) return;
        request.current = null;
        setLast({ readFor, status: now });
      };
      const late = setTimeout(() => {
        settle('failed');
        controller.abort();
      }, HISTORY_READ_MS);
      read(controller.signal)
        .then((part) => {
          if (request.current !== controller) return;
          put(part);
          settle('idle');
        })
        .catch(() => {
          settle('failed');
        })
        .finally(() => {
          clearTimeout(late);
        });
    },
    [readFor],
  );
  const cancel = useCallback(() => {
    request.current?.abort();
    request.current = null;
    setLast({ readFor, status: 'idle' });
  }, [readFor]);
  useEffect(() => cancel, [cancel]);

  return useMemo(
    () => ({ loading: status === 'loading', failed: status === 'failed', start, cancel }),
    [status, start, cancel],
  );
}
