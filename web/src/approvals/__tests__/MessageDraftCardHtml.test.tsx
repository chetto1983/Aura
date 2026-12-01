import { describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import '../../i18n/i18n';
import { MessageDraftCard } from '../MessageDraftCard';
import type { MessageDraft, ResolveMessageDraft } from '../useThreadMessageDrafts';

// An HTML mail draft as the VM's agent wrote it on 2026-12-01: {to, body, subject, accountId,
// bodyFormat: "html"}. The card previews it and, on request, edits it as formatted text; what
// it sends is the agent's HTML untouched unless the operator really edited it.

const TABLE_HTML =
  '<p>Ciao <b>Davide</b>,</p><table border="1" style="border-collapse:collapse"><tr><td>Lun</td><td>9:00</td></tr></table><ol><li>uno</li></ol>';

function htmlDraft(args: Record<string, unknown> = {}): MessageDraft {
  return {
    id: 'draft-html',
    conversation_id: 'thread-one',
    channel: 'email',
    status: 'pending',
    arguments: {
      accountId: 'account-one',
      to: ['first@example.test'],
      subject: 'Settimana',
      body: TABLE_HTML,
      bodyFormat: 'html',
      ...args,
    },
    expires_at: new Date(Date.now() + 60_000).toISOString(),
  };
}

function renderDraft(draft: MessageDraft) {
  const resolve = vi.fn<(input: ResolveMessageDraft) => Promise<unknown>>().mockResolvedValue({});
  render(<MessageDraftCard draft={draft} busy={false} onResolve={resolve} />);
  return resolve;
}

function sentOverrides(resolve: ReturnType<typeof renderDraft>): Record<string, unknown> {
  const input = resolve.mock.calls.at(-1)?.[0];
  return input?.overrides ?? {};
}

function preview(): HTMLIFrameElement {
  return screen.getByTitle<HTMLIFrameElement>('Message body');
}

describe('MessageDraftCard with an HTML body', () => {
  it('previews the draft in an empty sandbox that fetches nothing', () => {
    renderDraft(htmlDraft());
    const frame = preview();
    expect(frame.tagName).toBe('IFRAME');
    expect(frame.getAttribute('sandbox')).toBe('');
    const doc = frame.getAttribute('srcdoc') ?? '';
    expect(doc).toContain(
      `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:; base-uri 'none'; form-action 'none'">`,
    );
    expect(doc).toContain('<meta name="referrer" content="no-referrer">');
    expect(doc).toContain(TABLE_HTML);
    expect(screen.queryByRole('textbox', { name: 'Message body' })).toBeNull();
  });

  it('sends the original HTML byte for byte when it was only previewed or opened', async () => {
    const resolve = renderDraft(htmlDraft({ bodyFormat: 'HTML' }));
    fireEvent.click(screen.getByRole('button', { name: 'Send message' }));
    await waitFor(() => {
      expect(resolve).toHaveBeenCalled();
    });
    expect(sentOverrides(resolve).body).toBe(TABLE_HTML);

    fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
    await screen.findByRole('toolbar', { name: 'Formatting' });
    fireEvent.click(screen.getByRole('button', { name: 'Send message' }));
    await waitFor(() => {
      expect(resolve).toHaveBeenCalledTimes(2);
    });
    expect(sentOverrides(resolve).body).toBe(TABLE_HTML);
  });

  it('sends the editor HTML once the operator edits, and previews the edit', async () => {
    const resolve = renderDraft(htmlDraft({ body: '<p>Ciao</p>' }));
    fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Bulleted list' }));
    // StarterKit's trailing node keeps an empty paragraph after the list to type into.
    const edited = '<ul><li><p>Ciao</p></li></ul><p></p>';
    fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
    expect(preview().getAttribute('srcdoc')).toContain(`<body>${edited}</body>`);

    fireEvent.click(screen.getByRole('button', { name: 'Send message' }));
    await waitFor(() => {
      expect(resolve).toHaveBeenCalled();
    });
    expect(sentOverrides(resolve).body).toBe(edited);
  });

  it('offers only the formatting a mail carries', async () => {
    renderDraft(htmlDraft());
    fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
    const toolbar = await screen.findByRole('toolbar', { name: 'Formatting' });
    const names = [...toolbar.querySelectorAll('button')].map((b) => b.getAttribute('aria-label'));
    expect(names).toEqual([
      'Bold',
      'Italic',
      'Underline',
      'Link',
      'Bulleted list',
      'Numbered list',
    ]);
  });

  it('drops scripts, images, handlers and non-web links when it opens a body to edit', async () => {
    renderDraft(
      htmlDraft({
        body: '<p>Hi</p><script>alert(1)</script><img src="x" onerror="alert(2)"><p><a href="javascript:alert(3)">click</a> <a href="https://go.dev">go</a> <a href="tel:+390000">tel</a></p>',
      }),
    );
    fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
    await screen.findByText('Hi');
    const surface = screen.getByLabelText('Message body');
    expect(surface.querySelector('script')).toBeNull();
    expect(surface.querySelector('img')).toBeNull();
    expect(surface.querySelector('[onerror]')).toBeNull();
    expect(surface.querySelector('a[href^="javascript"]')).toBeNull();
    // A mail link is a web or mail address; anything else stays as its text.
    expect(surface.querySelector('a[href^="tel"]')).toBeNull();
    expect(surface.querySelector('a[href="https://go.dev"]')).not.toBeNull();
  });

  it('accepts only an http, https or mailto address from the link control', async () => {
    const resolve = renderDraft(htmlDraft({ body: '<p>Ciao</p>' }));
    fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Link' }));
    const address = await screen.findByLabelText('Link address');
    fireEvent.change(address, { target: { value: 'javascript:alert(1)' } });
    fireEvent.click(screen.getByRole('button', { name: 'Apply' }));
    expect(screen.getByRole('alert').textContent).toBe('Use an http, https or mailto address.');
    expect(address.getAttribute('aria-invalid')).toBe('true');

    fireEvent.change(address, { target: { value: 'mailto:someone@example.test' } });
    fireEvent.click(screen.getByRole('button', { name: 'Apply' }));
    fireEvent.click(screen.getByRole('button', { name: 'Send message' }));
    await waitFor(() => {
      expect(resolve).toHaveBeenCalled();
    });
    expect(sentOverrides(resolve).body).toContain('href="mailto:someone@example.test"');
  });

  it('keeps a multipart plain part as text and previews its HTML part', async () => {
    const resolve = renderDraft(
      htmlDraft({
        body: undefined,
        bodyFormat: 'multipart',
        textBody: 'Ciao',
        htmlBody: TABLE_HTML,
      }),
    );
    expect(screen.getByLabelText('Plain text body').tagName).toBe('TEXTAREA');
    expect(screen.getByTitle('HTML body').getAttribute('sandbox')).toBe('');
    fireEvent.click(screen.getByRole('button', { name: 'Send message' }));
    await waitFor(() => {
      expect(resolve).toHaveBeenCalled();
    });
    expect(sentOverrides(resolve)).toMatchObject({ textBody: 'Ciao', htmlBody: TABLE_HTML });
  });

  it('warns before an edit drops what the mail editor cannot keep, and only then', async () => {
    renderDraft(htmlDraft());
    expect(screen.queryByRole('note')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
    await screen.findByRole('toolbar', { name: 'Formatting' });
    expect(screen.getByRole('note').textContent).toBe(
      'Editing removes the tables, images and styles the editor does not support from the message.',
    );
    cleanup();

    renderDraft(
      htmlDraft({
        body: '<p>Ciao <b>Davide</b>, <a href="https://go.dev" target="_blank">go</a></p><ol start="2"><li>uno</li></ol>',
      }),
    );
    fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
    await screen.findByRole('toolbar', { name: 'Formatting' });
    expect(screen.queryByRole('note')).toBeNull();
  });

  it.each([
    ['an image', '<p>Ciao</p><img src="data:,">'],
    ['an inline style', '<p style="color:red">Ciao</p>'],
    ['a div', '<div>Ciao</div>'],
    ['a link the editor refuses', '<p><a href="tel:+390000">chiama</a></p>'],
  ])('warns for %s', async (_, body) => {
    renderDraft(htmlDraft({ body }));
    fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
    await screen.findByRole('toolbar', { name: 'Formatting' });
    expect(screen.getByRole('note')).toBeTruthy();
  });

  it('refuses to send a blank HTML body, edited or not', async () => {
    for (const draft of [
      htmlDraft({ body: '' }),
      htmlDraft({ body: '<p></p><p> </p>' }),
      htmlDraft({ body: undefined, bodyFormat: 'multipart', textBody: 'Ciao', htmlBody: '' }),
    ]) {
      const resolve = renderDraft(draft);
      const send = screen.getByRole('button', { name: 'Send message' });
      expect(send.hasAttribute('disabled')).toBe(true);
      // Enter in a field submits the form without the button: the send must refuse it too.
      const form = send.closest('form');
      if (form === null) throw new Error('the send button is outside its form');
      fireEvent.submit(form);
      expect(resolve).not.toHaveBeenCalled();
      cleanup();
    }

    renderDraft(htmlDraft({ body: '<p></p>' }));
    fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Bulleted list' }));
    fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
    expect(preview().getAttribute('srcdoc')).toContain('<ul><li><p></p></li></ul>');
    expect(screen.getByRole('button', { name: 'Send message' }).hasAttribute('disabled')).toBe(
      true,
    );
  });

  it('keeps a plain-text body in a text area', () => {
    renderDraft(htmlDraft({ body: 'Ciao', bodyFormat: 'text' }));
    expect(screen.getByLabelText('Message body').tagName).toBe('TEXTAREA');
    expect(screen.queryByTitle('Message body')).toBeNull();
  });
});
