import { describe, expect, it, vi } from 'vitest';
import type { DisplayPayload } from '../displays/types';
import { resultMeta, summarizeArgs } from '../toolSummary';

// toolSummary (compact-chat spec §3.2/§3.4) — pure projections, table-driven per
// tool family, incl. partial mid-stream JSON, the caps, and missing keys.

describe('summarizeArgs — per-family table', () => {
  it.each([
    ['web_search', '{"query":"meteo domani Milano"}', 'meteo domani Milano'],
    ['document_search', '{"query":"prd"}', 'prd'],
    ['custom_vector_search', '{"query":"embedding"}', 'embedding'],
    ['fs_read', '{"path":"~/projects/aura/prd.md"}', '~/projects/aura/prd.md'],
    ['fs_write', '{"path":"/tmp/out.txt","content":"x"}', '/tmp/out.txt'],
    ['shell_exec', '{"command":"git log --oneline -5"}', 'git log --oneline -5'],
    ['sandbox_exec', '{"command":"ls -la\\ncat foo"}', 'ls -la'],
    ['memory_recall', '{"query":"docker cache"}', 'recall "docker cache"'],
    ['memory_store', '{"key":"pref"}', 'store "pref"'],
    ['memory_forget', '{}', 'forget'],
    ['send_file', '{"filename":"results.xlsx"}', 'results.xlsx'],
    ['send_file', '{"path":"/workspace/out.docx"}', '/workspace/out.docx'],
    ['calendar__list_events', '{"date":"2026-07-24"}', '2026-07-24'],
    ['generic_tool', '{"first":"value one","second":"two"}', 'value one'],
  ])('%s %s → %s', (tool, args, expected) => {
    expect(summarizeArgs(tool, args)).toBe(expected);
  });

  it('parses partial mid-stream JSON with best-effort closers', () => {
    expect(summarizeArgs('web_search', '{"query":"meteo')).toBe('meteo');
    expect(summarizeArgs('web_search', '{"query":"meteo"')).toBe('meteo');
  });

  it('returns the empty string while nothing is parseable yet', () => {
    expect(summarizeArgs('web_search', '')).toBe('');
    expect(summarizeArgs('web_search', '{"que')).toBe('');
    expect(summarizeArgs('web_search', '[1,2]')).toBe('');
  });

  it('returns the empty string when the family key is missing', () => {
    expect(summarizeArgs('web_search', '{"other":"x"}')).toBe('');
    expect(summarizeArgs('fs_read', '{"query":"not a path"}')).toBe('');
    expect(summarizeArgs('shell_exec', '{}')).toBe('');
    expect(summarizeArgs('generic_tool', '{"n":42}')).toBe('');
  });

  it('caps a pathological value at 120 chars and a command at 64', () => {
    const long = 'x'.repeat(400);
    expect(summarizeArgs('web_search', JSON.stringify({ query: long }))).toHaveLength(121); // 120 + ellipsis
    const command = summarizeArgs('shell_exec', JSON.stringify({ command: long }));
    expect(command).toHaveLength(65);
    expect(command.endsWith('…')).toBe(true);
  });
});

function payload(over: Partial<DisplayPayload> & Pick<DisplayPayload, 'type'>): DisplayPayload {
  return { tool_call_id: 'call-1', ...over };
}

