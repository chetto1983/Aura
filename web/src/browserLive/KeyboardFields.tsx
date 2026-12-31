import type { InputHTMLAttributes, RefObject } from 'react';
import { useTranslation } from 'react-i18next';

/**
 * The hidden fields a phone's keyboard writes in (useSoftKeyboard.ts). They are disabled until a tap
 * or the button needs one, and again once it loses the focus: nothing else can bring a keyboard over
 * the page.
 *
 * A password has a field of its own, of its own type: with any other the keyboard would show in its
 * suggestions what is typed, and learn it. It calls itself a one-time code because the phone's
 * password manager goes by the address, which is Aura's: it would offer the person's Aura password
 * to another site, and keep the other site's as Aura's. The other has no `autocomplete`: "off" would
 * take the suggestions away (ImeUtils.java, AUTOCOMPLETE_OFF), and without a name or a form nothing
 * typed in it is kept.
 */
export function KeyboardFields({
  text,
  password,
  events,
  top,
}: {
  readonly text: RefObject<HTMLInputElement | null>;
  readonly password: RefObject<HTMLInputElement | null>;
  readonly events: InputHTMLAttributes<HTMLInputElement>;
  readonly top: number;
}) {
  const { t } = useTranslation();
  const hidden = {
    ...events,
    disabled: true,
    tabIndex: -1,
    'aria-label': t('browserLive.typeHere'),
    autoCapitalize: 'off',
    autoCorrect: 'off',
    spellCheck: false,
    style: { top },
    className: 'pointer-events-none absolute left-0 h-px w-full text-[1.0625rem] opacity-0',
  };
  return (
    <>
      <input ref={text} type="text" {...hidden} />
      <input ref={password} type="password" autoComplete="one-time-code" {...hidden} />
    </>
  );
}
