import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { HttpError } from '../../../api/json';
import { servePhone } from '../../../test/settingsServer';
import type { McpProbeResult, McpServerRow } from '../../mcpApi';
import { answer, back, bar, draw, row, server } from './harness';

// What is typed on a connector's page, or on the page that adds one, and leaving it.

const fetchMcpServers = vi.fn();
const installMcpServer = vi.fn();
const setMcpServerEnv = vi.fn();
const removeMcpServer = vi.fn();

vi.mock('../../../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: true, answered: true }),
}));
vi.mock('../../mcpApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../mcpApi')>()),
  fetchMcpServers: () => fetchMcpServers() as Promise<readonly McpServerRow[]>,
  fetchConnectorTools: () => Promise.resolve([]),
  probeMcpServer: (name: string): Promise<McpProbeResult> => Promise.resolve(answer(name, 'ready')),
  installMcpServer: (request: unknown) => installMcpServer(request) as Promise<unknown>,
  setMcpServerEnv: (name: string, env: readonly string[]) =>
    setMcpServerEnv(name, env) as Promise<unknown>,
  removeMcpServer: (name: string) => removeMcpServer(name) as Promise<void>,
}));
vi.mock('../../mcpAuthApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../mcpAuthApi')>()),
  fetchMcpAuthorization: () => Promise.resolve({ supported: false, authorized: false }),
}));

const QUESTION = { name: 'You have unsaved changes' };
const question = () => screen.queryByRole('dialog');

beforeEach(() => {
  servePhone(true);
  fetchMcpServers
    .mockReset()
    .mockResolvedValue([
      server('local', { envKeys: [{ key: 'API_KEY', redacted: true }] }),
      server('remote', { runtime: 'remote_http' }),
    ]);
  installMcpServer.mockReset().mockResolvedValue({ name: 'x', envKeys: [] });
  setMcpServerEnv.mockReset().mockResolvedValue({ name: 'local', envKeys: [] });
});

afterEach(() => {
  vi.unstubAllGlobals();
});

async function openEditor(name: string) {
  const view = draw({ surface: 'governance', page: 'mcp' });
  fireEvent.click(await row(name));
  fireEvent.click(await screen.findByRole('button', { name: 'Edit environment', hidden: true }));
  return view;
}

describe('typed keys and headers', () => {
  it.each([
    ['local', 'API_KEY'],
    ['local', 'New variable name'],
    ['remote', 'Header name'],
  ])('ask before they are left (%s, %s), and stay', async (name, label) => {
    const { router } = await openEditor(name);
    const field = screen.getByLabelText(label, { selector: 'input' });
    fireEvent.change(field, { target: { value: 'typed' } });
    await back(router);
    const dialog = await screen.findByRole('dialog', QUESTION);
    fireEvent.click(within(dialog).getByRole('button', { name: /stay/i }));
    await waitFor(() => {
      expect(question()).toBeNull();
    });
    expect((field as HTMLInputElement).value).toBe('typed');
    expect(bar()).toBe(name);
  });

  it('ask on the way to another page or area too', async () => {
    const { router } = await openEditor('remote');
    fireEvent.change(screen.getByLabelText('Header name'), { target: { value: 'X-Key' } });
    await act(() => router.navigate('/', { state: { surface: 'chat' } }));
    expect(await screen.findByRole('dialog', QUESTION)).toBeTruthy();
  });

  it('do not ask when nothing was typed, or once saved', async () => {
    const { router } = await openEditor('local');
    await back(router);
    await row('local');
    expect(question()).toBeNull();
    fireEvent.click(await row('local'));
    fireEvent.click(await screen.findByRole('button', { name: 'Edit environment', hidden: true }));
    fireEvent.change(screen.getByLabelText('API_KEY', { selector: 'input' }), {
      target: { value: 'new-key' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }));
    await screen.findByText('Keys and headers');
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Save changes' })).toBeNull();
    });
    await back(router);
    await row('local');
    expect(question()).toBeNull();
  });
});

