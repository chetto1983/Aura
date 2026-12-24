import type { ComponentProps } from 'react';
import { usePhoneShell } from './breakpoints';

/** The heading a page opens with. On a phone the bar above it has the page's one `h1`. */
export function PageHeading(props: ComponentProps<'h1'>) {
  const Heading = usePhoneShell() ? 'h2' : 'h1';
  return <Heading {...props} />;
}
