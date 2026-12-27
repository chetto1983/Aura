import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { Plug } from 'lucide-react';
import { describe, expect, it } from 'vitest';
import { resources } from '../../../i18n/resources';
import type { McpProbeResult, McpServerRow } from '../../mcpApi';
import {
  CONNECTOR_ICONS,
  STATE_LABEL_KEYS,
  connectorView,
  isOff,
  stateLabelKey,
  toolName,
} from '../connectorView';

const row = (over: Partial<McpServerRow> = {}): McpServerRow => ({
  name: 'linear',
  source: '',
  trust: 'trusted',
  riskPolicy: '',
  runtime: 'local',
  startupState: 'ready',
  authStatus: '',
  profiles: [],
  envKeys: [],
  removable: true,
  ...over,
});

const probe = (state?: string) =>
  ({ name: 'x', ok: false, tool_count: 0, detail: '', state }) as McpProbeResult;

describe('connectorView', () => {
  it('draws every icon the catalogue names', () => {
    const words = readFileSync(
      resolve(__dirname, '../../../../../internal/mcp/manager/catalog_words.go'),
      'utf8',
    );
    const named = [...words.matchAll(/Icon: "([^"]+)"/g)].map((match) => match[1] ?? '');
    expect(named).toHaveLength(11);
    expect([...named].sort()).toEqual(Object.keys(CONNECTOR_ICONS).sort());
  });

  it('says the connector in the reader’s language, else by its registered name', () => {
    const titled = row({
      title: { it: 'Posta', en: 'Mail' },
      about: { it: 'La posta.', en: 'Your mail.' },
      icon: 'mail',
    });
    expect(connectorView(titled, 'it-IT')).toMatchObject({ name: 'Posta', about: 'La posta.' });
    expect(connectorView(titled, 'en')).toMatchObject({ name: 'Mail', about: 'Your mail.' });
    expect(connectorView(row({ title: { it: '', en: '' } }), 'it')).toMatchObject({
      name: 'linear',
      about: '',
      icon: Plug,
    });
    expect(connectorView(row(), 'en').name).toBe('linear');
  });

  it.each(['', 'rocket', 'constructor', '__proto__'])('draws a plug for the icon "%s"', (icon) => {
    expect(connectorView(row({ icon }), 'en').icon).toBe(Plug);
  });

  it('counts a switched-off connector as one to add', () => {
    expect(isOff(row({ startupState: 'disabled' }))).toBe(true);
    expect(isOff(row({ startupState: 'blocked' }))).toBe(true);
    expect(isOff(row({ startupState: 'ready' }))).toBe(false);
  });

  it('words a state, a look not yet back, and a look that failed', () => {
    expect(stateLabelKey(undefined, false)).toBe('governance.mcp.status.checking');
    expect(stateLabelKey(undefined, true)).toBe(STATE_LABEL_KEYS.error);
    expect(stateLabelKey(probe('asleep'), false)).toBe(STATE_LABEL_KEYS.asleep);
    expect(stateLabelKey(probe('asleep'), true)).toBe(STATE_LABEL_KEYS.error);
    for (const unknown of [undefined, '', 'toString', 'dancing']) {
      expect(stateLabelKey(probe(unknown), false)).toBe(STATE_LABEL_KEYS.error);
    }
  });

  it('has the approved words for each state, in both languages', () => {
    const { en, it: italian } = resources;
    const words = (state: Record<string, string>) => Object.values(state);
    expect(words(en.translation.governance.mcp.state)).toEqual([
      'Ready',
      'Connected',
      'Needs your account',
      'Starts when needed',
      'Starting',
      'Off',
      'Not responding',
    ]);
    expect(words(italian.translation.governance.mcp.state)).toEqual([
      'Pronto',
      'Collegato',
      'Da collegare',
      'Si avvia quando serve',
      'Si sta avviando',
      'Spento',
      'Non risponde',
    ]);
  });
});

describe('toolName', () => {
  it.each([
    ['send_message', 'Send a message', 'Send a message'],
    ['send_message', '', 'Send message'],
    ['send_message', '  ', 'Send message'],
    ['è_pronto__ora', '', 'È pronto  ora'],
    ['_private', '', 'Private'],
    ['', '', ''],
  ])('reads %j titled %j as %j', (name, title, said) => {
    expect(toolName({ tool: 'mail__x', name, title, answer: 'asks' })).toBe(said);
  });
});
