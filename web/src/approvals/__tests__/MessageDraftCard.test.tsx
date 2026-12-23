import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import '../../i18n/i18n';
import { MessageDraftCard } from '../MessageDraftCard';
import type { MessageDraft, ResolveMessageDraft } from '../useThreadMessageDrafts';

/** One an older version held to send at once: it waits for no time. */
const retired: MessageDraft = {
  id: 'draft-one',
  conversation_id: 'thread-one',
  status: 'pending',
  arguments: { recipient: '12345', message: 'Original message' },
  expires_at: new Date(Date.now() + 60_000).toISOString(),
};
const whatsapp: MessageDraft = { ...retired, send_at: '2030-01-02T09:30:00Z' };

describe('MessageDraftCard', () => {
  it('approves exactly the edited WhatsApp fields and shows the new destination', async () => {
    const resolve = vi.fn<(input: ResolveMessageDraft) => Promise<unknown>>().mockResolvedValue({});
    render(<MessageDraftCard draft={whatsapp} busy={false} onResolve={resolve} />);
    fireEvent.change(screen.getByLabelText('Recipient'), { target: { value: ' 67890 ' } });
    fireEvent.change(screen.getByLabelText('Message body'), {
      target: { value: 'Edited message' },
    });
    expect(screen.getByText('Send to 67890')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Approve for that time' }));
    await waitFor(() => {
      expect(resolve).toHaveBeenCalledWith({
        id: whatsapp.id,
        action: 'send',
        overrides: { recipient: '67890', message: 'Edited message' },
      });
    });
  });

  it('declines a WhatsApp message without submitting edited content', async () => {
    const resolve = vi.fn<(input: ResolveMessageDraft) => Promise<unknown>>().mockResolvedValue({});
    render(
      <MessageDraftCard
        draft={{
          ...whatsapp,
          arguments: { recipient: '12345', message: 'Original message', quoted_content: 'Prior' },
        }}
        busy={false}
        onResolve={resolve}
      />,
    );
    fireEvent.change(screen.getByLabelText('Recipient'), { target: { value: '67890' } });
    fireEvent.click(screen.getByRole('button', { name: 'Decline' }));
    await waitFor(() => {
      expect(resolve).toHaveBeenCalledWith({ id: whatsapp.id, action: 'decline' });
    });
  });

  it.each([
    [{ quoted_message_id: 'message-ref' }, 'Quoted message ID: message-ref'],
    [{ quoted_sender_jid: '12000@s.whatsapp.net' }, 'Quoted sender: 12000@s.whatsapp.net'],
  ])('shows each read-only WhatsApp reply reference without a quoted body', (quote, expected) => {
    render(
      <MessageDraftCard
        draft={{
          ...whatsapp,
          arguments: { recipient: '12345', message: 'Following up', ...quote },
        }}
        busy={false}
        onResolve={vi.fn()}
      />,
    );
    expect(screen.getByText(expected)).toBeTruthy();
  });

  it('shows a draft of an older version as it was, to decline and nothing else', async () => {
    const resolve = vi.fn<(input: ResolveMessageDraft) => Promise<unknown>>().mockResolvedValue({});
    render(<MessageDraftCard draft={retired} busy={false} onResolve={resolve} />);
    expect(screen.getByText('Original message')).toBeTruthy();
    expect(screen.getByText(/^An earlier version of Aura prepared this message/)).toBeTruthy();
    expect(screen.queryAllByRole('textbox')).toHaveLength(0);
    expect(screen.getAllByRole('button').map((button) => button.textContent)).toEqual(['Decline']);
    fireEvent.click(screen.getByRole('button', { name: 'Decline' }));
    await waitFor(() => {
      expect(resolve).toHaveBeenCalledWith({ id: retired.id, action: 'decline' });
    });
  });

  it('does not offer another send when delivery is uncertain', () => {
    render(
      <MessageDraftCard
        draft={{ ...whatsapp, status: 'uncertain' }}
        busy={false}
        onResolve={vi.fn().mockResolvedValue({})}
      />,
    );
    expect(screen.queryByRole('button', { name: 'Approve for that time' })).toBeNull();
    expect(screen.getByText(/Delivery is uncertain/)).toBeTruthy();
  });

  it('closes an expired review without sending', async () => {
    const resolve = vi.fn<(input: ResolveMessageDraft) => Promise<unknown>>().mockResolvedValue({});
    render(
      <MessageDraftCard
        draft={{ ...whatsapp, status: 'expired' }}
        busy={false}
        onResolve={resolve}
      />,
    );
    expect(screen.queryByRole('button', { name: 'Approve for that time' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Continue conversation' }));
    await waitFor(() => {
      expect(resolve).toHaveBeenCalledWith({ id: whatsapp.id, action: 'decline' });
    });
  });

  it('shows when a scheduled message will be sent and approves it with the edits', async () => {
    const resolve = vi.fn<(input: ResolveMessageDraft) => Promise<unknown>>().mockResolvedValue({});
    render(
      <MessageDraftCard
        draft={{
          ...whatsapp,
          arguments: { recipient: '10000000000', message: 'Original message' },
          send_at: '2030-01-02T09:30:00Z',
        }}
        busy={false}
        onResolve={resolve}
      />,
    );
    expect(screen.getByText(/Sends at/)).toBeTruthy();
    fireEvent.change(screen.getByLabelText('Message body'), { target: { value: 'Edited' } });
    fireEvent.click(screen.getByRole('button', { name: 'Approve for that time' }));
    await waitFor(() => {
      expect(resolve).toHaveBeenCalledWith({
        id: whatsapp.id,
        action: 'send',
        overrides: { recipient: '10000000000', message: 'Edited' },
      });
    });
  });

  it('an approved scheduled message offers only to continue', async () => {
    const resolve = vi.fn<(input: ResolveMessageDraft) => Promise<unknown>>().mockResolvedValue({});
    render(
      <MessageDraftCard
        draft={{ ...whatsapp, status: 'approved', send_at: '2030-01-02T09:30:00Z' }}
        busy={false}
        onResolve={resolve}
      />,
    );
    expect(screen.getByText('Approved. It will be sent at the scheduled time.')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Approve for that time' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Continue conversation' }));
    await waitFor(() => {
      expect(resolve).toHaveBeenCalledWith({ id: whatsapp.id, action: 'send' });
    });
  });
});