describe('resultMeta — collapsed hint per payload type', () => {
  it('counts web results and table rows', () => {
    expect(
      resultMeta(
        payload({ type: 'web_result', web_results: [{ title: 't', url: 'u' }] }),
        undefined,
      ),
    ).toEqual({ key: 'chat.tool.meta.results', count: 1 });
    expect(
      resultMeta(payload({ type: 'table', table: { columns: ['a'], rows: [['1'], ['2']] } }), ''),
    ).toEqual({ key: 'display.table.rowCount', count: 2 });
  });

  it('labels code with the resolved lang prefix + line count', () => {
    expect(
      resultMeta(payload({ type: 'code', code: { body: 'a\nb\nc', lang: 'py' } }), undefined),
    ).toEqual({ key: 'chat.tool.meta.lines', count: 3, prefix: 'python' });
    // Unknown lang → no prefix; empty body → zero lines.
    expect(
      resultMeta(payload({ type: 'code', code: { body: '', lang: 'zz' } }), undefined),
    ).toEqual({ key: 'chat.tool.meta.lines', count: 0 });
  });

  it('uses the document title, degrading to the untitled key', () => {
    expect(
      resultMeta(
        payload({ type: 'document', document: { title: 'The PRD', content_md: '# x' } }),
        undefined,
      ),
    ).toEqual({ text: 'The PRD' });
    expect(
      resultMeta(payload({ type: 'document', document: { content_md: '# x' } }), undefined),
    ).toEqual({ key: 'display.document.untitled' });
  });

  it('falls back to the honest char count for raw results, null when nothing settled', () => {
    expect(resultMeta(undefined, 'four')).toEqual({ key: 'chat.tool.meta.chars', count: 4 });
    expect(resultMeta(undefined, '')).toBeNull();
    expect(resultMeta(undefined, undefined)).toBeNull();
    // Inline-exception types carry no meta contract; the raw fallback applies.
    expect(resultMeta(payload({ type: 'system_event' }), 'xy')).toEqual({
      key: 'chat.tool.meta.chars',
      count: 2,
    });
  });

  it('tolerates a payload missing its per-type slot (zero counts)', () => {
    expect(resultMeta(payload({ type: 'web_result' }), undefined)).toEqual({
      key: 'chat.tool.meta.results',
      count: 0,
    });
  });
});

const UUID = '3f2b8c1a-9d4e-4f6a-8b2c-1a2b3c4d5e6f';
const WORKER = 'w2-0123456789abcdef0123456789abcdef';

describe('summarizeArgs — an id is never the subject', () => {
  it.each<[string, Record<string, unknown>, string]>([
    ['document_open', { document_id: 'doc_9f2c' }, ''],
    ['document_open', { document_id: UUID, file_name: 'fattura.pdf' }, 'fattura.pdf'],
    ['read_tool_output', { tool_call_id: 'call_abc', offset: 0 }, ''],
    ['tool_poll', { task_id: UUID }, ''],
    ['shell_poll', { shell_id: 'sh-1' }, ''],
    ['shell_kill', { shell_id: 'sh-1' }, ''],
    ['swarm_status', { child_id: WORKER, tail_events: 5 }, ''],
    ['board', { action: 'move', before: 'card-9', id: 'card-1' }, ''],
    ['board', { action: 'add', label: 'Spesa' }, 'Spesa'],
    ['board', { action: 'search', query: 'affitto' }, 'affitto'],
    ['task', { action: 'cancel', task_id: UUID }, ''],
    ['task', { action: 'schedule', payload: { title: 'Riordino' } }, 'Riordino'],
    ['mail_follow', { action: 'follow', account_id: 'a-1', message_id: 'm-1' }, ''],
    ['video_generate', { job_id: 'job-1' }, ''],
    ['video_generate', { first_frame_asset_id: 'a', prompt: 'un gatto' }, 'un gatto'],
    ['image_generate', { reference_asset_ids: ['a'], prompt: 'un faro' }, 'un faro'],
    ['ask_user', { kind: 'choice', proxied_from_child_id: 'w2', question: 'Quale?' }, 'Quale?'],
    ['calendar__create_event', { calendarId: 'primary', summary: 'Pranzo' }, 'Pranzo'],
    ['mail__get_message', { messageId: 'm-1' }, ''],
    ['crm__link', { ids: 'a,b', account_ID: 'x' }, ''],
    ['generic_tool', { ref: 'call_abc', title: 'Verbale' }, 'Verbale'],
    ['generic_tool', { ref: 'toolu_01A' }, ''],
    ['generic_tool', { ref: UUID.toUpperCase() }, ''],
    ['generic_tool', { ref: WORKER }, ''],
    ['generic_tool', { ref: 'w1' }, ''],
    ['generic_tool', { ref: 'w3c validator' }, 'w3c validator'],
  ])('%s %o → "%s"', (tool, args, expected) => {
    expect(summarizeArgs(tool, JSON.stringify(args))).toBe(expected);
  });
});

