import { useEffect, useRef, useState } from 'react';
import { useLocation } from 'react-router';
import type { SurfaceIntent } from './modes';

/** The cockpit's address of the mail client's page at `/MailClient<path>`: Posta, with the frame on
 * that page. Caddy sends a mail page opened on its own here (caddy/Caddyfile). */
export function mailAddress(path: string): string {
  return `/mail${path}`;
}

const MAIL_ADDRESS = /^\/mail(?=\/|$)/;

export function isMailAddress(pathname: string): boolean {
  return MAIL_ADDRESS.test(pathname);
}

/** A page of the mail client asked for by its address. The nonce opens the same page again. */
export interface MailPage {
  readonly src: string;
  readonly nonce: number;
}

/** Shows Posta on the page a `/mail` address names, then gives the entry the address `returnTo`:
 * from there on the mail client moves by itself, inside its frame. */
export function useMailPage(
  returnTo: string,
  setSurface: (
    next: SurfaceIntent,
    path?: string,
    options?: { readonly replace?: boolean },
  ) => void,
  onOpen: () => void,
): MailPage | undefined {
  const { pathname, search, hash } = useLocation();
  const [page, setPage] = useState<MailPage>();
  // The address stays for some renders, while the router replaces it.
  const taken = useRef(false);
  useEffect(() => {
    if (!isMailAddress(pathname)) {
      taken.current = false;
      return;
    }
    if (taken.current) return;
    taken.current = true;
    const src = pathname.replace(MAIL_ADDRESS, '/MailClient') + search + hash;
    setPage((last) => ({ src, nonce: (last?.nonce ?? 0) + 1 }));
    onOpen();
    setSurface('posta', returnTo, { replace: true });
  }, [hash, onOpen, pathname, returnTo, search, setSurface]);
  return page;
}
