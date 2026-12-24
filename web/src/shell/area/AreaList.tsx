import { useId, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { LinkRow } from '../../settings/SettingsRows';
import { rowId, type Area, type AreaPage } from './areaPages';

interface AreaListProps<Id extends string> {
  readonly area: Area<Id>;
  readonly visible: readonly AreaPage<Id>[];
  /** The row of the page beside the list; none on a phone. */
  readonly current: Id | undefined;
  readonly onOpen: (page: Id) => void;
  /** The name of the list. */
  readonly label: string;
  readonly groupLabel?: (group: string) => string;
  /** What a row says on its right. */
  readonly value?: (page: Id) => ReactNode;
}

/** Every page of an area as a row: cards on a phone, a column beside the page from 48rem. */
export function AreaList<Id extends string>(props: AreaListProps<Id>) {
  const rows = props.visible.filter((page) => page.parent === undefined);
  const groups = [...new Set(rows.map((page) => page.group))];
  return (
    <nav aria-label={props.label} className="flex flex-col gap-6 px-4 pt-3 pb-12">
      {groups.map((group) => (
        <Group
          key={group ?? ''}
          {...props}
          group={group}
          visible={rows.filter((page) => page.group === group)}
        />
      ))}
    </nav>
  );
}

function Group<Id extends string>({
  area,
  visible,
  current,
  onOpen,
  group,
  groupLabel,
  value,
}: AreaListProps<Id> & { readonly group: string | undefined }) {
  const { t } = useTranslation();
  const titleId = useId();
  const heading = group === undefined ? undefined : groupLabel?.(group);
  return (
    <div className="flex flex-col gap-2">
      {heading === undefined ? null : (
        <h2 id={titleId} className="px-3 text-[0.9rem] font-medium text-text-faint">
          {heading}
        </h2>
      )}
      <ul
        aria-labelledby={heading === undefined ? undefined : titleId}
        className="max-md:divide-y max-md:divide-border max-md:overflow-hidden max-md:rounded-lg max-md:border max-md:border-border max-md:bg-surface"
      >
        {visible.map((page) => (
          <li key={page.id}>
            <LinkRow
              id={rowId(area.surface, page.id)}
              icon={page.icon}
              label={t(page.labelKey)}
              value={value?.(page.id)}
              current={page.id === current}
              onOpen={() => {
                onOpen(page.id);
              }}
            />
          </li>
        ))}
      </ul>
    </div>
  );
}
