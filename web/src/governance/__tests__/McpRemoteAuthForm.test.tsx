import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../i18n/i18n';
import { HttpError } from '../../api/json';
import type { McpEnvChip, McpWriteResponse } from '../mcpApi';
import { InDataRouter } from '../../test/dataRouter';

// McpRemoteAuthForm: a remote server's credentials named as the vendor documents them (an HTTP
// header, a Bearer token, the OAuth settings), over the same env storage and four-state merge.

const setMcpServerEnv = vi.fn();

vi.mock('../mcpApi', () => ({
  setMcpServerEnv: (...a: unknown[]) => setMcpServerEnv(...a) as Promise<McpWriteResponse>,
}));

const { McpRemoteAuthForm } = await import('../McpRemoteAuthForm');

const MAPS_KEYS: readonly McpEnvChip[] = [
  { key: 'MCP_HEADER_X_GOOG_API_KEY', redacted: true },
  { key: 'GOOGLE_MAPS_API_KEY', redacted: true },
];

function renderForm(envKeys: readonly McpEnvChip[] = MAPS_KEYS) {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={qc}>
      <InDataRouter>{children}</InDataRouter>
    </QueryClientProvider>
  );
  return render(
    <McpRemoteAuthForm serverName="maps" envKeys={envKeys} onClose={() => undefined} />,
    {
      wrapper: Wrapper,
    },
  );
}

const t = (key: string, opts: Record<string, string> = {}) => i18n.t(key, opts);

function save() {
  fireEvent.click(screen.getByRole('button', { name: t('governance.mcp.env.save') }));
}

function addHeader(name: string) {
  fireEvent.change(screen.getByLabelText(t('governance.mcp.remote.headerName')), {
    target: { value: name },
  });
}

