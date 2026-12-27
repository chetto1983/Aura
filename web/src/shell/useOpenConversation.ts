import { useEffect, useState } from 'react';
import { useLocation, useParams } from 'react-router';
import { HttpError } from '../api/json';
import { useConversation } from '../conversations/useConversations';
import { isMailAddress } from './useMailPage';
import { isDocumentsAddress } from './useRoutedSurface';

const OPEN_KEY = 'aura.shell.conversation.';

export const NEW_CHAT_ADDRESS = '/new';

// The open chat is named by where it is, not by the main chat's id: `/` is it before the list
// has said which it is. No id is '/'.
const MAIN = '/';

/** `/` for the main chat, `/new` for the empty page of `+` (''), `/c/<id>` for any other. */
export function conversationAddress(conversationId: string, mainId?: string): string {
  if (conversationId === '') return NEW_CHAT_ADDRESS;
  if (conversationId === mainId) return '/';
  return `/c/${encodeURIComponent(conversationId)}`;
}

function rememberedConversation(identityId: string): string {
  try {
    return localStorage.getItem(OPEN_KEY + identityId) ?? MAIN;
  } catch {
    return MAIN;
  }
}

function rememberConversation(identityId: string, target: string): void {
  try {
    if (target === MAIN) localStorage.removeItem(OPEN_KEY + identityId);
    else localStorage.setItem(OPEN_KEY + identityId, target);
  } catch {
    // Storage is optional: Aura opened on a mail page then starts from the main chat.
  }
}

/**
 * The open conversation. The address names it, except in Documenti and on a page of the mail
 * client: those keep the one that was open. Aura opened there, as a tapped mail notification does,
 * takes the one open last. `onMove` runs when the address moves it.
 *
 * `openId` is '' for the empty page of `+` and, with `awaitingMain`, for a main chat the list has
 * not named yet. `open('')` opens the empty page.
 */
export function useOpenConversation(
  identityId: string,
  mainId: string | undefined,
  onMove: () => void,
) {
  const { id } = useParams<{ id: string }>();
  const { pathname } = useLocation();
  const elsewhere = isDocumentsAddress(pathname) || isMailAddress(pathname);
  const [remembered] = useState(() => (elsewhere ? rememberedConversation(identityId) : undefined));
  const addressed = pathname === NEW_CHAT_ADDRESS ? '' : (id ?? MAIN);
  const [target, setTarget] = useState(remembered ?? addressed);
  const [lastNamed, setLastNamed] = useState(target);
  const named = elsewhere ? target : addressed;
  if (named !== lastNamed) {
    setLastNamed(named);
    if (named !== target) {
      setTarget(named);
      onMove();
    }
  }
  // A remembered chat may have been deleted from another device since.
  const check = elsewhere && target === remembered && target !== MAIN ? target : '';
  const { error } = useConversation(check);
  if (check !== '' && error instanceof HttpError && error.status === 404) setTarget(MAIN);
  useEffect(() => {
    rememberConversation(identityId, target);
  }, [identityId, target]);

  const openId = target === MAIN ? (mainId ?? '') : target;
  return {
    openId,
    awaitingMain: target === MAIN && mainId === undefined,
    address: target === MAIN ? '/' : conversationAddress(target, mainId),
    open: (conversationId: string) => {
      setTarget(conversationId === mainId ? MAIN : conversationId);
    },
    openMain: () => {
      setTarget(MAIN);
    },
  };
}
