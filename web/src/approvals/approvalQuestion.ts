import type { TFunction } from 'i18next';
import { toolLabel } from '../chat/toolLabel';
import { approvalEn } from '../i18n/resources.approval';
import { argPairs, type ArgPair } from './approvalArgs';
import { cardFiles, fileGroups } from './approvalFiles';
import {
  parseScheduledConsent,
  SCHEDULED_CONSENT_KEY,
  type ScheduledConsent,
} from './scheduledConsent';
import type { Approval, ApprovalPresentation } from './useApprovals';
import { formatDay, isDay } from '@/lib/day';

const GATEWAY_KEY = 'approval.gateway.mutation';
const SHELL_KEY = 'approval.shell.command';
const PLUGIN_INSTALL_KEY = 'approval.plugin.install';
const PLUGIN_REMOVE_KEY = 'approval.plugin.remove';
const TASK_CANCEL_KEY = 'approval.task.cancel';
const MCP_REMOVE_KEY = 'approval.mcp.remove';

// An agent_job's consent card as text, one destructive subject per line, or the line saying its
// runs use none: the list and the fallback of the structured card (ScheduledConsentCard).
function consentText(consent: ScheduledConsent, t: TFunction): string {
  const tools = consent.subjects.map((subject) => {
    let line = `- ${subject.label}`;
    if (subject.recipients.length > 0) {
      line += ` (${t('approval.question.scheduledConsent.recipients')}: ${subject.recipients.join(', ')})`;
    }
    return line;
  });
  return t('approval.question.scheduledConsent.card', {
    goal: consent.goal,
    schedule: consent.schedule === 'once' ? t('approval.question.once') : consent.schedule,
    when: consent.when,
    tools:
      tools.length > 0 ? tools.join('\n') : t('approval.question.scheduledConsent.noDestructive'),
    digest: consent.digest,
  });
}

function hasParams(presentation: ApprovalPresentation, ...names: readonly string[]): boolean {
  return names.every((name) => typeof presentation.params[name] === 'string');
}

// A plugin card's params are its lines (internal/approvaltext/presentation_plugin.go). Only
// whole values are the card's own words to translate; a list keeps the words it carries
// beside the plugin's quoted strings.
function pluginParams(params: Readonly<Record<string, string>>, t: TFunction) {
  const list = (value = '') =>
    value.endsWith('): none')
      ? `${value.slice(0, -'none'.length)}${t('approval.question.plugin.none')}`
      : value;
  const mcp = params.mcp ?? '';
  const disabled = 'disabled — ';
  const data = params.data ?? '';
  return {
    ...params,
    skills: list(params.skills),
    connectors: list(params.connectors),
    skipped: list(params.skipped),
    notes: list(params.notes),
    mcp:
      mcp === 'enabled'
        ? t('approval.question.plugin.mcpEnabled')
        : mcp.startsWith(disabled)
          ? t('approval.question.plugin.mcpDisabled', { reason: mcp.slice(disabled.length) })
          : mcp,
    data:
      data === 'kept'
        ? t('approval.question.plugin.dataKept')
        : data === 'deleted in your box'
          ? t('approval.question.plugin.dataDeleted')
          : data,
  };
}

/** The gateway card's question in parts: the lines before its arguments, the arguments, the files it
 * sends by name, and the lines after them; null for any other card, and for one whose files do not
 * read. The arguments are the call's values, one "name: value" per line, a value's later lines
 * indented, writeOnly ones masked; omitted and omitted_args count what the card's limit left out
 * (internal/gateway/approve_args.go). They are empty when the target stands for the only one. */
function gatewayQuestionParts(
  approval: Approval,
  t: TFunction,
): { head: string; args: string; files: readonly string[]; tail: string } | null {
  const presentation = approval.presentation;
  if (presentation?.key !== GATEWAY_KEY || !hasParams(presentation, 'tool', 'risk', 'args')) {
    return null;
  }
  const files = cardFiles(presentation);
  if (files === null) return null;
  const { args, omitted, omitted_args: omittedArgs, target } = presentation.params;
  return {
    head: t('approval.question.gateway', presentation.params),
    args: args === '(none)' ? t('approval.question.none') : (args ?? ''),
    files: fileGroups(files, t).flatMap(({ label, files: listed }) =>
      listed.map(({ file }) => `${label}: ${file.name}`),
    ),
    tail: [
      omitted && t('approval.question.omitted', { count: Number(omitted) }),
      omittedArgs && t('approval.question.omittedArgs', { count: Number(omittedArgs) }),
      target && t('approval.question.target', { target }),
    ]
      .filter(Boolean)
      .join('\n'),
  };
}