// internal/documents/staged_path.go: "documents/document-<24 hex>", under /workspace in the box.
describe('summarizeArgs — a staged document is named by its file', () => {
  const dir = 'documents/document-0123456789abcdef01234567';

  it.each<[string, Record<string, unknown>, string]>([
    ['read_file', { path: `/workspace/${dir}/offerta.pdf` }, 'offerta.pdf'],
    ['read_file', { path: `${dir}/offerta.pdf` }, 'offerta.pdf'],
    [
      'shell_exec',
      { command: `pdftotext "/workspace/${dir}/offerta.pdf" - | grep -c IVA "${dir}/offerta.pdf"` },
      'pdftotext "offerta.pdf" - | grep -c IVA "offerta.pdf"',
    ],
    ['read_file', { path: `/workspace/${dir}` }, ''],
    ['read_file', { path: `/workspace/${dir}/` }, ''],
    ['memory_recall', { query: `/workspace/${dir}` }, 'recall'],
    ['task', { payload: { title: `Leggi ${dir}/offerta.pdf` } }, 'Leggi offerta.pdf'],
    ['read_file', { path: '/workspace/documents/offerta.pdf' }, '/workspace/documents/offerta.pdf'],
    [
      'read_file',
      { path: '/workspace/documents/document-2026/a.pdf' },
      '/workspace/documents/document-2026/a.pdf',
    ],
  ])('%s %o → "%s"', (tool, args, expected) => {
    expect(summarizeArgs(tool, JSON.stringify(args))).toBe(expected);
  });
});

describe('summarizeArgs — words for a person, not for the machine', () => {
  it.each<[string, Record<string, unknown>, string]>([
    ['tool_search', { query: 'select:web_search,crm__new_workbook' }, ''],
    ['skill', { action: 'use', name: 'report-visite' }, 'report-visite'],
    ['skill', { action: 'list', query: 'visite' }, ''],
    ['skill_manage', { action: 'install', source: 'owner/repo' }, ''],
    [
      'web_fetch',
      { url: 'https://www.idealo.it/confronta-prezzi/2144/mini-pc.html?q=1' },
      'idealo.it',
    ],
    ['web_fetch', { url: 'http://docs.example.org:8080/a' }, 'docs.example.org'],
    ['web_fetch', { url: 'mini pc sotto 400 euro' }, ''],
    ['web_fetch', { url: 'file:///etc/hosts' }, ''],
    ['office__run', { action: 'home.insertSheet' }, ''],
    ['office__run', { Command: 'home.insertSheet', path: 'conti.xlsx' }, 'conti.xlsx'],
    ['crm__call', { method: 'GET', op: 'x', operation: 'y', name: 'Rossi' }, 'Rossi'],
    ['generic_tool', { action: 'list' }, ''],
    ['generic_tool', { operational_note: 'turno' }, 'turno'],
    ['shell_exec', { command: 'ls -la' }, 'ls -la'],
    ['sandbox_exec', { command: 'pwd' }, 'pwd'],
  ])('%s %o → "%s"', (tool, args, expected) => {
    expect(summarizeArgs(tool, JSON.stringify(args))).toBe(expected);
  });
});

it('reads a page’s site on a browser with no URL.parse', () => {
  vi.spyOn(URL, 'parse').mockImplementation(() => {
    throw new TypeError('URL.parse is not a function');
  });
  expect(summarizeArgs('web_fetch', '{"url":"https://www.idealo.it/a"}')).toBe('idealo.it');
  expect(summarizeArgs('web_fetch', '{"url":"non un indirizzo"}')).toBe('');
  vi.restoreAllMocks();
});

describe('summarizeArgs — a job’s sheet names files', () => {
  it.each<[string, Record<string, unknown>, string]>([
    ['send_file', { path: '/workspace/artifacts/confronto.xlsx' }, 'confronto.xlsx'],
    ['send_file', { path: 'artifacts/confronto.xlsx' }, 'confronto.xlsx'],
    ['read_file', { path: '/workspace/docs/' }, 'docs'],
    ['read_file', { path: '/workspace' }, ''],
    ['fs_read', { path: '/workspace/a/b c.md' }, 'b c.md'],
    ['shell_exec', { command: '/workspace/run.sh --out /tmp/a' }, '/workspace/run.sh --out /tmp/a'],
    ['web_search', { query: 'pro/contro' }, 'pro/contro'],
  ])('%s %o → "%s"', (tool, args, expected) => {
    expect(summarizeArgs(tool, JSON.stringify(args), true)).toBe(expected);
  });

  it('cuts a long path to its name, not to its beginning', () => {
    const path = `/workspace/${'cartella/'.repeat(20)}confronto.xlsx`;
    expect(summarizeArgs('read_file', JSON.stringify({ path }), true)).toBe('confronto.xlsx');
  });
});
