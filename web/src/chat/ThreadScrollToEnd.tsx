import type { MouseEventHandler, ReactNode } from 'react';
import { AuiIf, ThreadPrimitive } from '@assistant-ui/react';
import { ArrowDown } from 'lucide-react';
import { useTranslation } from 'react-i18next';

// The way back to a thread's end: there only while the reader is above it, and never on an empty
// thread, whose greeting can be taller than a short screen. It sits in the corner of the nearest
// positioned ancestor, which wraps the thread's scroller.
export function ThreadScrollToEnd({
  label,
  onPress,
}: {
  readonly label?: string;
  readonly onPress?: (() => void) | undefined;
}): ReactNode {
  const { t } = useTranslation();
  return (
    <AuiIf condition={(s) => !s.thread.isEmpty}>
      <ThreadPrimitive.ScrollToBottom
        aria-label={label ?? t('chat.scrollToEnd')}
        onClick={onPress}
        className="absolute bottom-3 right-3 grid size-11 min-h-[44px] min-w-[44px] place-items-center rounded-full border border-border bg-surface shadow-md disabled:hidden"
      >
        <ArrowDown className="size-4" aria-hidden="true" />
      </ThreadPrimitive.ScrollToBottom>
    </AuiIf>
  );
}

// The same way back from turns that do not reach the end: it says where it goes, since scrolling
// down does not take the reader there. With a card waiting at the end it says that, since the box is
// locked and the card is not on screen.
export function BackToLatest({
  cardWaits,
  onPress,
}: {
  readonly cardWaits: boolean;
  readonly onPress: MouseEventHandler<HTMLButtonElement>;
}): ReactNode {
  const { t } = useTranslation();
  return (
    <button
      type="button"
      onClick={onPress}
      className="absolute bottom-3 left-1/2 inline-flex min-h-[44px] -translate-x-1/2 items-center gap-2 whitespace-nowrap rounded-full border border-border bg-surface px-4 text-sm text-text shadow-md"
    >
      <ArrowDown className="size-4" aria-hidden="true" />
      {t(cardWaits ? 'chat.presence.needsInput' : 'chat.backToLatest')}
    </button>
  );
}
