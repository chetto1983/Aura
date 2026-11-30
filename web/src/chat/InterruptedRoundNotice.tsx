import { useTranslation } from 'react-i18next';
import type { InterruptedReason } from './interruptedRound';

// InterruptedRoundNotice — where a round ended with no answer, the reason the turn records
// (migration 0164) said in the reader's language. The turn's English content is the model's
// record of the same reason; the snapshot projection drops it from a marked turn so this line
// is the only thing a person reads there.

export function InterruptedRoundNotice({
  reason,
}: {
  readonly reason: InterruptedReason | undefined;
}) {
  const { t } = useTranslation();
  if (reason === undefined) return null;
  return (
    <p
      role="status"
      data-interrupted-reason={reason}
      className="rounded-md border border-warning/60 bg-warning/10 px-3 py-2 text-[0.8rem] leading-snug text-warning"
    >
      {t(`chat.interrupted.reason.${reason}`)} {t('chat.interrupted.retry')}
    </p>
  );
}
