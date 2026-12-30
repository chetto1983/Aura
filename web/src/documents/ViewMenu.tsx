import { useRef, useState } from 'react';
import { MoreHorizontal } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { CustomFilterDialog } from './CustomFilters';
import { SaveViewDialog } from './SavedViews';
import { FILE_TYPES, type CustomField, type DocumentsFilter } from './documentsApi';
import type { DocumentQuery } from './documentRoute';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { cn } from '@/lib/utils';
import { usePhoneShell } from '@/shell/breakpoints';

/** The orders the menu offers, by the column each one reads. */
const ORDERS = [
  { key: 'indexed_at', sort: '-indexed_at' },
  { key: 'document_date', sort: '-document_date' },
  { key: 'file_name', sort: 'file_name' },
] as const;

const TAP = 'min-h-[44px] md:min-h-8';

/** A phone has no room beside the menu: a submenu opens over it (measured at 360 px). */
const OVER_PARENT = -180;

interface ViewMenuProps {
  readonly identity: string;
  readonly query: DocumentQuery;
  readonly onSort: (sort: string) => void;
  readonly onFilterChange: (filter: DocumentsFilter) => void;
  readonly customFields: readonly CustomField[];
  readonly shownFields: readonly string[];
  readonly onShownFieldsChange: (ids: readonly string[]) => void;
  /** True where the list has columns, which the custom fields can be among. */
  readonly columns: boolean;
  /** Turns the selection mode on; its bar then takes the toolbar's place. */
  readonly onSelect: () => void;
}

/**
 * The toolbar's one more button: the order, the custom fields, the file type, the selection mode and
 * saving the view, with a tick on what is on.
 */
export function ViewMenu(props: ViewMenuProps) {
  const { identity, query, onSort, onFilterChange, customFields, shownFields } = props;
  const { filter, page } = query;
  const { t } = useTranslation();
  const subOffset = usePhoneShell() ? OVER_PARENT : 4;
  const [dialog, setDialog] = useState<'custom' | 'save' | null>(null);
  const close = () => {
    setDialog(null);
  };
  // The dialogs have no trigger of their own: the focus goes back to the button that led to them.
  const more = useRef<HTMLButtonElement>(null);
  const refocus = (event: Event) => {
    event.preventDefault();
    more.current?.focus();
  };
  const narrowing = filter.fileType !== 'documents' || filter.custom.length > 0;
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            ref={more}
            data-more
            variant="outline"
            size="icon"
            aria-label={t('documents.workspace.more')}
            className={cn('shrink-0 rounded-full', narrowing && 'border-info/60 bg-info/10')}
          >
            <MoreHorizontal aria-hidden="true" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-64">
          <DropdownMenuLabel>{t('documents.workspace.sort')}</DropdownMenuLabel>
          <DropdownMenuRadioGroup
            value={page.sort.replace(/^-/, '')}
            onValueChange={(key) => {
              const order = ORDERS.find((item) => item.key === key);
              if (order) onSort(order.sort);
            }}
          >
            {ORDERS.map(({ key }) => (
              <DropdownMenuRadioItem key={key} value={key} className={TAP}>
                {t(`documents.workspace.${key}`)}
              </DropdownMenuRadioItem>
            ))}
          </DropdownMenuRadioGroup>
          <DropdownMenuSeparator />
          {customFields.length > 0 && (
            <DropdownMenuCheckboxItem
              className={TAP}
              checked={filter.custom.length > 0}
              onCheckedChange={() => {
                setDialog('custom');
              }}
            >
              {t('documents.workspace.custom')}
            </DropdownMenuCheckboxItem>
          )}
          {props.columns && customFields.length > 0 && (
            <DropdownMenuSub>
              <DropdownMenuSubTrigger className={cn(TAP, 'pl-8')}>
                {t('documents.columns.fields')}
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent
                sideOffset={subOffset}
                className="max-h-(--radix-dropdown-menu-content-available-height) overflow-y-auto"
              >
                {customFields.map((field) => {
                  const on = shownFields.includes(field.id);
                  return (
                    <DropdownMenuCheckboxItem
                      key={field.id}
                      className={TAP}
                      checked={on}
                      onSelect={(event) => {
                        event.preventDefault();
                      }}
                      onCheckedChange={() => {
                        props.onShownFieldsChange(
                          on
                            ? shownFields.filter((id) => id !== field.id)
                            : [...shownFields, field.id],
                        );
                      }}
                    >
                      {field.name}
                    </DropdownMenuCheckboxItem>
                  );
                })}
              </DropdownMenuSubContent>
            </DropdownMenuSub>
          )}
          <DropdownMenuSub>
            <DropdownMenuSubTrigger className={cn(TAP, 'pl-8')}>
              {t('documents.workspace.fileType')}
            </DropdownMenuSubTrigger>
            <DropdownMenuSubContent
              sideOffset={subOffset}
              className="max-h-(--radix-dropdown-menu-content-available-height) overflow-y-auto"
            >
              <DropdownMenuRadioGroup
                value={filter.fileType}
                onValueChange={(value) => {
                  onFilterChange({
                    ...filter,
                    fileType: FILE_TYPES.find((type) => type === value) ?? 'documents',
                  });
                }}
              >
                {FILE_TYPES.map((value) => (
                  <DropdownMenuRadioItem key={value} value={value} className={TAP}>
                    {t(`documents.workspace.fileTypes.${value}`)}
                  </DropdownMenuRadioItem>
                ))}
              </DropdownMenuRadioGroup>
            </DropdownMenuSubContent>
          </DropdownMenuSub>
          <DropdownMenuSeparator />
          <DropdownMenuItem className={cn(TAP, 'pl-8')} onSelect={props.onSelect}>
            {t('documents.workspace.select')}
          </DropdownMenuItem>
          <DropdownMenuItem
            className={cn(TAP, 'pl-8')}
            onSelect={() => {
              setDialog('save');
            }}
          >
            {t('documents.workspace.saveView')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {dialog === 'custom' && (
        <CustomFilterDialog
          fields={customFields}
          filter={filter}
          onChange={onFilterChange}
          onClose={close}
          onCloseAutoFocus={refocus}
        />
      )}
      {dialog === 'save' && (
        <SaveViewDialog
          identity={identity}
          query={query}
          onClose={close}
          onCloseAutoFocus={refocus}
        />
      )}
    </>
  );
}
