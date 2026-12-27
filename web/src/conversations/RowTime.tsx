import { useTranslation } from 'react-i18next';
import { ago } from './ago';

/**
 * A row's time of last use: in sight only under a pointer or the focus, so a phone shows none,
 * with the full time for a screen reader in the element the row names as its description.
 */
export function RowTime({ at, id }: { readonly at: string; readonly id: string }) {
  const { t, i18n } = useTranslation();
  const short = ago(at, i18n.language, t('conversations.justNow'));
  if (short === '') return null;
  return (
    <>
      <span
        aria-hidden="true"
        className="hidden shrink-0 text-[0.75rem] font-normal text-text-faint pointer-fine:group-focus-within:inline pointer-fine:group-hover:inline"
      >
        {short}
      </span>
      <span id={id} className="sr-only">
        {new Intl.DateTimeFormat(i18n.language, { dateStyle: 'full', timeStyle: 'short' }).format(
          new Date(at),
        )}
      </span>
    </>
  );
}
