import { useLayoutEffect, useRef, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { usePhoneShell } from '../breakpoints';
import { joinPage, parentOf, rowId, type Area, type AreaPage } from './areaPages';
import { useAreaPage } from './useAreaPage';
import { cn } from '@/lib/utils';

interface PageActions<Id extends string> {
  readonly open: (page: Id, item?: string) => void;
  readonly back: () => void;
}

interface AreaWorkspaceProps<Id extends string> {
  readonly area: Area<Id>;
  readonly visible: readonly AreaPage<Id>[];
  /** The list, with the row to show as current beside a page. */
  readonly list: (current: Id | undefined, onOpen: (page: Id) => void) => ReactNode;
  readonly render: (page: Id, item: string | undefined, actions: PageActions<Id>) => ReactNode;
  /** A column wider than the reading one. */
  readonly wide?: (page: AreaPage<Id>) => boolean;
  /** The page fills the pane and owns its scroll: no column, and no title of ours in sight. */
  readonly whole?: (page: AreaPage<Id>) => boolean;
  /** What the page draws is headed with the page's own name: ours is for a screen reader and the
   * focus alone. */
  readonly headed?: (page: AreaPage<Id>) => boolean;
  /** What the open page of one thing is called; its registered name when not given. */
  readonly itemName?: string | undefined;
}

const no = () => false;

// A list, and one page per topic. A phone shows one or the other, a desktop both, and opens on the
// area's first page. Only the open page mounts, so nothing is asked for the others.
export function AreaWorkspace<Id extends string>({
  area,
  visible,
  list,
  render,
  wide = no,
  whole = no,
  headed = no,
  itemName,
}: AreaWorkspaceProps<Id>) {
  const { t } = useTranslation();
  const phone = usePhoneShell();
  const { page, item, open, back } = useAreaPage(area, visible);
  const shown = visible.find(({ id }) => id === (page ?? (phone ? undefined : area.first)));
  const full = page === undefined ? undefined : joinPage(page, item);
  const shownFull = shown === undefined ? undefined : joinPage(shown.id, item);
  const listRef = useRef<HTMLDivElement>(null);
  const listTop = useRef(0);
  /** Where a page with rows of its own was left, to be found again on the way back to it. */
  const pageTops = useRef(new Map<string, number>());
  const pageRef = useRef<HTMLElement>(null);
  const titleRef = useRef<HTMLHeadingElement>(null);

  // The focus follows the person: into the page they open, and back to its row. On a phone the
  // title is the shell's bar's, so the page takes the focus, named with it. The first page shown
  // takes none, as nobody opened it from here.
  const before = useRef(full);
  useLayoutEffect(() => {
    const left = before.current;
    before.current = full;
    if (left === full) return;
    if (phone && full === undefined && listRef.current !== null) {
      listRef.current.scrollTop = listTop.current;
    }
    // Back to the list, or to the page a desktop shows without naming it in the entry.
    const parent = left === undefined ? undefined : parentOf(area, left);
    const opener =
      left !== undefined && (parent === full || parent === shownFull)
        ? document.getElementById(rowId(area.surface, left))
        : null;
    const row = opener?.matches(':enabled') === true ? opener : null;
    const top =
      parent !== undefined && parent === shownFull ? pageTops.current.get(shownFull) : undefined;
    if (top !== undefined && pageRef.current !== null) pageRef.current.scrollTop = top;
    // The list, or the page come back to, is where it was left; any other page starts from its
    // top, and there the row may be below.
    (row ?? titleRef.current ?? pageRef.current)?.focus({
      preventScroll: row === null || top !== undefined || (phone && full === undefined),
    });
  }, [area, full, phone, shownFull]);

  function openPage(next: Id, nextItem?: string) {
    if (joinPage(next, nextItem) === shownFull) return;
    open(next, nextItem);
  }

  const title =
    shown === undefined ? '' : item === undefined ? t(shown.labelKey) : (itemName ?? item);
  const fills = shown !== undefined && whole(shown);
  const heading =
    shown === undefined || phone ? null : (
      <h1
        ref={titleRef}
        tabIndex={-1}
        className={cn(
          'font-display text-[1.75rem] leading-tight font-semibold wrap-anywhere text-text outline-none',
          (fills || headed(shown)) && 'sr-only',
        )}
      >
        {title}
      </h1>
    );
  const body = shown === undefined ? null : render(shown.id, item, { open: openPage, back });

  return (
    <div className="flex h-full min-h-0 bg-bg">
      {phone && shown !== undefined ? null : (
        <div
          ref={listRef}
          data-area-list
          // A row pressed is the one way off a phone's list: its place is kept for the way back.
          onClickCapture={(event) => {
            listTop.current = event.currentTarget.scrollTop;
          }}
          className="min-h-0 w-full overflow-y-auto scrollbar-gutter-stable md:w-72 md:shrink-0 md:border-r md:border-border"
        >
          {list(shown?.parent ?? shown?.id, openPage)}
        </div>
      )}
      {shown === undefined ? null : (
        // Keyed by the page, so that each one starts from its top.
        <section
          key={shownFull}
          ref={pageRef}
          tabIndex={-1}
          aria-label={title}
          onClickCapture={(event) => {
            if (shownFull !== undefined) {
              pageTops.current.set(shownFull, event.currentTarget.scrollTop);
            }
          }}
          className={cn(
            'min-h-0 min-w-0 flex-1 outline-none',
            fills ? 'relative flex flex-col' : 'overflow-y-auto scrollbar-gutter-stable',
          )}
        >
          {fills ? (
            <>
              {heading}
              <div className="min-h-0 flex-1">{body}</div>
            </>
          ) : (
            <div
              className={cn(
                'mx-auto flex w-full flex-col gap-5 px-4 pt-3 pb-12 md:px-8 md:pt-7',
                wide(shown) ? 'max-w-5xl' : 'max-w-3xl',
              )}
            >
              {heading}
              {body}
            </div>
          )}
        </section>
      )}
    </div>
  );
}
