import { useCallback, useState } from 'react';
import { createPortal } from 'react-dom';
import { RuntimeFooter, type RuntimeFooterProps } from '../chat/RuntimeFooter';
import type { SurfaceIntent } from './modes';

type LineProps = Pick<RuntimeFooterProps, 'usageState' | 'conversationId'> & {
  readonly sessionBaseline?: RuntimeFooterProps['sessionBaseline'] | undefined;
  readonly windowTokens: number | undefined;
};

/**
 * Where the cost and context line goes: at the page's bottom edge on a desktop (`dock`), in Aura's
 * panel on a phone (`phone.footer`), both on the chat only, where the run's figures arrive.
 *
 * The line adds each turn to the session's totals as it settles: one mounted with the phone's panel
 * would have missed the turns, or count the last one twice. So a phone keeps it mounted while a
 * conversation is open (`mounted`, rendered once) and the open panel borrows its node.
 */
export function useRuntimeLine(
  surface: SurfaceIntent,
  phone: boolean,
  { windowTokens, sessionBaseline, ...props }: LineProps,
) {
  const [host] = useState(() => document.createElement('div'));
  const adopt = useCallback(
    (slot: HTMLDivElement | null) => {
      slot?.appendChild(host);
    },
    [host],
  );
  const line = (
    <RuntimeFooter
      {...props}
      compact={phone}
      {...(windowTokens !== undefined ? { windowTokens } : {})}
      {...(sessionBaseline !== undefined ? { sessionBaseline } : {})}
    />
  );
  const chat = surface === 'chat';
  const kept = phone && props.conversationId !== '';
  return {
    dock: chat && !phone ? line : null,
    mounted: createPortal(kept ? line : null, host),
    phone: phone ? { footer: kept && chat ? <div ref={adopt} /> : null } : undefined,
  };
}