// What was typed belongs to the connector: once it is removed there is nothing left to ask about.
describe('“Remove” with text in the editor', () => {
  const removeTyped = async (name: string, label: string) => {
    const view = await openEditor(name);
    fireEvent.change(screen.getByLabelText(label, { selector: 'input' }), {
      target: { value: 'typed' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Remove', hidden: true }));
    fireEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Remove' }),
    );
    return view;
  };

  it.each([
    ['local', 'API_KEY', 'remote'],
    ['remote', 'Header name', 'local'],
  ])('leads to the list without a question (%s, %s)', async (name, label, other) => {
    removeMcpServer.mockImplementation(() => {
      fetchMcpServers.mockResolvedValue([server(other)]);
      return Promise.resolve();
    });
    const { router } = await removeTyped(name, label);
    await waitFor(() => {
      expect(router.state.location.state).toEqual({ surface: 'governance', page: 'mcp' });
    });
    expect(await row(other)).toBeTruthy();
    expect(question()).toBeNull();
    expect(screen.queryByText('This connector is no longer there.')).toBeNull();
  });

  it('keeps the page, the text and the question when it is refused', async () => {
    removeMcpServer.mockRejectedValue(new HttpError(500, 'boom'));
    const { router } = await removeTyped('local', 'API_KEY');
    const dialog = await screen.findByRole('alertdialog');
    await within(dialog).findByRole('alert');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Keep' }));
    await waitFor(() => {
      expect(screen.queryByRole('alertdialog')).toBeNull();
    });
    expect(screen.getByLabelText<HTMLInputElement>('API_KEY', { selector: 'input' }).value).toBe(
      'typed',
    );
    await back(router);
    expect(await screen.findByRole('dialog', QUESTION)).toBeTruthy();
  });
});

describe('adding a connector', () => {
  const add = async () => {
    const view = draw({ surface: 'governance', page: 'mcp' });
    await row('local');
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    await screen.findByLabelText('Command');
    return view;
  };
  const type = (label: string, value: string) => {
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
  };
  const submit = () => {
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
  };

  it('has a page of its own, titled Add, with no close cross', async () => {
    const { router } = await add();
    expect(screen.getByRole('region', { name: 'Add' })).toBeTruthy();
    expect(bar()).toBe('Add');
    expect(router.state.location.state).toMatchObject({ page: 'mcp/+' });
    expect(screen.queryByRole('button', { name: 'Close' })).toBeNull();
    await back(router);
    expect(await screen.findByRole('button', { name: 'Add' })).toHaveFocus();
    expect(question()).toBeNull();
  });

  it('asks before a half-filled one is left', async () => {
    const { router } = await add();
    type('Name', 'mine');
    await back(router);
    expect(await screen.findByRole('dialog', QUESTION)).toBeTruthy();
  });

  it('adds, then shows the list without asking', async () => {
    const { router } = await add();
    type('Name', 'mine');
    type('Command', 'mine-server');
    submit();
    await row('local');
    expect(question()).toBeNull();
    expect(router.state.location.state).toEqual({ surface: 'governance', page: 'mcp' });
  });

  it('keeps the text of a refused one, with the server’s reason in the details', async () => {
    installMcpServer.mockRejectedValue(new HttpError(502, 'mcp classify: unknown type'));
    const { router, container } = await add();
    type('Name', 'mine');
    type('Command', 'mine-server');
    submit();
    expect((await screen.findByRole('alert')).textContent).toContain(
      'The connector was not added.',
    );
    expect(screen.getByRole('alert').textContent).not.toContain('classify');
    expect(container.querySelector('details')?.textContent).toContain('mcp classify: unknown type');
    expect(screen.getByLabelText<HTMLInputElement>('Command').value).toBe('mine-server');
    await back(router);
    expect(await screen.findByRole('dialog')).toBeTruthy();
  });

  it('leaves without asking on Cancel', async () => {
    await add();
    type('Name', 'mine');
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    await row('local');
    expect(question()).toBeNull();
  });

  it('takes nobody back when its answer arrives after the page was left', async () => {
    let done: () => void = () => undefined;
    installMcpServer.mockImplementation(
      () =>
        new Promise((resolve) => {
          done = () => {
            resolve({ name: 'mine', envKeys: [] });
          };
        }),
    );
    const { router } = await add();
    type('Name', 'mine');
    type('Command', 'mine-server');
    submit();
    await act(() => router.navigate('/', { state: { surface: 'governance', page: 'mcp/local' } }));
    fireEvent.click(await screen.findByRole('button', { name: /leave/i }));
    await waitFor(() => {
      expect(bar()).toBe('local');
    });
    await act(async () => {
      done();
      await new Promise((resolve) => setTimeout(resolve, 50));
    });
    expect(bar()).toBe('local');
  });

  // The person asked to leave, and the question said they go on once it is added: one step, to
  // the list, not two.
  it('goes on to the list, one step, when the answer arrives under the question', async () => {
    let done: () => void = () => undefined;
    installMcpServer.mockImplementation(
      () =>
        new Promise((resolve) => {
          done = () => {
            resolve({ name: 'mine', envKeys: [] });
          };
        }),
    );
    const { router } = draw({ surface: 'governance' });
    fireEvent.click(await row('Connectors'));
    await row('local');
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    await screen.findByLabelText('Command');
    type('Name', 'mine');
    type('Command', 'mine-server');
    submit();
    await back(router);
    await screen.findByRole('dialog', { name: 'Saving your changes' });
    await act(async () => {
      done();
      await new Promise((resolve) => setTimeout(resolve, 50));
    });
    expect(await row('local')).toBeTruthy();
    expect(question()).toBeNull();
    await new Promise((resolve) => setTimeout(resolve, 50));
    // One step: on the connectors' list, not on the area's.
    expect(router.state.location.state).toMatchObject({ page: 'mcp' });
  });
});

describe('a save answered under the question', () => {
  it('takes the person where they asked to go', async () => {
    let done: () => void = () => undefined;
    setMcpServerEnv.mockImplementation(
      () =>
        new Promise((resolve) => {
          done = () => {
            resolve({ name: 'local', envKeys: [] });
          };
        }),
    );
    const { router } = await openEditor('local');
    fireEvent.change(screen.getByLabelText('API_KEY', { selector: 'input' }), {
      target: { value: 'new-key' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }));
    await back(router);
    await screen.findByRole('dialog', { name: 'Saving your changes' });
    await act(async () => {
      done();
      await new Promise((resolve) => setTimeout(resolve, 50));
    });
    await row('local');
    expect(question()).toBeNull();
    expect(router.state.location.state).toEqual({ surface: 'governance', page: 'mcp' });
  });
});
