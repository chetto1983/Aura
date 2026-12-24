import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '../../i18n/i18n';
import type { WhatsAppConnectStatus } from '../mcpApi';

// WhatsAppConnect test — the cockpit "Link device" section. It mocks the connect API to drive
// each status state: connected (number + Unlink → logout → invalidate), waiting_qr (the QR <img>
// + scan instructions), and the status-query error (the graceful bridge-offline note). It also
// covers the isWhatsAppServer recipe/source/name heuristic.

const whatsappConnectStatus = vi.fn();
const whatsappConnectLogout = vi.fn();

vi.mock('../mcpApi', async () => {
  const actual = await vi.importActual<typeof import('../mcpApi')>('../mcpApi');
  return {
    WHATSAPP_CONNECT_QR_PATH: '/api/connect/whatsapp/qr.png',
    isWhatsAppServer: actual.isWhatsAppServer,
    whatsappConnectStatus: (...a: unknown[]) => whatsappConnectStatus(...a) as Promise<unknown>,
    whatsappConnectLogout: (...a: unknown[]) => whatsappConnectLogout(...a) as Promise<void>,
  };
});

const { WhatsAppConnect } = await import('../WhatsAppConnect');
const { isWhatsAppServer } = await import('../mcpApi');

function client() {
  return new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
}

function Wrapper({ children, qc }: { children: ReactNode; qc: QueryClient }) {
  return <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
}

function renderConnect() {
  const qc = client();
  render(<WhatsAppConnect />, { wrapper: ({ children }) => <Wrapper qc={qc}>{children}</Wrapper> });
  return qc;
}

const CONNECTED: WhatsAppConnectStatus = {
  state: 'connected',
  paired: true,
  jid: '393331234567@s.whatsapp.net',
  connected: true,
  qrAvailable: false,
};

const WAITING: WhatsAppConnectStatus = {
  state: 'waiting_qr',
  paired: false,
  jid: '',
  connected: true,
  qrAvailable: true,
};

describe('isWhatsAppServer', () => {
  it('matches by name, recipe source, and source substring; rejects others', () => {
    expect(isWhatsAppServer({ name: 'whatsapp', source: '' })).toBe(true);
    expect(isWhatsAppServer({ name: 'wa', source: 'recipe:whatsapp' })).toBe(true);
    expect(isWhatsAppServer({ name: 'wa', source: 'ghcr.io/.../whatsapp-mcp' })).toBe(true);
    expect(isWhatsAppServer({ name: 'github', source: 'recipe:github' })).toBe(false);
    expect(isWhatsAppServer({ name: 'filesystem', source: 'manual' })).toBe(false);
  });
});

describe('WhatsAppConnect', () => {
  beforeEach(() => {
    whatsappConnectStatus.mockReset();
    whatsappConnectLogout.mockReset();
  });
  afterEach(() => {
    vi.clearAllMocks();
  });

  it('has the connector looked at again when the phone is unlinked, not on every status', async () => {
    whatsappConnectStatus.mockResolvedValueOnce(CONNECTED).mockResolvedValue(WAITING);
    whatsappConnectLogout.mockResolvedValue(undefined);
    const qc = client();
    const invalidate = vi.spyOn(qc, 'invalidateQueries');
    const probes = { queryKey: ['governance', 'mcp', 'probe'] };
    render(<WhatsAppConnect />, {
      wrapper: ({ children }) => <Wrapper qc={qc}>{children}</Wrapper>,
    });
    const unlink = await screen.findByRole('button', { name: 'Unlink' });
    expect(invalidate).not.toHaveBeenCalledWith(probes);
    fireEvent.click(unlink);
    await waitFor(() => {
      expect(invalidate).toHaveBeenCalledWith(probes);
    });
  });

  it('shows Connected + the number + an Unlink button when paired', async () => {
    whatsappConnectStatus.mockResolvedValue(CONNECTED);
    renderConnect();

    expect(await screen.findByText('Connected')).toBeTruthy();
    expect(screen.getByText('+393331234567')).toBeTruthy();
    expect(screen.queryByText(/whatsapp\.net/)).toBeNull();
    expect(screen.getByRole('button', { name: 'Unlink' })).toBeTruthy();
    // The QR image must NOT render in the connected state.
    expect(screen.queryByRole('img')).toBeNull();
  });

  it('Unlink fires the logout mutation', async () => {
    whatsappConnectStatus.mockResolvedValue(CONNECTED);
    whatsappConnectLogout.mockResolvedValue(undefined);
    renderConnect();

    const unlink = await screen.findByRole('button', { name: 'Unlink' });
    fireEvent.click(unlink);
    await waitFor(() => {
      expect(whatsappConnectLogout).toHaveBeenCalledTimes(1);
    });
  });

  it('shows the QR image + scan instructions while waiting for a scan, even when the socket is connected', async () => {
    whatsappConnectStatus.mockResolvedValue(WAITING);
    renderConnect();

    const img = await screen.findByRole('img');
    expect(img.getAttribute('src')).toContain('/api/connect/whatsapp/qr.png');
    expect(img.getAttribute('src')).toContain('ts=');
    expect(screen.getByText(/Linked Devices/i)).toBeTruthy();
    // Not connected → no Unlink button.
    expect(screen.queryByRole('button', { name: 'Unlink' })).toBeNull();
  });

  it('advances the QR cache-bust tick over time while waiting', async () => {
    whatsappConnectStatus.mockResolvedValue(WAITING);
    renderConnect();

    const before = (await screen.findByRole('img')).getAttribute('src');
    expect(before).toContain('ts=0');

    // After one QR tick interval (~3s, the component's QR_TICK_MS) the cache-bust ts advances
    // so the rotated QR re-fetches.
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 3200));
    });
    await waitFor(() => {
      const after = screen.getByRole('img').getAttribute('src');
      expect(after).not.toBe(before);
    });
  });

  it('says in plain words that WhatsApp does not answer when the status query errors', async () => {
    whatsappConnectStatus.mockRejectedValue(new Error('HTTP 503'));
    renderConnect();

    expect(await screen.findByText(/WhatsApp is not answering/i)).toBeTruthy();
    expect(screen.queryByRole('img')).toBeNull();
  });
  it('offers a new code while waiting, because the one on screen is probably dead', async () => {
    // A pairing code lasts about a minute; an operator opening this panel later is looking
    // at a code that renders perfectly and scans into nothing. Logout re-arms pairing on
    // the bridge, so it is the only lever that produces a live code without restarting the
    // container — which is what the operator had to do before.
    whatsappConnectStatus.mockResolvedValue({ paired: false, jid: '', state: 'waiting_qr' });
    whatsappConnectLogout.mockResolvedValue(undefined);
    renderConnect();

    const button = await screen.findByRole('button', { name: 'New code' });
    fireEvent.click(button);
    await waitFor(() => {
      expect(whatsappConnectLogout).toHaveBeenCalled();
    });
  });
});
