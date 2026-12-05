import { createContext, useCallback, useContext, useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Building2, CalendarClock, UserRound } from 'lucide-react';
import {
  Kanban,
  Willow,
  WillowDark,
  type KanbanCard,
  type KanbanInstanceApi,
} from '@svar-ui/react-kanban';
import { Locale } from '@svar-ui/react-core';
import { useTranslation } from 'react-i18next';
import '@/styles/svarWidgets';
import { fetchPipelineTotals, moveDeal, type CRMOption, type CRMRecord } from './crmApi';
import {
  crmErrorText,
  dealCard,
  formatAmount,
  formatDay,
  guardPipeline,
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
        <span className="flex min-w-0 items-center gap-1.5 text-xs text-text-muted">
          <Building2 aria-hidden="true" className="size-3.5 shrink-0" />
          <span className="truncate">{card.company}</span>
        </span>
      )}
      <div className="flex items-center justify-between gap-2 text-xs text-text-muted">
        {card.contact !== '' ? (
          <span className="flex min-w-0 items-center gap-1.5">
            <UserRound aria-hidden="true" className="size-3.5 shrink-0" />
            <span className="truncate">{card.contact}</span>
          </span>
        ) : (
          <span />
        )}
        {card.closeDate !== '' && (
          <span
            className={`flex shrink-0 items-center gap-1 whitespace-nowrap ${overdue ? 'font-medium text-danger' : ''}`}
          >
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

/** The deals by stage: SVAR Kanban, with each column's count and total from Relaticle in its
 * header. A deal dropped on another stage moves there, and only its stage is written. */
export function CRMPipeline({ stages, deals, onOpen }: Props) {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const Theme = useThemeMode() === 'light' ? Willow : WillowDark;
  const [moveError, setMoveError] = useState<unknown>(null);
  // A refused move leaves the CRM's data as it was, so the refetch hands the widget the same
  // cards and it keeps the card where it was dropped: a refusal remounts the board instead.
  const [refusals, setRefusals] = useState(0);
  const totals = useQuery({
    queryKey: ['crm', 'opportunities', 'pipeline'],
    queryFn: fetchPipelineTotals,
    retry: false,
  });
  const cards = useMemo(() => deals.map(dealCard), [deals]);
  const columns = useMemo(
    () =>
      stageColumns(
        stages,
        cards,
        (count, amount) =>
          t('crm.pipeline.summary', { count, amount: formatAmount(amount, i18n.language) }),
        t('crm.pipeline.noStage'),
        totals.data?.rows,
      ),
    [stages, cards, t, i18n.language, totals.data],
  );
  const today = localDay(useNow(MINUTE_MS));
  const deal = useMemo(() => ({ today, open: onOpen }), [today, onOpen]);

  const init = useCallback(
    (kanban: KanbanInstanceApi) => {
      guardPipeline(kanban, (id, stage) => {
        setMoveError(null);
        moveDeal(id, stage)
          .catch((error: unknown) => {
            setMoveError(error);
            setRefusals((n) => n + 1);
          })
          .finally(() => {
            void queryClient.invalidateQueries({ queryKey: ['crm'] });
          });
      });
    },
    [queryClient],
  );

  return (
    <div className="aura-crm-pipeline flex min-h-0 min-w-0 flex-1 flex-col">
      {moveError !== null && (
        <p role="alert" className="px-3 py-2 text-sm text-danger">
          {t('crm.pipeline.moveFailed', { message: crmErrorText(moveError, t) })}
        </p>
      )}
      <div className="min-h-0 min-w-0 flex-1 [&>*]:h-full">
        <Theme fonts={false}>
          <Locale words={boardWords(i18n.language)}>
            <DealContext.Provider value={deal}>
              <Kanban
                key={refusals}
                cards={cards}
                columns={columns}
                cardContent={DealCardContent}
                render={{ fixedColumnWidth: true }}
                init={init}
              />
            </DealContext.Provider>
          </Locale>
        </Theme>
      </div>
    </div>
  );
}
