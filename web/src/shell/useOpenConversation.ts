import { useEffect, useState } from 'react';
import { useLocation, useParams } from 'react-router';
import { isMailAddress } from './useMailPage';
import { isDocumentsAddress } from './useRoutedSurface';

const OPEN_KEY = 'aura.shell.conversation.';

export function conversationAddress(conversationId: string): string {
  return conversationId === '' ? '/' : `/c/${encodeURIComponent(conversationId)}`;
}

function rememberedConversation(identityId: string): string {
  try {
    return localStorage.getItem(OPEN_KEY + identityId) ?? '';
  } catch {
    return '';
  }
}

function rememberConversation(identityId: string, conversationId: string): void {
  try {
    if (conversationId === '') localStorage.removeItem(OPEN_KEY + identityId);
    else localStorage.setItem(OPEN_KEY + identityId, conversationId);
  } catch {
    // Storage is optional: Aura opened on a mail page then starts from a new chat.
  }
}

/**
 * The open conversation, '' for a new chat. The address names it, except in Documenti and on a page
 * of the mail client: those keep the one that was open. Aura opened there, as a tapped mail
 * notification does, takes the one open last. `onMove` runs when the address moves it.
 */
export function useOpenConversation(identityId: string, onMove: () => void) {
  const { id } = useParams<{ id: string }>();
  const { pathname } = useLocation();
  const elsewhere = isDocumentsAddress(pathname) || isMailAddress(pathname);
  const [openId, setOpenId] = useState(() =>
    elsewhere ? rememberedConversation(identityId) : (id ?? ''),
  );
  const [lastNamed, setLastNamed] = useState(openId);
  const named = elsewhere ? lastNamed : (id ?? '');
  if (named !== lastNamed) {
    setLastNamed(named);
    if (named !== openId) {
      setOpenId(named);
      onMove();
    }
  }
  useEffect(() => {
    rememberConversation(identityId, openId);
  }, [identityId, openId]);
  return [openId, setOpenId] as const;
}
