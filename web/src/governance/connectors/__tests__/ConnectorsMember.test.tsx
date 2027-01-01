import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import { servePhone } from '../../../test/settingsServer';
import type { McpProbeResult } from '../../mcpApi';
import { answer, draw, row, server } from './harness';

// What a member has of the connectors: those in use, and their own account on each. The set, the
// switch, the keys and the removal are the administrator's.

vi.mock('../../../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: false, answered: true }),
}));
vi.mock('../../mcpApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../mcpApi')>()),
  fetchMcpServers: () =>
    Promise.resolve([
      server('whatsapp', { source: 'recipe:whatsapp', title: { it: 'WhatsApp', en: 'WhatsApp' } }),
      server('linear'),
      server('old', { startupState: 'disabled' }),
    ]),
  fetchConnectorTools: () => Promise.resolve([]),
  probeMcpServer: (name: string): Promise<McpProbeResult> =>
    Promise.resolve(answer(name, 'sign_in')),
  whatsappConnectStatus: () => Promise.resolve({ paired: false, connected: false }),
}));
vi.mock('../../mcpAuthApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../mcpAuthApi')>()),
  fetchMcpAuthorization: () => Promise.resolve({ supported: true, authorized: false }),
}));

beforeEach(() => {
  servePhone(true);
});
afterEach(() => {
  vi.unstubAllGlobals();
});

it('lists those in use, with none to add', async () => {
  draw({ surface: 'governance', page: 'mcp' });
  expect(await row('WhatsApp')).toBeTruthy();
  expect(screen.queryByText('old')).toBeNull();
  expect(screen.queryByRole('button', { name: 'Add' })).toBeNull();
});

it('shows a member the code that links their WhatsApp number', async () => {
  draw({ surface: 'governance', page: 'mcp' });
  fireEvent.click(await row('WhatsApp'));
  expect((await screen.findByRole('img')).getAttribute('src')).toContain(
    '/api/connect/whatsapp/qr.png',
  );
  expect(screen.queryByRole('switch')).toBeNull();
});

it('offers a member their account on a connector, and none of its settings', async () => {
  const { container } = draw({ surface: 'governance', page: 'mcp/linear' });
  expect(await screen.findByRole('button', { name: 'Connect' })).toBeTruthy();
  expect(screen.queryByRole('switch')).toBeNull();
  expect(container.textContent).not.toContain('Edit environment');
  expect(container.textContent).not.toContain('Remove');
});
