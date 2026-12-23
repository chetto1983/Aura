import { type ComponentProps } from 'react';
import { Slot } from '@radix-ui/react-slot';
import { cn } from '@/lib/utils';

// shadcn's item (registry new-york-v4, taken 2026-12-23) on Aura tokens, with the parts the
// settings' rows use. They are spans because the row itself is often a button or a label.

export function Item({
  className,
  asChild = false,
  ...props
}: ComponentProps<'div'> & { readonly asChild?: boolean }) {
  const Comp = asChild ? Slot : 'div';
  return (
    <Comp
      data-slot="item"
      className={cn(
        'flex min-h-[56px] w-full items-center gap-3.5 px-4 py-2.5 text-left text-[1.0325rem] leading-snug text-text outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset',
        className,
      )}
      {...props}
    />
  );
}

export function ItemMedia({ className, ...props }: ComponentProps<'span'>) {
  return (
    <span
      data-slot="item-media"
      className={cn(
        'flex shrink-0 items-center justify-center text-text-muted [&_svg]:pointer-events-none [&_svg]:size-6',
        className,
      )}
      {...props}
    />
  );
}

export function ItemContent({ className, ...props }: ComponentProps<'span'>) {
  return (
    <span
      data-slot="item-content"
      className={cn('flex min-w-0 flex-1 flex-col', className)}
      {...props}
    />
  );
}

export function ItemTitle({ className, ...props }: ComponentProps<'span'>) {
  return <span data-slot="item-title" className={cn('break-words', className)} {...props} />;
}

export function ItemDescription({ className, ...props }: ComponentProps<'span'>) {
  return (
    <span
      data-slot="item-description"
      className={cn('text-[0.9rem] leading-snug text-text-faint', className)}
      {...props}
    />
  );
}

export function ItemActions({ className, ...props }: ComponentProps<'span'>) {
  return (
    <span
      data-slot="item-actions"
      className={cn('flex shrink-0 items-center gap-2', className)}
      {...props}
    />
  );
}
