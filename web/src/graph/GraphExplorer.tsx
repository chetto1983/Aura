import {
  Suspense,
  lazy,
  useCallback,
  useEffect,
  useMemo,
  useReducer,
  useRef,
  useState,
} from 'react';
import { X } from 'lucide-react';
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { fetchGraphSchema, postGraphQuery } from './graphApi';
import {
  initialIntentState,
  intentReducer,
  mergeGraphResults,
  neighbourhood,
  rowsToClientGraph,
  toClientIntent,
  type IntentState,
} from './graphIntent';
import { EvidenceReadinessBoard } from './EvidenceReadinessBoard';
import { GraphControls } from './GraphControls';
import { NodeInspector } from './NodeInspector';
import { PathStrip } from './PathStrip';
import type { GraphNode, GraphResult, GraphSchema } from './types';
import { ColumnResizeHandle } from '@/components/ColumnResizeHandle';
import { useColumnResize } from '@/components/useColumnResize';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { useWideView } from '@/documents/useWideView';
import { useCloseRequest } from '@/shell/useCloseRequest';

// GraphExplorer is the lazy default export the AppShell mounts when surface==='graph'. Its
// separate Vite chunk keeps Cytoscape out of the main cockpit bundle. It is the three-column
// workspace shell (controls | canvas | inspector) with the path strip below the canvas, and
// owns the intent, selection and path state while the canvas owns rendering and layout.
//
// On mount the authenticated identity's overview loads. An empty result falls back to the
// schema readiness board, never a blank canvas. An HTTP 401 renders a visible auth-
// error state — never a silent blank canvas (B3 / threat T-27-03). Any other rejection renders
// the query/schema error state. The accessible parallel DOM remains available alongside the
// lazy canvas renderer.

const ArcadeGraphCanvas = lazy(() =>
  import('./ArcadeGraphCanvas').then((mod) => ({ default: mod.ArcadeGraphCanvas })),
);

type ViewStatus = 'loading' | 'populated' | 'empty' | 'error-query' | 'error-schema' | 'error-auth';

interface ViewState {
  readonly status: ViewStatus;
  readonly result: GraphResult | undefined;
  readonly schema: GraphSchema | undefined;
  readonly capped: boolean;
}

const INITIAL_VIEW: ViewState = {
  status: 'loading',
  result: undefined,
  schema: undefined,
  capped: false,
};

function isAuthError(err: unknown): boolean {
  return err instanceof Error && err.message === 'HTTP 401';
}

function resultIsEmpty(result: GraphResult): boolean {
  return result.nodes.length === 0 && result.edges.length === 0;
}

function isCapped(result: GraphResult): boolean {
  return result.truncated === true;
}

// An expansion is reported where it happened, on the canvas, and never replaces it: a failed
// expansion leaves the graph the reader already has.
type Expansion =
  | { readonly nodeId: string; readonly state: 'running' }
  | { readonly nodeId: string; readonly state: 'failed' }
  | {
      readonly nodeId: string;
      readonly state: 'done';
      readonly added: number;
      readonly neighbours: number;
    };

function expansionNotice(t: TFunction, expansion: Expansion): string {
  switch (expansion.state) {
    case 'running':
      return t('graph.expand.running');
    case 'failed':
      return t('graph.expand.failed');
    case 'done':
      if (expansion.added > 0) return t('graph.expand.added', { count: expansion.added });
      if (expansion.neighbours > 0)
        return t('graph.expand.allShown', { count: expansion.neighbours });
      return t('graph.expand.none');
  }
}

