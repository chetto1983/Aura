import { describe, expect, it } from 'vitest';
import i18n from '../../i18n/i18n';
import { toolNamesEn } from '../../i18n/resources.toolnames';
import { toolLabel } from '../toolLabel';

const EXPECTED = [
  'web_search',
  'web_fetch',
  'document_search',
  'document_open',
  'read_file',
  'write_file',
  'patch',
  'search_files',
  'send_file',
  'shell_exec',
  'shell_poll',
  'shell_kill',
  'tool_search',
  'tool_poll',
  'read_tool_output',
  'skill',
  'skill_manage',
  'plugin_pack',
  'mcp_server',
  'task',
  'todo_write',
  'board',
  'mail_follow',
  'swarm_spawn',
  'swarm_control',
  'swarm_status',
  'image_generate',
  'video_generate',
  'voice_generate',
  'current_time',
  'ask_user',
];

describe('toolLabel', () => {
  const t = i18n.getFixedT('it');

  it('a built-in has its name in the cockpit language, whatever title the list gives', () => {
    expect(toolLabel('web_search', t, [{ name: 'web_search', summary: '', title: 'X' }])).toBe(
      'Ricerca sul web',
    );
  });

  it('an MCP tool shows the title its server declares', () => {
    const tools = [{ name: 'mail__send_message', summary: '', title: 'Invia un messaggio' }];
    expect(toolLabel('mail__send_message', t, tools)).toBe('Invia un messaggio');
  });

  it('an unknown tool, or one with no title, keeps its name', () => {
    expect(toolLabel('gone__tool', t, [])).toBe('gone__tool');
    expect(toolLabel('a__b', t, [{ name: 'a__b', summary: '' }])).toBe('a__b');
    expect(toolLabel('toString', t, [])).toBe('toString');
  });

  it('every built-in tool has a name in both languages', () => {
    expect(Object.keys(toolNamesEn).sort()).toEqual([...EXPECTED].sort());
    for (const lng of ['it', 'en']) {
      for (const name of EXPECTED) {
        const label = i18n.getFixedT(lng)(`chat.toolName.${name}`);
        expect(label, `${lng} ${name}`).not.toContain('chat.toolName');
      }
    }
  });
});
