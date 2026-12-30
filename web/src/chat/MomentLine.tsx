import { useTranslation } from 'react-i18next';
import { useAuiState } from '@assistant-ui/react';
import { momentAbove, momentText } from './moments';

/** The time between two moments of a chat, above the message that begins the second. */
export function MomentLine({ first }: { readonly first: boolean }) {
  const { i18n } = useTranslation();
  const at = useAuiState((s) => momentAbove(s.thread.messages, s.message.index, first));
  if (at === undefined) return null;
  const { short, full } = momentText(at, i18n.language);
  return (
    <p className="text-center text-[0.75rem] text-text-muted">
      <time dateTime={new Date(at).toISOString()}>
        <span aria-hidden="true">{short}</span>
        <span className="sr-only">{full}</span>
      </time>
    </p>
  );
}
