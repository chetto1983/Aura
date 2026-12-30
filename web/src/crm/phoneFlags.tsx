import { createElement, type ComponentType, type SVGProps } from 'react';
import * as flags from 'country-flag-icons/react/3x2';

// Every flag, in one chunk of its own: CRMPhoneCountry.tsx loads it when a phone field is shown.
const BY_CODE = flags as unknown as Readonly<
  Record<string, ComponentType<SVGProps<SVGSVGElement>> | undefined>
>;

export default function Flags({ code }: { readonly code: string }) {
  const flag = BY_CODE[code];
  return flag === undefined ? null : createElement(flag, { className: 'size-full' });
}
