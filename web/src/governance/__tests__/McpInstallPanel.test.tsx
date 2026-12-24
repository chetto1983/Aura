import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '../../i18n/i18n';
import type { McpWriteResponse } from '../mcpApi';
import { InDataRouter } from '../../test/dataRouter';

// McpInstallPanel test (MCPW-01). It mocks installMcpServer so it can assert:
//  - the live PREVIEW shows the CLI-equivalent + the `Will write to:` destination,
//  - the CLI-equivalent updates live as the operator types a custom launch,
//  - a duplicate name disables Install with an aria-invalid field error AND fires no request.

const installMcpServer = vi.fn();

vi.mock('../mcpApi', () => ({
  installMcpServer: (...a: unknown[]) => installMcpServer(...a) as Promise<McpWriteResponse>,
}));

const { McpInstallPanel } = await import('../McpInstallPanel');

function client() {
  return new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
}

function renderPanel(
  props: { existingNames?: readonly string[]; onClose?: () => void },
  qc = client(),
) {
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={qc}>
      <InDataRouter>{children}</InDataRouter>
    </QueryClientProvider>
  );
  return render(
    <McpInstallPanel
      existingNames={props.existingNames ?? []}
      onClose={props.onClose ?? (() => undefined)}
    />,
    { wrapper: Wrapper },
  );
}

