import { useCallback, useId, useMemo, useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ChevronDown, Columns3, Plus, SlidersHorizontal } from 'lucide-react';
import {
  CardActionMenu,
  Editor,
  getEditorItems,
  Kanban,
  Willow,
  WillowDark,
  type CardShape,
  type FilterPredicate,
  type KanbanCard,
  type KanbanInstanceApi,
} from '@svar-ui/react-kanban';
import { Locale } from '@svar-ui/react-core';
import { useTranslation } from 'react-i18next';
import '@/styles/svarWidgets';
import {
  BOARD_QUERY_KEY,
  createBoardProvider,
  withDates,
  type BoardFilters,
  type BoardView,
} from './boardApi';
import { BoardCardContent } from './BoardCardContent';
import { BoardCardContext } from './boardCardContext';
import { BoardColumnsDialog } from './BoardColumnsDialog';
import { BoardViewsBar } from './BoardViewsBar';
import {
  boardTags,
  cardMenu,
  filterPredicate,
  menuColumn,
  overLimitCss,
  widgetColumn,
} from './boardModel';
import { boardWords } from './boardLocale';
import { TagsEditorItem } from './TagsEditorItem';
import {
  useBoardData,
  useBoardViews,
  useDeleteView,
  useSaveColumns,
  useSaveView,
} from './useBoard';
import { useShownCards } from './useShownCards';
import { useEditorCloseRequest } from './useEditorCloseRequest';
import { fetchSchedulerTasks } from '@/governance/governanceApi';
import { SCHEDULER_QUERY_KEY } from '@/governance/useSchedulerMutations';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';
import { HttpError } from '@/api/json';
import { useWideView } from '@/documents/useWideView';
import { usePhoneShell } from '@/shell/breakpoints';
import { useNow } from '@/lib/useNow';
import { useThemeMode } from '@/theme/useThemeMode';
import './board.css';

/** What the widget's card menu hands to onClick, which its types leave as any. */
interface CardMenuClick {
  readonly action?: { readonly id?: unknown } | null;
  readonly context: KanbanCard;
}

interface BoardWorkspaceProps {
  /** Opens the card's conversation, or starts one with draft in the composer when it has none. */
  readonly onDiscuss: (conversationId: string, draft: string) => void;
}

// The card flags that matter with a custom template: the menu, which the template's button
// opens through the CardActionMenu around the board. An identity's board has one user and
// no cover images, so the rest stay off.
const CARD_SHAPE: CardShape = { menu: true };
// Side by side, a card takes every touch for its drag (touch-action: none), so a swipe moved the
// card and never scrolled. SVAR's stack layout is one vertical scroll without a drag, and the
// widget leaves the breakpoint to its host (upstream demos/cases/Responsive.jsx).
const SIDE_BY_SIDE = { fixedColumnWidth: false };
const STACKED = { layout: 'stack' } as const;
const MINUTE_MS = 60_000;
/** A stable Map: the widget's default is a new one on each render, and a new one starts its store
 * over from the cards it was given. */
const NO_FILTERS = new Map<string, FilterPredicate>();

/**
 * The work board IS the component: SVAR React Kanban (MIT) driven by its own RestDataProvider
 * against a mount that speaks its dialect, the way the file manager is. Aura adds the card
 * template, the status check the provider lacks, the confirmation before a delete, the column
 * editor the free edition lacks, and the saved views.
 */
