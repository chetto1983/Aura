import { createContext, useCallback, useContext, useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Building2, CalendarClock, UserRound } from 'lucide-react';
import {
  Kanban,
  Willow,
  WillowDark,
  type FilterPredicate,
  type KanbanCard,
  type KanbanInstanceApi,
} from '@svar-ui/react-kanban';
import { Locale } from '@svar-ui/react-core';
import { useTranslation } from 'react-i18next';
import '@/styles/svarWidgets';
import { fetchPipelineTotals, moveDeal, type CRMOption } from './crmApi';
import {
  crmErrorText,
  dealCard,
  formatAmount,
  guardPipeline,
  NO_STAGE,
  stageColumns,
  type DealCard,
} from './crmModel';
import { CRMPipelineEnd, CRMStageFailed } from './CRMPipelineEnd';
import { keepsColumn, PipelinePaging, refreshAfterMove, useStageDeals } from './useStageDeals';
import { useCRMCurrency } from './useCRMCurrency';
import { useStageColors } from './useStageColors';
import { boardWords } from '@/board/boardLocale';
import { useWideView } from '@/documents/useWideView';
import { useNow } from '@/lib/useNow';
import { useThemeMode } from '@/theme/useThemeMode';
import { formatDay, localDay } from '@/lib/day';

const MINUTE_MS = 60_000;

/** The board filters nothing. A stable Map: the widget's default is a new one on each render,
 * which re-projects every card on each of the parent's renders (the minute tick included). */
const NO_FILTERS = new Map<string, FilterPredicate>();

/** No virtualizeCards: a column holds only the pages scrolled to, and measured live (2026-12-06)
 * the virtualized column looped at its end, 11 and 17 cards drawn on alternate frames, because a
 * deal card's height varies with what it shows. */
const SIDE_BY_SIDE = { fixedColumnWidth: true };
/** On a phone the stages are stacked in one vertical scroll, where a swipe on a deal scrolls
 * instead of dragging it; a deal changes stage from its form there (BoardWorkspace.tsx). */
const STACKED = { layout: 'stack' } as const;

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
  const currency = useCRMCurrency('opportunities', 'amount');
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
          {formatAmount(card.amount, i18n.language, currency)}
        </span>
      </div>
      {card.company !== '' && (
        <span className="flex min-w-0 items-center gap-1.5 text-xs text-text-muted">
          <Building2 aria-hidden="true" className="size-3.5 shrink-0" />
          <span className="truncate">{card.company}</span>
        </span>
      )}
      {/* The contact and the close date each have a line: sharing one, the contact was cut to
          nine letters (UI audit 2026-12-08, H4). */}
      {card.contact !== '' && (
        <span className="flex min-w-0 items-center gap-1.5 text-xs text-text-muted">
          <UserRound aria-hidden="true" className="size-3.5 shrink-0" />
          <span className="truncate">{card.contact}</span>
        </span>
      )}
      {card.closeDate !== '' && (
        <span
          className={`flex items-center gap-1.5 text-xs whitespace-nowrap ${overdue ? 'font-medium text-danger' : 'text-text-muted'}`}
        >
          <CalendarClock aria-hidden="true" className="size-3.5 shrink-0" />
          {formatDay(card.closeDate, i18n.language)}
        </span>
      )}
    </button>
  );
}

interface Props {
  readonly stages: readonly CRMOption[];
  readonly onOpen: (id: string) => void;
}

/** The deals by stage: SVAR Kanban, each stage read by pages as its column scrolls, with its
 * count and total from Relaticle in its header. A deal dropped on another stage moves there, and
 * only its stage is written. */
