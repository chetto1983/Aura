import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Input } from '@/components/ui/input';
import { ariaKeys } from '@/lib/shortcuts';

/**
 * The library's search box. It keeps its own text, and hands each change on to the route. Bound
 * to the route directly, it lost keys: the route updates in a transition, and a key that came
 * before the commit was overwritten by the old value (measured 2026-12-05: Playwright typing at
 * machine speed kept only some of the letters). The box remembers what it sent and the route has
 * not shown yet: a route value among those is its own, late; any other changed elsewhere, through
 * a cleared filter, a saved view or the back button, and replaces the text.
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
  const [sent, setSent] = useState<readonly string[]>([]);
  if (value !== shown) {
    setShown(value);
    const own = sent.indexOf(value);
    setSent(own < 0 ? [] : sent.slice(own + 1));
    if (own < 0) setText(value);
  }
  return (
    <Input
      type="search"
      data-document-search
      aria-keyshortcuts={ariaKeys('documents.list', 'search')}
      aria-label={t('documents.workspace.search')}
      placeholder={t('documents.workspace.search')}
      className="min-w-48 flex-[1_1_16rem] rounded-full bg-surface px-4"
      value={text}
      onChange={(event) => {
        const next = event.target.value;
        setText(next);
        setSent((pending) => [...pending, next]);
        onSearch(next);
      }}
    />
  );
}
