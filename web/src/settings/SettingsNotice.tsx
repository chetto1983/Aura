import type { ReactNode } from 'react';
import { Spinner } from '@/components/Spinner';
import { Button } from '@/components/ui/button';

// The box at the top of a page whose subject is off, or cannot work here: one sentence, and the
// button that does something about it.

export function SettingsNotice({
  sentence,
  children,
}: {
  readonly sentence: string;
  readonly children?: ReactNode;
}) {
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-lg bg-accent px-4 py-3.5 text-accent-text">
      <p className="min-w-0 flex-[1_1_12rem] text-[1.0325rem] leading-snug">{sentence}</p>
      {children}
    </div>
  );
}

export function NoticeButton({
  busy = false,
  onPress,
  children,
}: {
  readonly busy?: boolean;
  readonly onPress: () => void;
  readonly children: ReactNode;
}) {
  return (
    <Button
      type="button"
      disabled={busy}
      aria-busy={busy || undefined}
      onClick={onPress}
      className="rounded-full bg-accent-text px-5 text-bg hover:bg-accent-text hover:opacity-90"
    >
      {busy ? <Spinner /> : null}
      {children}
    </Button>
  );
}