export function CRMPipeline({ stages, onOpen }: Props) {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const Theme = useThemeMode() === 'light' ? Willow : WillowDark;
  const [moveError, setMoveError] = useState<unknown>(null);
  // A refused move leaves the CRM's data as it was, so the refetch hands the widget the same
  // cards and it keeps the card where it was dropped: a refusal remounts the board instead.
  const [refusals, setRefusals] = useState(0);
  // Each page read hands the widget new columns, which would open every closed stage again.
  const [closed, setClosed] = useState<ReadonlySet<string>>(new Set());
  const wide = useWideView();
  const totals = useQuery({
    queryKey: ['crm', 'opportunities', 'pipeline'],
    queryFn: fetchPipelineTotals,
    retry: false,
  });
  const stageColors = useStageColors();
  const stageIds = useMemo(() => stages.map((stage) => stage.id), [stages]);
  const currency = useCRMCurrency('opportunities', 'amount');
  const deals = useStageDeals(stageIds);
  const { loadMore, retry } = deals;
  const paging = useMemo(() => ({ loadMore, retry }), [loadMore, retry]);
  const cards = useMemo(() => deals.records.map(dealCard), [deals.records]);
  const columns = useMemo(
    () =>
      stageColumns(
        stages,
        cards,
        (count, amount) =>
          t('crm.pipeline.summary', {
            count,
            amount: formatAmount(amount, i18n.language, currency),
          }),
        t('crm.pipeline.noStage'),
        totals.data?.rows,
        keepsColumn(deals.paging[NO_STAGE]),
      ).map((column) => ({
        ...column,
        ...deals.paging[column.id],
        css: stageColors.get(String(column.id)) ?? '',
        collapsed: closed.has(String(column.id)),
      })),
    [stages, cards, t, i18n.language, currency, totals.data, deals.paging, stageColors, closed],
  );
  const unseen = wide
    ? []
    : [...stages, { id: NO_STAGE, label: t('crm.pipeline.noStage') }].filter(
        ({ id }) => deals.paging[id]?.failed === true && !cards.some((card) => card.column === id),
      );
  // The stack leaves out every stage without deals: with none at all it draws nothing.
  const empty =
    !wide && cards.length === 0 && !Object.values(deals.paging).some((page) => keepsColumn(page));
  const today = localDay(useNow(MINUTE_MS));
  const deal = useMemo(() => ({ today, open: onOpen }), [today, onOpen]);

  const init = useCallback(
    (kanban: KanbanInstanceApi) => {
      kanban.on('update-column', ({ id, column }) => {
        if (column.collapsed === undefined) return;
        const stage = String(id);
        const close = column.collapsed;
        setClosed((current) => {
          const next = new Set(current);
          if (close) next.add(stage);
          else next.delete(stage);
          return next;
        });
      });
      guardPipeline(kanban, (id, stage) => {
        setMoveError(null);
        moveDeal(id, stage)
          .catch((error: unknown) => {
            setMoveError(error);
            setRefusals((n) => n + 1);
          })
          .finally(() => {
            void refreshAfterMove(queryClient);
          });
      });
    },
    [queryClient],
  );

  if (deals.error !== null)
    return (
      <p role="alert" className="px-3 py-2 text-sm text-danger">
        {crmErrorText(deals.error, t)}
      </p>
    );
  if (deals.pending)
    return (
      <p role="status" className="grid flex-1 place-items-center text-sm text-text-muted">
        {t('crm.loading')}
      </p>
    );
  return (
    <div className="aura-crm-pipeline flex min-h-0 min-w-0 flex-1 flex-col">
      {moveError !== null && (
        <p role="alert" className="px-3 py-2 text-sm text-danger">
          {t('crm.pipeline.moveFailed', { message: crmErrorText(moveError, t) })}
        </p>
      )}
      {unseen.map(({ id, label }) => (
        <CRMStageFailed
          key={id}
          name={label}
          onRetry={() => {
            retry(id);
          }}
        />
      ))}
      <div className="relative min-h-0 min-w-0 flex-1 [&>*]:h-full">
        {empty && (
          <p
            role="status"
            className="pointer-events-none absolute inset-0 z-10 grid place-items-center text-sm text-text-muted"
          >
            {t('crm.empty')}
          </p>
        )}
        <Theme fonts={false}>
          <Locale words={boardWords(i18n.language)}>
            <DealContext.Provider value={deal}>
              <PipelinePaging.Provider value={paging}>
                <Kanban
                  key={refusals}
                  cards={cards}
                  columns={columns}
                  filters={NO_FILTERS}
                  cardContent={DealCardContent}
                  cardListEnd={CRMPipelineEnd}
                  render={wide ? SIDE_BY_SIDE : STACKED}
                  init={init}
                />
              </PipelinePaging.Provider>
            </DealContext.Provider>
          </Locale>
        </Theme>
      </div>
    </div>
  );
}
