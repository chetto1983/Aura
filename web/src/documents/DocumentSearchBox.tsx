import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Input } from '@/components/ui/input';
import { ariaKeys } from '@/lib/shortcuts';

/**
 * The library's search box. It keeps its own text, and hands each change on to the route. Bound
 * to the route directly, it lost keys: the route updates in a transition, and a key that came
 * before the commit was overwritten by the old value (measured 2026-12-05: Playwright typing at
 * machine speed kept only some of the letters). The route's value replaces the text only while
 * the box has no focus, when the search changed elsewhere: a cleared filter, a saved view, the
 * back button.
 */
export function DocumentSearchBox({
  value,
  onSearch,
}: {
  readonly value: string;
  readonly onSearch: (search: string) => void;
}) {
  const { t } = useTranslation();
  const [text, setText] = useState(value);
  const [shown, setShown] = useState(value);
  const [typing, setTyping] = useState(false);
  if (value !== shown) {
    setShown(value);
    if (!typing) setText(value);
  }
  return (
    <Input
      type="search"
      data-document-search
      aria-keyshortcuts={ariaKeys('documents.list', 'search')}
      aria-label={t('documents.workspace.search')}
      placeholder={t('documents.workspace.search')}
      className="min-w-48 flex-[1_1_16rem]"
      value={text}
      onFocus={() => {
        setTyping(true);
      }}
      onBlur={() => {
        setTyping(false);
      }}
      onChange={(event) => {
        setText(event.target.value);
        onSearch(event.target.value);
      }}
    />
  );
}
