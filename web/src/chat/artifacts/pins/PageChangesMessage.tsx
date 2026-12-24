import { useTranslation } from 'react-i18next';
import { PinNumber } from './ChangeCard';
import type { PageChanges } from './readPageChanges';
import { targetName } from './targetName';

/** The changes a person asked for in a page, as their message in the chat. */
export function PageChangesMessage({ fileName, changes }: PageChanges) {
  const { t } = useTranslation();
  return (
    <div className="text-base leading-relaxed text-text [overflow-wrap:anywhere]">
      <p>{t('artifacts.pins.sent', { name: fileName })}</p>
      <ul className="mt-2 flex flex-col gap-2">
        {changes.map((change, index) => (
          <li key={index} className="flex gap-2">
            {change.n === null ? null : <PinNumber n={change.n} />}
            <span className="min-w-0">
              <span className="block text-sm text-text-muted">
                {change.target === null
                  ? t('artifacts.pins.kind.page')
                  : targetName(change.target, t)}
              </span>
              <span className="whitespace-pre-wrap">{change.note}</span>
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}
