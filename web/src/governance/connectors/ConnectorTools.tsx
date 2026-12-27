import { useEffect, useRef, useState, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import type { ConnectorTool, ToolAnswer } from '../mcpApi';
import { toolName } from './connectorView';
import { useChooseTool, useConnectorTools } from './useConnectors';
import { Item, ItemActions, ItemContent } from '@/components/ui/item';
import { Select } from '@/components/ui/select';
import {
  CardAlert,
  DetailsRow,
  PressRow,
  SettingsCard,
  TextRow,
  ValueRow,
} from '@/settings/SettingsRows';

// What Aura asks first about a connector, what she does alone and what the person has forbidden, as
// the gateway answers, and the person's choice on each tool. The gateway decides again at every call.

const COPY = 'governance.mcp.tools.';
const CARDS = [
  ['asks', 'asks'],
  ['runs', 'alone'],
  ['forbidden', 'forbidden'],
] as const;
const CHOICES = ['asks', 'runs', 'forbidden'] as const;

export function ConnectorTools({
  server,
  answeredAt,
}: {
  readonly server: string;
  /** When the last look found the connector working. */
  readonly answeredAt: number | undefined;
}) {
  const { t } = useTranslation();
  // Both outlive the row, which is drawn anew in the card of its new answer: the tool last chosen
  // on, and the tools whose last choice was not saved.
  const chosenRef = useRef<string>(undefined);
  const [failed, setFailed] = useState<ReadonlySet<string>>(new Set());
  const mark = (tool: string, isFailed: boolean) => {
    setFailed((before) => {
      const after = new Set(before);
      if (isFailed) after.add(tool);
      else after.delete(tool);
      return after;
    });
  };
  const { data, isError, isFetching, isFetchedAfterMount, refetch } = useConnectorTools(
    server,
    answeredAt,
  );

  // A list read on an earlier visit is not shown: a rule may have changed since.
  if (!isFetchedAfterMount) {
    return (
      <SettingsCard>
        <TextRow>{t('governance.loading')}</TextRow>
      </SettingsCard>
    );
  }
  if (isError || data === undefined) {
    return (
      <SettingsCard>
        <CardAlert>{t(`${COPY}failed`)}</CardAlert>
        <PressRow
          label={t('governance.retry')}
          busy={isFetching}
          onPress={() => {
            void refetch();
          }}
        />
      </SettingsCard>
    );
  }
  if (data.length === 0) {
    return (
      <SettingsCard>
        <TextRow>{t(`${COPY}none`)}</TextRow>
      </SettingsCard>
    );
  }

  return (
    <>
      {CARDS.map(([answer, name]) => {
        const tools = data.filter((tool) => tool.answer === answer);
        if (tools.length === 0 && answer !== 'asks') return null;
        return (
          <SettingsCard key={answer}>
            {tools.length === 0 ? (
              <ValueRow label={t(`${COPY}${name}`)} value={t(`${COPY}asksNothing`)} />
            ) : (
              <DetailsRow label={t(`${COPY}${name}`)} value={tools.length}>
                {tools.map((tool) => (
                  <ToolRow
                    key={tool.tool}
                    server={server}
                    tool={tool}
                    chosenRef={chosenRef}
                    failed={failed.has(tool.tool)}
                    onFailed={(isFailed) => {
                      mark(tool.tool, isFailed);
                    }}
                  />
                ))}
              </DetailsRow>
            )}
          </SettingsCard>
        );
      })}
      <p className="px-3 text-[0.9rem] text-text-faint">{t(`${COPY}choiceNote`)}</p>
    </>
  );
}

function ToolRow({
  server,
  tool,
  chosenRef,
  failed,
  onFailed,
}: {
  readonly server: string;
  readonly tool: ConnectorTool;
  readonly chosenRef: RefObject<string | undefined>;
  readonly failed: boolean;
  readonly onFailed: (failed: boolean) => void;
}) {
  const { t } = useTranslation();
  const choose = useChooseTool(server, tool.tool, () => {
    onFailed(true);
  });
  const name = toolName(tool);
  const row = useRef<HTMLDivElement>(null);
  // The row the person was on went with its old card: the focus follows it, onto the title of its
  // new card when that is folded.
  useEffect(() => {
    if (chosenRef.current !== tool.tool || document.activeElement !== document.body) return;
    const card = row.current?.closest('details');
    const target = card?.open
      ? row.current?.querySelector('button')
      : card?.querySelector('summary');
    target?.focus({ preventScroll: true });
  }, [chosenRef, tool.tool]);
  return (
    <div ref={row}>
      <Item>
        <ItemContent className="wrap-anywhere">{name}</ItemContent>
        <ItemActions>
          <Select
            aria-label={t(`${COPY}choiceOf`, { tool: name })}
            // One width for the three words, or choosing would move the title.
            className="w-40"
            value={choose.isPending ? choose.variables : tool.answer}
            options={CHOICES.map((value) => ({ value, label: t(`${COPY}choice.${value}`) }))}
            disabled={choose.isPending}
            onValueChange={(value) => {
              chosenRef.current = tool.tool;
              onFailed(false);
              choose.mutate(value as ToolAnswer);
            }}
          />
        </ItemActions>
      </Item>
      {failed ? <CardAlert>{t(`${COPY}choiceFailed`)}</CardAlert> : null}
    </div>
  );
}