/** What an approval asks to approve, as name and value pairs with the lines that follow them; null
 * when it has no such values, or they do not read: the card is then its question. */
export function approvalPairs(
  approval: Approval,
  t: TFunction,
): { pairs: readonly ArgPair[]; tail: string } | null {
  if (approval.presentation?.key === SHELL_KEY) return shellPairs(approval.presentation, t);
  const parts = gatewayQuestionParts(approval, t);
  if (parts === null) return null;
  return { pairs: parts.args === '' ? [] : argPairs(parts.args), tail: parts.tail };
}

// From the call's own values, never by splitting its text: a command may hold any line.
function shellPairs(
  presentation: ApprovalPresentation,
  t: TFunction,
): { pairs: readonly ArgPair[]; tail: string } | null {
  if (!hasParams(presentation, 'cwd', 'command', 'digest')) return null;
  const { params } = presentation;
  const label = (field: string) => t(`approval.question.shellFields.${field}`);
  const pair = (field: string, value: string | undefined) =>
    value === undefined || value === '' ? [] : [{ name: label(field), value }];
  return {
    pairs: [
      { name: label('cwd'), value: params.cwd ?? '' },
      { name: label('command'), value: params.command ?? '' },
      ...pair('env', params.env),
      ...pair('background', params.background && label('yes')),
      ...pair('timeout', params.timeout_ms),
    ],
    tail: `sha256: ${params.digest ?? ''}\n${t('approval.question.shellScope')}`,
  };
}

/** The name of a message's argument in words; one the cockpit has no word for keeps its own. */
export function messageField(name: string, t: TFunction): string {
  return Object.hasOwn(approvalEn.approval.message.fields, name)
    ? t(`approval.message.fields.${name}`)
    : name;
}

const YES_NO = ['true', 'false'];

// The arguments that hold one of a few values, which are said in words. Any other is text: a mail that
// says "true" is not a yes.
const WORDED: Readonly<Record<string, readonly string[]>> = {
  without_attachments: YES_NO,
  reply_all: YES_NO,
  no_quote: YES_NO,
  all_day: YES_NO,
  series: YES_NO,
  private: YES_NO,
  no_reminder: YES_NO,
  draft_only: YES_NO,
  response: ['accepted', 'tentative', 'declined'],
};

// The arguments that hold a day, or a day and an hour, written for a machine.
const TIMES: ReadonlySet<string> = new Set(['start', 'end', 'send_at']);
const TIME = /^(\d{4}-\d\d-\d\d)(?:T(\d\d:\d\d)(?::\d\d(?:\.\d+)?(Z|[+-]\d\d:\d\d)?)?)?$/;

/** "7 gen 2027, 10:00", with an offset as written, since the card does not know the person's zone; a
 * value that is no day or instant stays as it is. */
function timeInWords(value: string, language: string): string {
  const [, day = '', time, zone] = TIME.exec(value) ?? [];
  if (!isDay(day)) return value;
  const hour = time === undefined ? '' : `, ${time}`;
  const offset = zone === undefined ? '' : ` (${zone === 'Z' ? 'UTC' : zone})`;
  return `${formatDay(day, language)}${hour}${offset}`;
}

function messageValue(name: string, value: string, t: TFunction, language: string): string {
  if (Object.hasOwn(WORDED, name) && WORDED[name]?.includes(value) === true) {
    return t(`approval.message.values.${value}`);
  }
  return TIMES.has(name) ? timeInWords(value, language) : value;
}

/** An approval's values as a person reads them: a message's have their names in words, and two that
 * would read the same keep their own names beside the word. Any other call's are as the call has them. */
export function shownPairs(
  approval: Approval,
  pairs: readonly ArgPair[],
  t: TFunction,
  language: string,
): readonly ArgPair[] {
  if (approval.message === undefined) return pairs;
  const words = pairs.map(({ name }) => messageField(name, t));
  return pairs.map(({ name, value }, i) => {
    const word = words[i] ?? name;
    const alone = words.filter((other) => other === word).length === 1;
    return {
      name: alone || word === '' ? word : `${word} (${name})`,
      value: messageValue(name, value, t, language),
    };
  });
}

// What kind of message its server says it is, when the cockpit has words for it.
function messageKind(approval: Approval): string | undefined {
  const kind = approval.presentation?.params.kind;
  return kind !== undefined && Object.hasOwn(approvalEn.approval.message.kinds, kind)
    ? kind
    : undefined;
}