describe('McpRemoteAuthForm', () => {
  beforeEach(() => {
    setMcpServerEnv.mockReset();
    setMcpServerEnv.mockResolvedValue({ name: 'maps', envKeys: [] });
  });
  afterEach(() => {
    vi.clearAllMocks();
  });

  it('shows a stored header by its name and an ignored key as not sent, with no value field', () => {
    renderForm();
    expect(screen.getByLabelText('X-GOOG-API-KEY')).toBeTruthy();
    expect(screen.getByText('GOOGLE_MAPS_API_KEY')).toBeTruthy();
    expect(screen.getByText(t('governance.mcp.remote.notSent'))).toBeTruthy();
    expect(screen.queryByLabelText('GOOGLE_MAPS_API_KEY')).toBeNull();
    expect(
      screen.getByRole('button', {
        name: t('governance.mcp.env.removeKey', { key: 'GOOGLE_MAPS_API_KEY' }),
      }),
    ).toBeTruthy();
  });

  it('keeps an unchanged header under its stored key once the ignored key is deleted', async () => {
    renderForm();
    fireEvent.click(
      screen.getByRole('button', {
        name: t('governance.mcp.env.removeKey', { key: 'GOOGLE_MAPS_API_KEY' }),
      }),
    );
    save();
    await waitFor(() => {
      expect(setMcpServerEnv).toHaveBeenCalledWith('maps', [
        'MCP_HEADER_X_GOOG_API_KEY=${MCP_HEADER_X_GOOG_API_KEY}',
      ]);
    });
  });

  it('adds a header under its name as typed, with no stored-secret hint', async () => {
    renderForm([{ key: 'MCP_HEADER_X_GOOG_API_KEY', redacted: true }]);
    addHeader('X-Aura-Misura');
    fireEvent.click(screen.getByRole('button', { name: t('governance.mcp.remote.addHeader') }));
    fireEvent.change(screen.getByLabelText('X-Aura-Misura'), { target: { value: '1' } });
    expect(screen.getAllByText(t('governance.mcp.env.secretHint'))).toHaveLength(1);
    save();
    await waitFor(() => {
      expect(setMcpServerEnv).toHaveBeenCalledWith('maps', [
        'MCP_HEADER_X_GOOG_API_KEY=${MCP_HEADER_X_GOOG_API_KEY}',
        'MCP_HEADER_X-Aura-Misura=1',
      ]);
    });
  });

  it('refuses a header already set under another spelling, and an invalid name', () => {
    renderForm();
    const add = screen.getByRole('button', { name: t('governance.mcp.remote.addHeader') });
    addHeader('x-goog-api-key');
    expect(screen.getByText(t('governance.mcp.remote.headerDuplicate'))).toBeTruthy();
    expect((add as HTMLButtonElement).disabled).toBe(true);
    addHeader('X Goog');
    expect(screen.getByText(t('governance.mcp.remote.headerInvalid'))).toBeTruthy();
    expect((add as HTMLButtonElement).disabled).toBe(true);
  });

  it('submits no Bearer token when the field is left empty', async () => {
    renderForm([]);
    save();
    await waitFor(() => {
      expect(setMcpServerEnv).toHaveBeenCalledWith('maps', []);
    });
  });

  it('submits the Bearer token typed in its field', async () => {
    renderForm([]);
    fireEvent.change(screen.getByLabelText(t('governance.mcp.remote.bearerHeading')), {
      target: { value: 'tok' },
    });
    save();
    await waitFor(() => {
      expect(setMcpServerEnv).toHaveBeenCalledWith('maps', ['MCP_BEARER_TOKEN=tok']);
    });
  });

  // The cockpit never receives a stored value: a header with no secret marker was stored empty
  // by any later save (final review, 2026-12-13).
  it('keeps a stored header with no secret marker when it is left untouched', async () => {
    renderForm([{ key: 'MCP_HEADER_X-Tenant-Id', redacted: false }]);
    expect(screen.getByText(t('governance.mcp.env.storedHint'))).toBeTruthy();
    save();
    await waitFor(() => {
      expect(setMcpServerEnv).toHaveBeenCalledWith('maps', [
        'MCP_HEADER_X-Tenant-Id=${MCP_HEADER_X-Tenant-Id}',
      ]);
    });
  });

  it('shows a stored header Aura cannot send as not sent', () => {
    renderForm([{ key: 'MCP_HEADER_X Goog', redacted: false }]);
    expect(screen.getByText('MCP_HEADER_X Goog')).toBeTruthy();
    expect(screen.getByText(t('governance.mcp.remote.notSent'))).toBeTruthy();
  });

  it('adds only an OAuth setting Aura reads', () => {
    renderForm([]);
    const field = screen.getByLabelText(t('governance.mcp.env.addKeyLabel'));
    const add = screen.getByRole('button', { name: t('governance.mcp.env.addKey') });
    fireEvent.change(field, { target: { value: 'MCP_OAUTH_CLIENTID' } });
    expect((add as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(field, { target: { value: 'mcp_oauth_client_id' } });
    expect((add as HTMLButtonElement).disabled).toBe(false);
  });

  it('keeps the OAuth settings under Advanced', () => {
    renderForm([{ key: 'MCP_OAUTH_CLIENT_ID', redacted: true }]);
    const field = screen.getByLabelText('MCP_OAUTH_CLIENT_ID');
    expect(field.closest('details')).not.toBeNull();
    expect(screen.getByText(t('governance.mcp.remote.oauthHeading'))).toBeTruthy();
  });

  it('names an ignored key in the cockpit language, not the server sentence', async () => {
    setMcpServerEnv.mockRejectedValue(
      new HttpError(400, 'MCP server "maps" is remote, so GOOGLE_MAPS_API_KEY is never sent.', '', {
        code: 'remote_env_ignored',
        key: 'GOOGLE_MAPS_API_KEY',
      }),
    );
    renderForm();
    save();
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain(
      t('governance.mcp.remote.ignored', { key: 'GOOGLE_MAPS_API_KEY' }),
    );
    expect(alert.textContent).not.toContain('MCP server "maps"');
  });
});
