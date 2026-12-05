import { createContext, useContext, useMemo } from 'react';
import { Building2, CalendarClock, UserRound } from 'lucide-react';
import { Kanban, Willow, WillowDark, type KanbanCard } from '@svar-ui/react-kanban';
import { Locale } from '@svar-ui/react-core';
import { useTranslation } from 'react-i18next';
import '@/styles/svarWidgets';
import type { CRMOption, CRMRecord } from './crmApi';
import {
  dealCard,
  formatAmount,
  formatDay,
  localDay,
  stageColumns,
  type DealCard,
} from './crmModel';
import { boardWords } from '@/board/boardLocale';
import { useNow } from '@/lib/useNow';
import { useThemeMode } from '@/theme/useThemeMode';

const MINUTE_MS = 60_000;

interface DealContextValue {
  readonly today: string;
  readonly open: (id: string) => void;
}

const DealContext = createContext<DealContextValue>({ today: '', open: () => undefined });

/** A deal on the pipeline: what it is worth, whose it is, and when it should close. A close date
 * already past is in red, on a closed deal too: Relaticle's stage options carry no won or lost
 * meaning the schema exposes (only a colour, in its own database). */
function DealCardContent(props: { readonly card: KanbanCard }) {
  const card = props.card as DealCard;
  const { i18n } = useTranslation();
  const { today, open } = useContext(DealContext);
  const overdue = card.closeDate !== '' && card.closeDate < today;
  return (
    <button
      type="button"
      className="flex w-full flex-col gap-1.5 p-2.5 text-left text-sm"
      onClick={() => {
        open(card.id);
      }}
    >
      <div className="flex items-start justify-between gap-2">
        <span className="font-medium leading-snug text-text">{card.label}</span>
        <span className="shrink-0 font-semibold tabular-nums text-text">
          {formatAmount(card.amount, i18n.language)}
        </span>
      </div>
      {card.company !== '' && (
        <span className="flex items-center gap-1.5 text-xs text-text-muted">
          <Building2 aria-hidden="true" className="size-3.5" />
          {card.company}
        </span>
      )}
      <div className="flex items-center justify-between gap-2 text-xs text-text-muted">
        {card.contact !== '' ? (
          <span className="flex items-center gap-1.5">
            <UserRound aria-hidden="true" className="size-3.5" />
            {card.contact}
          </span>
        ) : (
          <span />
        )}
        {card.closeDate !== '' && (
          <span className={`flex items-center gap-1 ${overdue ? 'font-medium text-danger' : ''}`}>
            <CalendarClock aria-hidden="true" className="size-3.5" />
            {formatDay(card.closeDate, i18n.language)}
          </span>
        )}
      </div>
    </button>
  );
}

interface Props {
  readonly stages: readonly CRMOption[];
  readonly deals: readonly CRMRecord[];
  readonly onOpen: (id: string) => void;
}

/** The deals by stage: SVAR Kanban, read only in this plan's first task, with each column's count
 * and total in its header. */
export function CRMPipeline({ stages, deals, onOpen }: Props) {
  const { t, i18n } = useTranslation();
  const Theme = useThemeMode() === 'light' ? Willow : WillowDark;
  const cards = useMemo(() => deals.map(dealCard), [deals]);
  const columns = useMemo(
    () =>
      stageColumns(
        stages,
        cards,
        (count, amount) =>
          t('crm.pipeline.summary', { count, amount: formatAmount(amount, i18n.language) }),
        t('crm.pipeline.noStage'),
      ),
    [stages, cards, t, i18n.language],
  );
  const today = localDay(useNow(MINUTE_MS));
  const deal = useMemo(() => ({ today, open: onOpen }), [today, onOpen]);
  return (
    <div className="aura-crm-pipeline min-h-0 min-w-0 flex-1 [&>*]:h-full">
      <Theme fonts={false}>
        <Locale words={boardWords(i18n.language)}>
          <DealContext.Provider value={deal}>
            <Kanban
              cards={cards}
              columns={columns}
              readonly={true}
              cardContent={DealCardContent}
              render={{ fixedColumnWidth: true }}
            />
          </DealContext.Provider>
        </Locale>
      </Theme>
    </div>
  );
}
