import { useTranslation } from 'react-i18next';
import type { SteerNoticeView, SteerRefusalView } from './ExternalStoreChat_steer';

// SteerNotice — what a submit that joined the live run says: to a screen reader when the message
// was taken (its bubble is on screen already), on screen when it was not. Follows CompactionMarker's placement idea (a thread-level status line, not a
// message part the runtime could branch from): the steer is already persisted server-side as
// an ordinary user turn (52-04), so a synthetic message part here would be a second
// representation of the same fact. A refusal never queued anything, so it never carries both.

export interface SteerNoticeProps {
  readonly notice: SteerNoticeView | undefined;
  readonly refusal: SteerRefusalView | undefined;
}

export function SteerNotice({ notice, refusal }: SteerNoticeProps) {
  const { t } = useTranslation();

  if (refusal !== undefined) {
    return (
      <p role="status" className="px-3 py-1 text-[0.75rem] text-warning sm:px-4">
        {refusal.message}
      </p>
    );
  }

  // The region stays: one that arrives with its words is often not read. Each notice is a node of
  // its own, so a second one is read too.
  return (
    <p role="status" className="sr-only">
      {notice === undefined ? null : (
        <span key={notice.id}>
          {t(
            notice.kind === 'autoDelivered'
              ? 'chat.steer.notice.autoDelivered'
              : 'chat.steer.notice.redirected',
          )}
        </span>
      )}
    </p>
  );
}
