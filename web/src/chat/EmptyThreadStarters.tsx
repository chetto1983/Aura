import { useTranslation } from 'react-i18next';
import { Clock, File, Search, SquareCheck } from 'lucide-react';
import { Item, ItemContent, ItemMedia, ItemTitle } from '@/components/ui/item';

const STARTERS = [
  ['research', Search],
  ['file', File],
  ['artifact', SquareCheck],
  ['automation', Clock],
] as const;

export function EmptyThreadStarters({
  onRequestDraftPrompt,
}: {
  readonly onRequestDraftPrompt: (text: string) => void;
}) {
  const { t } = useTranslation();

  return (
    <div
      role="group"
      aria-label={t('chat.empty.suggestionsLabel')}
      className="mt-2 flex w-full max-w-[42.5rem] flex-col gap-0.5"
    >
      {STARTERS.map(([starter, Icon]) => (
        <Item key={starter} asChild className="min-h-[52px] rounded-xl px-1.5 hover:bg-surface-2">
          <button
            type="button"
            onClick={() => {
              onRequestDraftPrompt(t(`chat.empty.thread.starters.${starter}.body`));
            }}
          >
            <ItemMedia className="text-text-faint">
              <Icon aria-hidden="true" />
            </ItemMedia>
            <ItemContent>
              <ItemTitle>{t(`chat.empty.thread.starters.${starter}.label`)}</ItemTitle>
            </ItemContent>
          </button>
        </Item>
      ))}
    </div>
  );
}
