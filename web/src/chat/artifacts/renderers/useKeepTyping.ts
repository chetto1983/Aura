import { useCallback, useEffect, useRef, type RefObject } from 'react';
import { isTypingTarget } from '@/lib/shortcuts';

/**
 * A Craft app takes the keyboard by itself when it has started, some seconds after the page: a
 * person typing in a field beside it went on typing in the file. useKeepTyping gives the keyboard
 * back to that field, unless the person went to the app, with a press in it or with Tab. The frame
 * is same-origin, so its presses can be heard: call what it returns when the frame has loaded.
 */
export function useKeepTyping(frame: RefObject<HTMLIFrameElement | null>): () => void {
  // Whether the person's last act on the page leads into the app.
  const going = useRef(false);
  useEffect(() => {
    const typingIn = (target: EventTarget | null) =>
      target instanceof HTMLElement && isTypingTarget(target) ? target : null;
    // The page is there before the app's code: a person can already be in a field.
    let field = typingIn(document.activeElement);
    const onFocus = ({ target }: FocusEvent) => {
      going.current = false;
      field = typingIn(target);
    };
    const onKey = ({ key }: KeyboardEvent) => {
      going.current = key === 'Tab';
    };
    // The one event the page gets when the focus enters a frame.
    const onBlur = () => {
      if (document.activeElement !== frame.current || going.current) return;
      // Not during the event: the browser gives the frame the keyboard after it, and a field alone
      // would only look focused, with the letters still going to the app.
      setTimeout(() => {
        if (!field?.isConnected || going.current) return;
        window.focus();
        field.focus();
      });
    };
    document.addEventListener('focusin', onFocus);
    document.addEventListener('keydown', onKey, true);
    window.addEventListener('blur', onBlur);
    return () => {
      document.removeEventListener('focusin', onFocus);
      document.removeEventListener('keydown', onKey, true);
      window.removeEventListener('blur', onBlur);
    };
  }, [frame]);
  return useCallback(() => {
    frame.current?.contentWindow?.addEventListener(
      'pointerdown',
      () => {
        going.current = true;
      },
      true,
    );
  }, [frame]);
}