/** A message's title: a forward sends the whole original, and must not read as a reply. */
export function messageTitle(approval: Approval, t: TFunction): string {
  const kind = messageKind(approval);
  return t(kind === undefined ? 'approval.message.title' : `approval.message.kinds.${kind}`);
}

/** The title the tool's server declares, with that server's name under it (`serverOf`) to say whose
 * title it is; without one, a built-in's own name in words and any other code name; a plain "approval"
 * when the request names no tool. A message that leaves has Aura's own title, and keeps the server's
 * beside its name when its kind is not known. */
export function approvalHeading(
  approval: Approval,
  t: TFunction,
  serverOf: (toolName: string) => string | undefined,
): { title: string; caption?: string } {
  if (approval.presentation?.key === SHELL_KEY) {
    return { title: t('approval.frame.shell'), caption: 'shell_exec' };
  }
  const tool = approval.presentation?.params.tool ?? '';
  const title = approval.message === undefined ? (approval.title ?? '') : messageTitle(approval, t);
  if (title === '' || title === tool) {
    return { title: tool === '' ? t('approval.frame.approval') : toolLabel(tool, t, []) };
  }
  const own =
    approval.message !== undefined && messageKind(approval) === undefined
      ? approval.title
      : undefined;
  const caption = [serverOf(tool), own].filter(Boolean).join(' · ');
  return caption === '' ? { title } : { title, caption };
}

/** Says that an approval went while the person was still on it. */
export function goneWords(approval: Approval, t: TFunction): string {
  return [
    approvalHeading(approval, t, () => undefined).title,
    approval.recipients,
    t('approval.group.gone'),
  ]
    .filter(Boolean)
    .join(' · ');
}

/** Render recognized semantic metadata in the active locale; legacy/invalid rows stay verbatim. */
export function approvalQuestion(approval: Approval, t: TFunction): string {
  const presentation = approval.presentation;
  if (!presentation) return approval.question;

  switch (presentation.key) {
    case GATEWAY_KEY: {
      const parts = gatewayQuestionParts(approval, t);
      if (!parts) return approval.question;
      const args = parts.args && `${t('approval.question.args')}: ${parts.args}`;
      return [parts.head, args, ...parts.files, parts.tail].filter(Boolean).join('\n');
    }
    case SHELL_KEY: {
      if (!hasParams(presentation, 'cwd', 'command', 'digest')) return approval.question;
      const { env, background, timeout_ms } = presentation.params;
      return [
        t('approval.question.shell', presentation.params),
        env && t('approval.question.shellEnv', { env }),
        background && t('approval.question.shellBackground'),
        timeout_ms && t('approval.question.shellTimeout', { timeout: timeout_ms }),
        t('approval.question.shellScope'),
      ]
        .filter(Boolean)
        .join('\n');
    }
    case PLUGIN_INSTALL_KEY:
      return hasParams(
        presentation,
        'plugin',
        'source',
        'skills',
        'connectors',
        'skipped',
        'mcp',
        'notes',
        'digest',
      )
        ? t('approval.question.plugin.install', pluginParams(presentation.params, t))
        : approval.question;
    case PLUGIN_REMOVE_KEY:
      return hasParams(presentation, 'plugin', 'source', 'skills', 'connectors', 'data', 'digest')
        ? t('approval.question.plugin.remove', pluginParams(presentation.params, t))
        : approval.question;
    // A task cancel card's words are its own only for an empty next run: the payload is the
    // operator's text and stays verbatim (internal/approvaltext/presentation_plugin.go).
    case TASK_CANCEL_KEY:
      if (!hasParams(presentation, 'task', 'kind', 'schedule', 'next', 'payload', 'digest')) {
        return approval.question;
      }
      return t('approval.question.task.cancel', {
        ...presentation.params,
        next:
          presentation.params.next === 'none'
            ? t('approval.question.task.noNextRun')
            : presentation.params.next,
      });
    // An MCP server removal card's own word is an empty credential list: the server and what it
    // runs are the registry's, verbatim (internal/approvaltext/presentation_plugin.go).
    case MCP_REMOVE_KEY:
      if (!hasParams(presentation, 'server', 'runs', 'credentials', 'digest')) {
        return approval.question;
      }
      return t('approval.question.mcp.remove', {
        ...presentation.params,
        credentials:
          presentation.params.credentials === 'none'
            ? t('approval.question.mcp.noCredentials')
            : presentation.params.credentials,
      });
    case SCHEDULED_CONSENT_KEY: {
      const consent = parseScheduledConsent(presentation);
      return consent === null ? approval.question : consentText(consent, t);
    }
    default:
      return approval.question;
  }
}
