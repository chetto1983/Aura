import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { ToolActivityCard } from '../ToolActivityCard';

vi.mock('../mcpapps/McpViewFrame', () => ({
  McpViewFrame: () => <div data-testid="mcp-view-frame">Interactive view</div>,
}));

describe('ToolActivityCard MCP read', () => {
  it('keeps the read table and MCP Apps view in the same expanded result', () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <ToolActivityCard
          toolName="wa__list_chats"
          argsText="{}"
          result='[{"jid":"123@s.whatsapp.net","name":"Work"}]'
          display={{
            type: 'table',
            title: 'whatsapp_chats',
            tool_call_id: 'wa-1',
            table: {
              columns: ['Chat', 'Name', 'Last active', 'Last message'],
              rows: [['123@s.whatsapp.net', 'Work', '', '']],
            },
          }}
          mcpView={{
            server: 'wa',
            resource_uri: 'ui://whatsapp/chats.html',
            tool_call_id: 'wa-1',
            tool_name: 'wa__list_chats',
          }}
        />
      </QueryClientProvider>,
    );

    fireEvent.click(screen.getByRole('button', { name: /wa__list_chats/ }));
    const body = screen.getByTestId('tool-body');
    expect(within(body).getAllByText('Work').length).toBeGreaterThan(0);
    expect(within(body).getByTestId('mcp-view-frame')).toBeTruthy();
    expect(within(body).queryByText('Request')).toBeNull();
  });
});