describe('McpInstallPanel (MCPW-01)', () => {
  beforeEach(() => {
    installMcpServer.mockReset();
    installMcpServer.mockResolvedValue({ name: 'mytool', envKeys: [] });
  });
  afterEach(() => {
    vi.clearAllMocks();
  });

  // The hosted-connector shape (Slack, Notion, Linear). Until this mode existed the write
  // layer accepted `url`/`type` but no cockpit control could express it, so a hosted
  // connector was unaddable from the cockpit however well the authorization flow worked.
  it('installs a remote HTTP server by URL', async () => {
    renderPanel({});
    fireEvent.click(screen.getByRole('radio', { name: 'A web address', checked: false }));
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'slack' } });
    fireEvent.change(screen.getByLabelText('Address'), {
      target: { value: 'https://mcp.slack.com/mcp' },
    });

    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    await waitFor(() => {
      expect(installMcpServer).toHaveBeenCalledTimes(1);
    });
    expect(installMcpServer).toHaveBeenCalledWith(
      expect.objectContaining({
        name: 'slack',
        url: 'https://mcp.slack.com/mcp',
        // The wire value is mcp.ServerTypeStreamableHTTP (internal/mcp/managed_config.go) —
        // `streamable_http`, underscore. This assertion once read `streamable-http`, which
        // pinned an invented spelling: every cockpit install of a hosted connector came back
        // 502 "mcp classify: unknown type" while this test stayed green.
        type: 'streamable_http',
      }),
    );
  });

  // A refused install must say WHY. The panel used to render the board's generic
  // "could not load this card" for every failure, which hid the server's own sentence and
  // made a wrong-payload bug look like a runtime outage.
  it('keeps the server reason in the technical details when the install is refused', async () => {
    const { HttpError } = await import('../../api/json');
    installMcpServer.mockRejectedValue(
      new HttpError(502, 'mcp classify: unknown type "streamable-http"'),
    );
    renderPanel({});
    fireEvent.click(screen.getByRole('radio', { name: 'A web address', checked: false }));
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'slack' } });
    fireEvent.change(screen.getByLabelText('Address'), {
      target: { value: 'https://mcp.slack.com/mcp' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));

    expect((await screen.findByRole('alert')).textContent).toBe(
      'The connector was not added. The reason is in Technical details.',
    );
    expect(screen.getByText(/mcp classify: unknown type/).closest('details')).not.toBeNull();
  });

  // A 409 means the name was taken since the panel opened (another session, or the CLI), so
  // `existingNames` could not have caught it. It reads as the same duplicate-name sentence.
  it('words a 409 as the duplicate-name message', async () => {
    const { HttpError } = await import('../../api/json');
    installMcpServer.mockRejectedValue(new HttpError(409, ''));
    renderPanel({});
    fireEvent.click(screen.getByRole('radio', { name: 'A web address', checked: false }));
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'slack' } });
    fireEvent.change(screen.getByLabelText('Address'), {
      target: { value: 'https://mcp.slack.com/mcp' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));

    expect(await screen.findByText(/A connector called "slack" already exists/)).toBeTruthy();
  });

  // A failed install can still have saved its row: a proxy that stopped waiting on a slow
  // mount, or a name another session took. The board refreshes either way, so the row shows.
  it('refreshes the board when an install fails', async () => {
    const { HttpError } = await import('../../api/json');
    installMcpServer.mockRejectedValue(new HttpError(502, 'bad gateway'));
    const qc = client();
    const invalidate = vi.spyOn(qc, 'invalidateQueries');
    renderPanel({}, qc);
    fireEvent.click(screen.getByRole('radio', { name: 'A web address', checked: false }));
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'slack' } });
    fireEvent.change(screen.getByLabelText('Address'), {
      target: { value: 'https://mcp.slack.com/mcp' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));

    await waitFor(() => {
      expect(invalidate).toHaveBeenCalledWith({ queryKey: ['governance', 'mcp'] });
    });
  });

  // The URL is where an identity's OAuth token will be sent. A plaintext one hands it to
  // anyone on the path, so Install stays disabled rather than saving a server that leaks.
  it('refuses a plaintext remote URL and fires no request', () => {
    renderPanel({});
    fireEvent.click(screen.getByRole('radio', { name: 'A web address', checked: false }));
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'slack' } });
    fireEvent.change(screen.getByLabelText('Address'), {
      target: { value: 'http://mcp.slack.com/mcp' },
    });

    expect(screen.getByRole('button', { name: 'Add' }).hasAttribute('disabled')).toBe(true);
    expect(installMcpServer).not.toHaveBeenCalled();
  });

  it.each(['A program', 'A web address'])(
    'shows no technician’s word outside its details (%s)',
    (kind) => {
      const { container } = renderPanel({});
      fireEvent.click(screen.getByRole('radio', { name: kind }));
      container.querySelector('details')?.remove();
      const shown = [
        container.textContent,
        ...[...container.querySelectorAll('input')].map((input) => input.placeholder),
      ].join(' ');
      for (const word of [/\bmcp\b/i, /\bserver\b/i, /\bprobe\b/i, /\btoken\b/i]) {
        expect(shown).not.toMatch(word);
      }
    },
  );

  it('starts with custom stdio, omits recipes, and shows the live preview', () => {
    renderPanel({});
    expect(screen.queryByRole('button', { name: 'Recipe' })).toBeNull();
    expect(screen.getByRole('radio', { name: 'A program', checked: true })).toBeTruthy();
    expect(screen.getByRole('radio', { name: 'A web address', checked: false })).toBeTruthy();
    expect(screen.getByLabelText('Command')).toBeTruthy();
    expect(screen.getByText('Equivalent command')).toBeTruthy();
    expect(screen.getByText('aura mcp add <name>')).toBeTruthy();
    expect(screen.getByText('Will be written to')).toBeTruthy();
    // The registry is a Postgres table now (migration 0101), not a file in a container.
    expect(screen.getByText('postgres: aura.mcp_server')).toBeTruthy();
  });

  it('updates the CLI-equivalent live when typing a custom command', () => {
    renderPanel({});
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'mytool' } });
    fireEvent.change(screen.getByLabelText('Command'), { target: { value: 'mytool-bin' } });
    expect(screen.getByText('aura mcp add mytool -- mytool-bin')).toBeTruthy();
  });

  // Audit A7: the preview is what an operator copies into a terminal, and it used to drop the
  // arguments — which for a resolver launch carry the package itself, so it named a command the
  // CLI would not run. Blank rows stay out; the panel does not send them either.
  it('carries the arguments into the CLI-equivalent, trimmed, blanks dropped', () => {
    renderPanel({});
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'calc' } });
    fireEvent.change(screen.getByLabelText('Command'), { target: { value: 'uvx' } });
    fireEvent.change(screen.getByLabelText('Argument 1'), { target: { value: '  --from ' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add argument' }));
    fireEvent.change(screen.getByLabelText('Argument 2'), {
      target: { value: 'git+https://example.test/calc.git' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Add argument' }));
    fireEvent.change(screen.getByLabelText('Argument 3'), { target: { value: 'calc' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add argument' })); // left blank

    expect(
      screen.getByText('aura mcp add calc -- uvx --from git+https://example.test/calc.git calc'),
    ).toBeTruthy();
  });

  // The command field explains what a resolver launch becomes, and how to name an executable
  // when it is not called like its package — the only way to install a git-hosted server.
  it('explains the resolver forms next to the command field', () => {
    renderPanel({});
    const hint = screen.getByText(/uvx --from <package> <program>/);
    // And the field points at it, so a screen reader announces the two together.
    expect(screen.getByLabelText('Command').getAttribute('aria-describedby')).toBe(hint.id);
  });

  it('disables Install + shows an aria-invalid error on a duplicate name, no request fires', () => {
    renderPanel({ existingNames: ['calendar'] });
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'calendar' } });
    fireEvent.change(screen.getByLabelText('Command'), { target: { value: 'uvx' } });
    const install = screen.getByRole('button', { name: 'Add' });
    expect(install.hasAttribute('disabled')).toBe(true);

    const nameField = screen.getByLabelText('Name');
    expect(nameField.getAttribute('aria-invalid')).toBe('true');
    expect(screen.getByRole('alert').textContent).toContain('already exists');

    fireEvent.click(install);
    expect(installMcpServer).not.toHaveBeenCalled();
  });

  it('Cancel calls onClose without a request', () => {
    const onClose = vi.fn();
    renderPanel({ onClose });
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(installMcpServer).not.toHaveBeenCalled();
  });

  it('fires a custom stdio install request with the command + trimmed args', async () => {
    const onClose = vi.fn();
    renderPanel({ onClose });
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'mytool' } });
    fireEvent.change(screen.getByLabelText('Command'), { target: { value: '  mytool-bin  ' } });
    fireEvent.change(screen.getByLabelText('Argument 1'), { target: { value: '  --flag  ' } });
    const install = screen.getByRole('button', { name: 'Add' });
    expect(install.hasAttribute('disabled')).toBe(false);
    fireEvent.click(install);
    await waitFor(() => {
      expect(installMcpServer).toHaveBeenCalledTimes(1);
    });
    expect(installMcpServer).toHaveBeenCalledWith({
      name: 'mytool',
      command: 'mytool-bin',
      args: ['--flag'],
    });
    await waitFor(() => {
      expect(onClose).toHaveBeenCalled();
    });
  });

  it('declares a box server with its first-start timeout, previewed as the CLI flags', async () => {
    renderPanel({});
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'fetch' } });
    fireEvent.change(screen.getByLabelText('Command'), { target: { value: 'uvx' } });
    fireEvent.change(screen.getByLabelText('Argument 1'), {
      target: { value: 'mcp-server-fetch==2026.8.18' },
    });
    expect(screen.queryByLabelText('Wait at the first start (seconds)')).toBeNull();
    fireEvent.click(screen.getByRole('radio', { name: "In each person's space", checked: false }));
    const timeout = screen.getByLabelText('Wait at the first start (seconds)');
    const install = screen.getByRole('button', { name: 'Add' });

    fireEvent.change(timeout, { target: { value: '601' } });
    expect(timeout.getAttribute('aria-invalid')).toBe('true');
    expect(install.hasAttribute('disabled')).toBe(true);

    fireEvent.change(timeout, { target: { value: '120' } });
    expect(
      screen.getByText(
        'aura mcp add fetch --box --init-timeout 120 -- uvx mcp-server-fetch==2026.8.18',
      ),
    ).toBeTruthy();
    fireEvent.click(install);
    await waitFor(() => {
      expect(installMcpServer).toHaveBeenCalledWith({
        name: 'fetch',
        command: 'uvx',
        args: ['mcp-server-fetch==2026.8.18'],
        runtime: 'box',
        initTimeoutSec: 120,
      });
    });
  });

  it('adds a new argument row and edits each argument independently', () => {
    renderPanel({});
    fireEvent.change(screen.getByLabelText('Argument 1'), { target: { value: 'first' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add argument' }));
    const second = screen.getByLabelText<HTMLInputElement>('Argument 2');
    fireEvent.change(second, { target: { value: 'second' } });
    expect(screen.getByLabelText<HTMLInputElement>('Argument 1').value).toBe('first');
    expect(second.value).toBe('second');
  });

  it('renders a spinner and marks Install aria-busy while the request is in flight', async () => {
    const onClose = vi.fn();
    let resolve: (value: McpWriteResponse) => void = () => undefined;
    installMcpServer.mockReturnValue(
      new Promise<McpWriteResponse>((res) => {
        resolve = res;
      }),
    );
    renderPanel({ existingNames: ['memory'], onClose });
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'mytool' } });
    fireEvent.change(screen.getByLabelText('Command'), { target: { value: 'mytool-bin' } });
    const install = screen.getByRole('button', { name: 'Add' });
    fireEvent.click(install);
    await waitFor(() => {
      expect(install.getAttribute('aria-busy')).toBe('true');
    });
    expect(screen.getByTestId('spinner')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Cancel' }).hasAttribute('disabled')).toBe(true);
    resolve({ name: 'mytool', envKeys: [] });
    await waitFor(() => {
      expect(onClose).toHaveBeenCalledTimes(1);
    });
  });

  // A non-HTTP failure (the network dropped) has no server sentence to show, so it falls back
  // to the install-specific wording — never the board's "could not load this card", which
  // describes a read that never happened here.
  it('shows the destructive error alert when the install request fails', async () => {
    installMcpServer.mockRejectedValueOnce(new Error('boom'));
    renderPanel({ existingNames: ['memory'] });
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'mytool' } });
    fireEvent.change(screen.getByLabelText('Command'), { target: { value: 'mytool-bin' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    await waitFor(() => {
      expect(screen.getByText('The connector was not added.')).toBeTruthy();
    });
    // The failed request still fired exactly once (no retry).
    expect(installMcpServer).toHaveBeenCalledTimes(1);
  });
});
