/* eslint-disable react-refresh/only-export-components */
import { act, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import '../../../i18n/i18n';
import { useAreaBar } from '../../../shell/area/areaShell';
import GovernanceWorkspace from '../../GovernanceWorkspace';
import type { McpProbeResult, McpServerRow } from '../../mcpApi';

// Strumenti with the phone's bar beside it, as the shell draws them. The data layer is mocked by
// the test that imports this.

export function server(name: string, over: Partial<McpServerRow> = {}): McpServerRow {
  return {
    name,
    source: 'manual',
    trust: 'trusted_recipe',
    riskPolicy: 'trusted_recipe',
    runtime: 'local',
    startupState: 'ready',
    authStatus: 'ok',
    profiles: [],
    envKeys: [],
    removable: true,
    ...over,
  };
}

export const answer = (
  name: string,
  state: string,
  over: Partial<McpProbeResult> = {},
): McpProbeResult => ({
  name,
  ok: state === 'ready' || state === 'connected',
  tool_count: state === 'ready' ? 3 : 0,
  detail: state === 'ready' ? 'ok (3 tools)' : '',
  state: state as NonNullable<McpProbeResult['state']>,
  ...over,
});

function Bar() {
  const { title } = useAreaBar('governance');
  return <p data-testid="bar">{title}</p>;
}

export function draw(state: object = { surface: 'governance' }) {
  const router = createMemoryRouter(
    [
      {
        path: '*',
        element: (
          <>
            <Bar />
            <GovernanceWorkspace />
          </>
        ),
      },
    ],
    { initialEntries: [{ pathname: '/', state }] },
  );
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return { router, client, ...view };
}

export const row = (name: string) => screen.findByRole('button', { name });
export const bar = () => screen.getByTestId('bar').textContent;
export const back = (router: ReturnType<typeof draw>['router']) => act(() => router.navigate(-1));

/** What a person reads without opening "Dettagli tecnici": a closed one is still in the DOM. */
export function inSight(container: HTMLElement): string {
  const copy = container.cloneNode(true) as HTMLElement;
  copy.querySelectorAll('details').forEach((details) => {
    details.remove();
  });
  return copy.textContent;
}