export default function BoardWorkspace({ onDiscuss }: BoardWorkspaceProps) {
  const { t, i18n } = useTranslation();
  const editorItems = useMemo(
    () => [
      ...(
        getEditorItems({
          description: true,
          priority: true,
          progress: true,
          deadline: true,
        }) as Record<string, unknown>[]
      ).map((item) =>
        item.key === 'progress'
          ? {
              ...item,
              step: 0.01,
              labelTemplate: (value: number | undefined) =>
                `${t('board.card.progress')} · ${String(Math.round((value ?? 0) * 100))}%`,
            }
          : item,
      ),
      { comp: TagsEditorItem, key: 'tags', label: 'Tags' },
    ],
    [t],
  );
  const queryClient = useQueryClient();
  const board = useBoardData();
  const views = useBoardViews();
  const saveColumns = useSaveColumns();
  const saveView = useSaveView();
  const deleteView = useDeleteView();
  const [api, setApi] = useState<KanbanInstanceApi | null>(null);
  const [error, setError] = useState('');
  const [filters, setFilters] = useState<BoardFilters>({});
  const [activeViewId, setActiveViewId] = useState('');
  const [controlsOpen, setControlsOpen] = useState(true);
  const [columnsOpen, setColumnsOpen] = useState(false);
  const [pendingDelete, setPendingDelete] = useState<string | null>(null);
  const confirmedDelete = useRef<string | null>(null);
  const controlsId = useId();
  const wide = useWideView();
  // The phone's bar holds the page's title.
  const phone = usePhoneShell();
  const shown = useShownCards(api);
  useEditorCloseRequest(api);
  const now = useNow(MINUTE_MS);

  const errorText = useCallback(
    (code: string) =>
      i18n.t(`board.errors.${code}`, { defaultValue: i18n.t('board.errors.generic') }),
    [i18n],
  );

  // One provider for the component's lifetime: it is an event-bus link, and rebuilding it
  // would re-register its handlers. i18n and the query client are stable, so this is too.
  const provider = useMemo(
    () =>
      createBoardProvider((reason) => {
        if (reason !== undefined) setError(errorText(reason));
        void queryClient.invalidateQueries({ queryKey: BOARD_QUERY_KEY });
      }),
    [errorText, queryClient],
  );

  const cards = useMemo(() => withDates(board.data?.cards ?? []), [board.data?.cards]);
  const columns = useMemo(
    () => (board.data?.columns ?? []).map(widgetColumn),
    [board.data?.columns],
  );
  const tags = useMemo(() => boardTags(cards), [cards]);
  const activeFilterCount = Object.values(filters).filter((value) => value !== undefined).length;
  const linksTasks = cards.some((card) => card.task_id !== undefined);
  const tasks = useQuery({
    queryKey: SCHEDULER_QUERY_KEY,
    queryFn: fetchSchedulerTasks,
    retry: false,
    enabled: linksTasks,
  });
  const cardContext = useMemo(
    () => ({
      taskStatus: (id: string) => tasks.data?.find((task) => task.ID === id)?.Status,
      now: new Date(now),
    }),
    [tasks.data, now],
  );

  const init = useCallback(
    (kanban: KanbanInstanceApi) => {
      kanban.setNext(provider);
      // The widget adds a card as no more than a column (the "+") or a column and an English
      // label (a double click), and the server never merges its answer back. The card gets
      // here the shape the server gives it, so the template and the filters read a whole card,
      // and a title, which the server refuses to go without.
      kanban.intercept('add-card', (ev) => {
        const label = typeof ev.card.label === 'string' ? ev.card.label.trim() : '';
        ev.card = {
          description: '',
          priority: 2,
          progress: 0,
          tags: [],
          source: 'cockpit',
          updated_by: 'operator',
          ...ev.card,
          label: label === '' || label === 'New card' ? i18n.t('board.newCard') : label,
        };
      });
      // The editor's button and the card menu both delete through here, so both ask first.
      kanban.intercept('delete-card', (ev) => {
        if (confirmedDelete.current === String(ev.id)) {
          confirmedDelete.current = null;
          return true;
        }
        setPendingDelete(String(ev.id));
        return false;
      });
      setApi(kanban);
    },
    [i18n, provider],
  );

  const widgetFilters = useMemo(() => {
    const predicate = filterPredicate(filters, new Date(now));
    return predicate === null ? NO_FILTERS : new Map([['view', predicate]]);
  }, [filters, now]);

  const topBar = useMemo(
    () => ({
      items: [
        { comp: 'icon', icon: 'wxi-close', id: 'close' },
        { comp: 'spacer' },
        { comp: 'button', id: 'discuss', text: t('board.editor.discuss') },
        { comp: 'button', id: 'delete', text: t('board.editor.delete'), type: 'danger' },
        { comp: 'button', id: 'save', text: t('board.editor.save'), type: 'primary' },
      ],
    }),
    [t],
  );

  const editorAction = useCallback(
    ({ item }: { item: { id?: string | number } }) => {
      if (api === null) return;
      const { editorData: card } = api.getState() as { editorData?: KanbanCard | null };
      if (card == null) return;
      if (item.id === 'discuss') {
        const conversation = typeof card.conversation_id === 'string' ? card.conversation_id : '';
        // The draft is all the model gets: it names the board, so the model loads `board` rather
        // than searching documents, memory or Linear, and the id and column the card has there.
        const draft = t('board.discussDraft', {
          label: String(card.label ?? ''),
          id: String(card.id),
          column: String(card.column ?? ''),
        });
        onDiscuss(conversation, draft);
      } else if (item.id === 'delete') {
        void api.exec('delete-card', { id: card.id });
      } else if (item.id !== 'save') {
        return;
      }
      void api.exec('select-card', { id: null });
    },
    [api, onDiscuss, t],
  );

  // The stack has neither the "+" of a column's header nor the columns without cards.
  function addCard() {
    const column = board.data?.columns[0]?.id;
    if (api !== null && column !== undefined)
      void api.exec('add-card', { card: { column }, edit: true });
  }

  function moveCard({ action, context }: CardMenuClick) {
    const column = menuColumn(action?.id);
    if (api !== null && column !== null) void api.exec('move-card', { id: context.id, column });
  }

  function selectView(view: BoardView | null) {
    setActiveViewId(view?.id ?? '');
    setFilters(view?.filters ?? {});
  }

  async function storeColumns(next: Parameters<typeof saveColumns.mutateAsync>[0]) {
    try {
      await saveColumns.mutateAsync(next);
      setColumnsOpen(false);
    } catch {
      // The dialog shows the mutation's error and stays open.
    }
  }

  const Theme = useThemeMode() === 'light' ? Willow : WillowDark;
  const loadError = board.isError
    ? errorText(board.error instanceof HttpError ? board.error.reason || 'generic' : 'generic')
    : '';

  return (
    <section
      aria-label={t('board.title')}
      className="relative flex h-full min-h-0 min-w-0 flex-col bg-bg"
    >
      <header
        className={`flex items-center gap-2 px-3 py-2 ${controlsOpen ? '' : 'border-b border-border'}`}
      >
        {phone ? null : <h1 className="text-[15px] font-semibold text-text">{t('board.title')}</h1>}
        <div className="ml-auto flex min-w-0 items-center gap-1">
          {activeFilterCount > 0 && (
            <span
              aria-live="polite"
              aria-label={t('board.filters.active', { count: activeFilterCount })}
              className="shrink-0 rounded-full bg-info/15 px-2 py-1 text-xs font-medium text-info"
            >
              <span className="sm:hidden">{activeFilterCount}</span>
              <span className="hidden sm:inline">
                {t('board.filters.active', { count: activeFilterCount })}
              </span>
            </span>
          )}
          {!wide && (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              aria-label={t('board.newCard')}
              disabled={api === null}
              onClick={addCard}
            >
              <Plus data-icon="inline-start" aria-hidden="true" />
            </Button>
          )}
          <Button
            type="button"
            size="sm"
            variant="ghost"
            aria-label={t('board.columns.edit')}
            disabled={board.data === undefined}
            onClick={() => {
              setColumnsOpen(true);
            }}
          >
            <Columns3 data-icon="inline-start" aria-hidden="true" />
            <span className="hidden sm:inline">{t('board.columns.edit')}</span>
          </Button>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            aria-controls={controlsId}
            aria-expanded={controlsOpen}
            aria-label={t(controlsOpen ? 'board.controls.hide' : 'board.controls.show')}
            onClick={() => {
              setControlsOpen((open) => !open);
            }}
          >
            <SlidersHorizontal data-icon="inline-start" aria-hidden="true" />
            <span className="hidden sm:inline">
              {t(controlsOpen ? 'board.controls.hide' : 'board.controls.show')}
            </span>
            <ChevronDown
              aria-hidden="true"
              className={`transition-transform motion-reduce:transition-none ${controlsOpen ? 'rotate-180' : ''}`}
            />
          </Button>
        </div>
      </header>
      <div id={controlsId} hidden={!controlsOpen} className="aura-part-reveal">
        <BoardViewsBar
          filters={filters}
          onFiltersChange={(next) => {
            setActiveViewId('');
            setFilters(next);
          }}
          tags={tags}
          views={views.data ?? []}
          activeViewId={activeViewId}
          onSelectView={selectView}
          onSaveView={(name) => {
            void saveView.mutateAsync({ name, filters, pinned: false }).then((view) => {
              setActiveViewId(view.id);
            });
          }}
          onTogglePin={(view) => {
            void saveView.mutateAsync({
              name: view.name,
              filters: view.filters,
              pinned: !view.pinned,
            });
          }}
          onDeleteView={(view) => {
            if (view.id === activeViewId) selectView(null);
            void deleteView.mutateAsync(view.id);
          }}
        />
      </div>
      {(error !== '' || loadError !== '') && (
        <p role="alert" className="px-3 py-2 text-sm text-danger">
          {error || loadError}
        </p>
      )}
      {board.isPending ? (
        <p role="status" className="grid flex-1 place-items-center text-sm text-text-muted">
          {t('board.loading')}
        </p>
      ) : (
        <div className="relative min-h-0 flex-1 [&>*]:h-full">
          {!wide && shown === 0 && (
            <p
              role="status"
              className="pointer-events-none absolute inset-0 z-10 grid place-items-center text-sm text-text-muted"
            >
              {t(activeFilterCount > 0 ? 'board.noFilterMatch' : 'board.empty')}
            </p>
          )}
          <Theme fonts={false}>
            <Locale words={boardWords(i18n.language)}>
              <BoardCardContext.Provider value={cardContext}>
                <CardActionMenu
                  api={api}
                  options={(card) =>
                    cardMenu(board.data?.columns ?? [], card, (column) =>
                      t('board.card.moveTo', { column }),
                    )
                  }
                  onClick={moveCard}
                >
                  <Kanban
                    cards={cards}
                    columns={columns}
                    filters={widgetFilters}
                    columnCss={overLimitCss}
                    card={CARD_SHAPE}
                    cardContent={BoardCardContent}
                    render={wide ? SIDE_BY_SIDE : STACKED}
                    init={init}
                  />
                </CardActionMenu>
              </BoardCardContext.Provider>
              {api !== null && (
                <Editor
                  api={api}
                  placement="sidebar"
                  css="aura-board-editor"
                  autoSave={false}
                  items={editorItems}
                  topBar={topBar}
                  onAction={editorAction}
                />
              )}
            </Locale>
          </Theme>
        </div>
      )}
      {columnsOpen && board.data !== undefined && (
        <BoardColumnsDialog
          columns={board.data.columns}
          onClose={() => {
            setColumnsOpen(false);
          }}
          onSave={storeColumns}
          saving={saveColumns.isPending}
          error={
            saveColumns.error instanceof HttpError
              ? errorText(saveColumns.error.reason || 'generic')
              : ''
          }
        />
      )}
      <ConfirmDialog
        open={pendingDelete !== null}
        onOpenChange={(open) => {
          if (!open) setPendingDelete(null);
        }}
        title={t('board.delete.title')}
        description={t('board.delete.description')}
        cancelLabel={t('board.delete.cancel')}
        confirmLabel={t('board.delete.confirm')}
        onConfirm={() => {
          if (api !== null && pendingDelete !== null) {
            confirmedDelete.current = pendingDelete;
            void api.exec('delete-card', { id: pendingDelete });
          }
          setPendingDelete(null);
        }}
      />
    </section>
  );
}
