import type { TFunction } from 'i18next';

/** What stands on an open document and is not saved. */
export interface Unsaved {
  readonly fields: boolean;
  readonly title: boolean;
  readonly note: boolean;
  readonly file: boolean;
}

/** What asks: leaving the page, "Va bene, avanti", which saves the fields and the title, or "Salva"
 * with a new title, which takes the file away from the editor open on it. */
export type WayOn = 'leave' | 'next' | 'save';

/** questionWords names what would be lost, and what would be saved, before the person says yes. */
export function questionWords(
  t: TFunction,
  language: string,
  way: WayOn,
  unsaved: Unsaved,
  busy: boolean,
) {
  const list = (names: readonly (keyof Unsaved)[]) =>
    new Intl.ListFormat(language).format(
      names.filter((name) => unsaved[name]).map((name) => t(`documents.detail.unsaved.${name}`)),
    );
  if (way === 'leave')
    return {
      title: t('documents.detail.unsavedTitle'),
      body: busy
        ? t('documents.detail.unsaved.busy')
        : t('documents.detail.unsaved.leave', { lost: list(['fields', 'title', 'note', 'file']) }),
      yes: t('documents.detail.discard'),
    };
  const saved = list(['fields', 'title']);
  const lost = list(way === 'next' ? ['note', 'file'] : ['file']);
  const saving = saved === '' ? 'next' : 'nextSaving';
  return {
    title: t(`documents.detail.unsaved.${way}Title`),
    body: t(`documents.detail.unsaved.${way === 'next' ? saving : 'save'}`, { saved, lost }),
    yes: t('documents.detail.unsaved.goOn'),
  };
}
