// A message's actions are pictures: their words name them for a screen reader and on hover.

export const ACTION_ICON = {
  'aria-hidden': true,
  focusable: false,
  className: 'size-4',
} as const;

const ACTION_CLASS =
  'inline-flex min-h-[44px] min-w-[44px] items-center justify-center rounded-[var(--radius-sm)] text-text-muted outline-none hover:text-text focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent';

export const actionProps = (label: string) => ({
  'aria-label': label,
  title: label,
  'data-required-touch-target': true,
  className: ACTION_CLASS,
});