export default function GraphExplorer() {
  const { t } = useTranslation();
  const [intent, dispatch] = useReducer(intentReducer, undefined, initialIntentState);
  const [view, setView] = useState<ViewState>(INITIAL_VIEW);
  const [selected, setSelected] = useState<GraphNode | undefined>(undefined);
  const [pinnedPath, setPinnedPath] = useState<ReadonlySet<string>>(new Set());
  const [expansion, setExpansion] = useState<Expansion | undefined>(undefined);
  // Mobile-only: the control pane is a bottom sheet (canvas stays dominant). On lg it is
  // the permanent left column and this flag is inert.
  const [filtersOpen, setFiltersOpen] = useState(false);
  // The filters column is the graph's sidebar, so it gets the chat rail's chrome and the same
  // drag-to-resize as the Settings/Governance rails. Its width was a hard 18rem track, which
  // is exactly the wrong thing on the surface whose labels are user data (node + relation type
  // names come from the graph, not from a translation file).
  const workspaceRef = useRef<HTMLDivElement | null>(null);
  const filtersWidth = useColumnResize({
    originRef: workspaceRef,
    storageKey: 'aura.graph.filtersWidth',
    defaultSize: 288,
    min: 208,
    max: 448,
  });
  const evidenceHeight = useColumnResize({
    originRef: workspaceRef,
    storageKey: 'aura.graph.evidenceHeight',
    defaultSize: 240,
    min: 144,
    max: 480,
    axis: 'vertical',
  });

  const loadSchemaOverview = useCallback(async () => {
    try {
      const schema = await fetchGraphSchema();
      setView({ status: 'empty', result: undefined, schema, capped: false });
    } catch (err) {
      setView((prev) => ({
        ...prev,
        status: isAuthError(err) ? 'error-auth' : 'error-schema',
      }));
    }
  }, []);

  const runIntent = useCallback(
    async (state: IntentState) => {
      setView((prev) => ({ ...prev, status: 'loading' }));
      setExpansion(undefined);
      try {
        const result = await postGraphQuery(toClientIntent(state));
        if (resultIsEmpty(result)) {
          await loadSchemaOverview();
          return;
        }
        setView({
          status: 'populated',
          result,
          schema: result.schema,
          capped: isCapped(result),
        });
      } catch (err) {
        if (isAuthError(err)) {
          // B3 / T-27-03: an expired session is a VISIBLE auth-error state, never a blank canvas.
          setView((prev) => ({ ...prev, status: 'error-auth' }));
          return;
        }
        setView((prev) => ({ ...prev, status: 'error-query' }));
      }
    },
    [loadSchemaOverview],
  );

  // The graph is scoped only by the authenticated identity. Conversation state is
  // deliberately absent from this component and cannot trigger or narrow a read.
  useEffect(() => {
    void runIntent(initialIntentState());
    setSelected(undefined);
    setPinnedPath(new Set());
  }, [runIntent]);

  const refreshGraph = useCallback(() => {
    const next = intentReducer(intent, { kind: 'refresh' });
    dispatch({ kind: 'refresh' });
    void runIntent(next);
  }, [intent, runIntent]);

  const onToggleLabel = useCallback(
    (label: string) => {
      const next = intentReducer(intent, { kind: 'toggleLabel', label });
      dispatch({ kind: 'toggleLabel', label });
      void runIntent(next);
    },
    [intent, runIntent],
  );
  const onToggleRelType = useCallback(
    (relType: string) => {
      const next = intentReducer(intent, { kind: 'toggleRelType', relType });
      dispatch({ kind: 'toggleRelType', relType });
      void runIntent(next);
    },
    [intent, runIntent],
  );

  const retry = useCallback(() => {
    void runIntent(intent);
  }, [intent, runIntent]);

  // An expansion adds the node's neighbours to the graph on screen and marks the whole
  // neighbourhood, so it shows something even when every neighbour was already there. One
  // runs at a time: a second merged into the same graph would drop the first one's nodes.
  const expandNode = useCallback(
    async (node: GraphNode) => {
      const current = view.result;
      if (current === undefined || expansion?.state === 'running') return;
      const next = intentReducer(intent, { kind: 'expand', nodeId: node.id });
      dispatch({ kind: 'expand', nodeId: node.id });
      setExpansion({ nodeId: node.id, state: 'running' });
      try {
        const merged = mergeGraphResults(current, await postGraphQuery(toClientIntent(next)));
        const around = neighbourhood(merged, node.id);
        setView({
          status: 'populated',
          result: merged,
          schema: merged.schema,
          capped: isCapped(merged),
        });
        setPinnedPath(around);
        setExpansion({
          nodeId: node.id,
          state: 'done',
          added: merged.nodes.length - current.nodes.length,
          neighbours: around.size - 1,
        });
      } catch (err) {
        if (isAuthError(err)) {
          setView((prev) => ({ ...prev, status: 'error-auth' }));
          return;
        }
        setExpansion({ nodeId: node.id, state: 'failed' });
      }
    },
    [expansion, intent, view.result],
  );

  // Selecting a node (canvas click OR node-list Enter/tap — the non-hover access path, D-03)
  // fills the inspector. On desktop its column is always there, so a selection never resizes
  // the canvas: a resize refits the view, which moved the node between the two clicks of a
  // double click, and the second click missed it (measured 2026-11-27: 0 of 8 expansions with
  // 150 ms between the clicks).
  const selectNode = useCallback((node: GraphNode) => {
    setSelected(node);
  }, []);

  const closeInspector = useCallback(() => {
    setSelected(undefined);
  }, []);
  // Below `lg` the filters and the inspector are sheets over the canvas: Back closes them, as a
  // tap on the backdrop does.
  const sheetView = !useWideView('(max-width: 1023px)');
  useCloseRequest(sheetView && filtersOpen, () => {
    setFiltersOpen(false);
  });
  useCloseRequest(sheetView && selected !== undefined, closeInspector);

  // Pin path = the node + its directly-connected neighbors (client-side highlight, D-10). The
  // The canvas accents this set and dims the rest; the path strip mirrors it.
  const pinPath = useCallback(
    (node: GraphNode) => {
      if (view.result !== undefined) setPinnedPath(neighbourhood(view.result, node.id));
    },
    [view.result],
  );

  // Memoised: a fresh graph object on every render made the canvas lay itself out again, so
  // selecting a node reshuffled every node on screen (prd.md §9).
  const clientGraph = useMemo(
    () => (view.result !== undefined ? rowsToClientGraph(view.result) : { nodes: [], edges: [] }),
    [view.result],
  );
  const inspectorOpen = selected !== undefined;

  const controlPanel = (
    <GraphControls
      schema={view.schema}
      activeLabels={intent.labels}
      activeRelTypes={intent.relTypes}
      query={view.result?.query ?? ''}
      onRefresh={refreshGraph}
      onToggleLabel={onToggleLabel}
      onToggleRelType={onToggleRelType}
    />
  );

  const activeFilterCount = intent.labels.size + intent.relTypes.size;

  const canvasPane =
    view.status === 'loading' ? (
      <div role="status" className="grid h-full place-items-center text-sm text-text-muted">
        {t('graph.loading')}
      </div>
    ) : view.status === 'error-auth' ? (
      <div className="grid h-full place-items-center p-8 text-center">
        <Alert variant="destructive" className="max-w-md bg-surface">
          <AlertDescription>{t('graph.error.auth')}</AlertDescription>
        </Alert>
      </div>
    ) : view.status === 'error-query' || view.status === 'error-schema' ? (
      <div className="grid h-full place-items-center p-8 text-center">
        <div className="flex max-w-md flex-col items-center gap-3">
          <Alert variant="destructive" className="bg-surface">
            <AlertDescription>
              {view.status === 'error-schema' ? t('graph.error.schema') : t('graph.error.query')}
            </AlertDescription>
          </Alert>
          <Button type="button" variant="outline" onClick={retry}>
            {t('graph.error.retry')}
          </Button>
        </div>
      </div>
    ) : view.status === 'empty' ? (
      <>
        <EvidenceReadinessBoard schema={view.schema} onRefresh={refreshGraph} />
        <div hidden className="grid h-full place-items-center p-8 text-center">
          <div className="flex max-w-sm flex-col items-center gap-3">
            <span aria-hidden="true" className="text-4xl leading-none text-accent-text opacity-70">
              ◍
            </span>
            <h2 className="font-display text-[22px] font-semibold text-text">
              {t('graph.empty.heading')}
            </h2>
            <p className="text-[15.5px] leading-relaxed text-text-muted">{t('graph.empty.body')}</p>
          </div>
        </div>
      </>
    ) : (
      <Suspense
        fallback={
          <div role="status" className="grid h-full place-items-center text-sm text-text-muted">
            {t('graph.loading')}
          </div>
        }
      >
        <ArcadeGraphCanvas
          nodes={clientGraph.nodes}
          edges={clientGraph.edges}
          pinnedPath={pinnedPath}
          onNodeClick={(id) => {
            const node = view.result?.nodes.find((n) => n.id === id);
            if (node !== undefined) selectNode(node);
          }}
          onNodeDoubleClick={(id) => {
            const node = view.result?.nodes.find((n) => n.id === id);
            if (node !== undefined) void expandNode(node);
          }}
          focusId={expansion?.nodeId}
        />
        {expansion !== undefined || view.capped ? (
          <p
            role="status"
            className="absolute bottom-3 left-1/2 -translate-x-1/2 rounded-full border border-border bg-surface-2/90 px-3 py-1 text-[13px] text-text-muted shadow-lg backdrop-blur"
          >
            {expansion !== undefined
              ? expansionNotice(t, expansion)
              : t('graph.cap.notice', { count: clientGraph.nodes.length })}
          </p>
        ) : null}
      </Suspense>
    );

  // Mobile-first layout (the lg: grid is the desktop 3-pane). On mobile the canvas is the
  // DOMINANT element (flex-1, real min-height — never the old crushed sliver); controls are a
  // bottom sheet behind the toolbar, the evidence list is a capped scroll region below, and the
  // inspector is a sheet that appears on selection. On lg it flips to controls | canvas | inspector
  // with the evidence strip under the canvas; the inspector column stays, empty until a selection.
  return (
    <div className="graph-workspace-container h-full min-h-0">
      <div
        ref={workspaceRef}
        data-testid="graph-workspace"
        style={
          {
            '--graph-filters-w': `${String(filtersWidth.size)}px`,
            '--graph-evidence-h': `${String(evidenceHeight.size)}px`,
          } as React.CSSProperties
        }
        className="graph-workspace relative flex h-full min-h-0 flex-col overflow-hidden lg:grid lg:grid-cols-[var(--graph-filters-w)_auto_minmax(0,1fr)_20rem] lg:grid-rows-[minmax(0,1fr)_auto_var(--graph-evidence-h)]"
      >
        {/* MOBILE control bar — keeps the canvas dominant; refresh + filters live here, not in an
          always-on top strip. */}
        <div className="graph-workspace__mobile-bar flex shrink-0 items-center gap-2 border-b border-border bg-surface px-3 py-2 lg:hidden">
          <Button
            type="button"
            onClick={refreshGraph}
            className="h-auto min-h-[44px] min-w-0 flex-1 px-3 py-2 text-[14px]"
          >
            <span className="block min-w-0 overflow-wrap-anywhere">
              {t('graph.cta.refreshMemory')}
            </span>
          </Button>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              setFiltersOpen(true);
            }}
            className="min-h-[44px] gap-1.5 px-3 py-2 text-[14px]"
          >
            {t('graph.filter.labels')}
            {activeFilterCount > 0 ? (
              <Badge className="px-1.5 text-[12px] font-bold">{activeFilterCount}</Badge>
            ) : null}
          </Button>
        </div>

        {/* CONTROLS — desktop left column; mobile bottom sheet (filtersOpen). ONE instance. */}
        <aside
          aria-label={t('graph.filter.labels')}
          data-open={filtersOpen ? 'true' : 'false'}
          className={`graph-workspace__filters min-h-0 lg:col-start-1 lg:row-start-1 lg:row-span-3 lg:flex lg:flex-col lg:border-r lg:border-border lg:bg-surface ${
            filtersOpen
              ? 'fixed inset-x-0 bottom-0 z-40 flex max-h-[80svh] flex-col rounded-t-2xl border-t border-border bg-surface shadow-2xl lg:inset-auto lg:z-auto lg:max-h-none lg:rounded-none lg:border-t-0 lg:shadow-none'
              : 'hidden lg:flex'
          }`}
        >
          <div className="flex items-center justify-between border-b border-border px-4 py-3 lg:hidden">
            <h2 className="font-display text-[17px] font-semibold text-text">
              {t('graph.filter.labels')}
            </h2>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              onClick={() => {
                setFiltersOpen(false);
              }}
              aria-label={t('display.closeAria')}
              className="text-text-muted hover:text-text"
            >
              <X data-icon aria-hidden="true" />
            </Button>
          </div>
          <div className="min-h-0 flex-1 overflow-y-auto">{controlPanel}</div>
        </aside>

        {/* Its own grid track, so the handle never overlaps the filters or the canvas. The
          narrow regime here is a CONTAINER query, not `lg` — the class below is what that
          query hides, because `lg:block` can still be true inside a narrow container. */}
        <ColumnResizeHandle
          resize={filtersWidth}
          label={t('graph.filter.resize')}
          className="graph-workspace__resizer lg:col-start-2 lg:row-start-1 lg:row-span-3"
        />

        {/* CANVAS — the dominant element. Mobile: flex-1 with a real min-height. Desktop: center cell. */}
        <section
          aria-label={t('graph.title')}
          className="graph-workspace__canvas relative min-h-0 flex-1 bg-bg lg:col-start-3 lg:row-start-1 lg:flex-none"
        >
          {canvasPane}
        </section>

        {/* INSPECTOR — desktop right column, always (empty until a selection); mobile bottom sheet
          on selection. ONE instance (no duplicate DOM / strict-mode collision). */}
        <aside
          aria-label={t('graph.inspector.emptyHeading')}
          data-open={inspectorOpen ? 'true' : 'false'}
          className={`graph-workspace__inspector min-h-0 lg:col-start-4 lg:row-start-1 lg:row-span-3 lg:static lg:overflow-y-auto lg:border-l lg:border-border lg:bg-surface ${
            inspectorOpen
              ? 'fixed inset-x-0 bottom-0 z-40 max-h-[78svh] overflow-y-auto border-t border-border bg-surface shadow-2xl lg:inset-auto lg:z-auto lg:max-h-none lg:border-t-0 lg:shadow-none'
              : 'hidden lg:block'
          }`}
        >
          <NodeInspector
            node={selected}
            query={view.result?.query ?? ''}
            onExpand={(node) => {
              void expandNode(node);
            }}
            onPinPath={pinPath}
            onClose={closeInspector}
          />
        </aside>

        {/* EVIDENCE — path strip + a11y parallel DOM. Mobile: a capped scroll region below the
          canvas (canvas stays dominant). Desktop: the pane under the canvas (col 3, row 3), its
          height dragged on the row-2 splitter like the filters column's width. */}
        <ColumnResizeHandle
          resize={evidenceHeight}
          label={t('graph.path.resize')}
          className="graph-workspace__evidence-resizer lg:col-start-3 lg:row-start-2"
        />
        <div className="graph-workspace__evidence max-h-[40svh] shrink-0 overflow-y-auto border-t border-border lg:col-start-3 lg:row-start-3 lg:max-h-none lg:min-h-0 lg:shrink lg:overflow-y-auto">
          <PathStrip
            nodes={view.result?.nodes ?? []}
            edges={view.result?.edges ?? []}
            pinnedPath={pinnedPath}
            onSelectNode={selectNode}
          />
        </div>

        {/* Mobile sheet backdrops (lg:hidden). Tap to dismiss. */}
        {filtersOpen ? (
          <button
            type="button"
            aria-label={t('display.closeAria')}
            onClick={() => {
              setFiltersOpen(false);
            }}
            className="graph-workspace__backdrop fixed inset-0 z-30 bg-black/50 lg:hidden"
          />
        ) : null}
        {selected !== undefined ? (
          <button
            type="button"
            aria-label={t('display.closeAria')}
            onClick={closeInspector}
            className="graph-workspace__backdrop fixed inset-0 z-30 bg-black/50 lg:hidden"
          />
        ) : null}
      </div>
    </div>
  );
}
