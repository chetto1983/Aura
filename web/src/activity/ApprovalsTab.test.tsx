import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import i18n from '../i18n/i18n';
import { APPROVAL, GRANT, renderPanel, serve, snapshot, urlOf } from '../test/activityServer';

vi.mock('../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: true }),
}));

beforeEach(async () => {
  await i18n.changeLanguage('it');
});

afterEach(() => {
  vi.unstubAllGlobals();
});

async function openApprovals() {
  fireEvent.mouseDown(await screen.findByRole('tab', { name: 'Approvazioni' }), {
    button: 0,
    ctrlKey: false,
  });
}

function revokeCalls(fetchMock: ReturnType<typeof serve>) {
  return fetchMock.mock.calls.filter(([input]) => urlOf(input).endsWith('/grants/revoke'));
}

describe('ApprovalsTab', () => {
  it('titles a decided card in its tool words, links its chat, and keeps the runs out', async () => {
    serve(snapshot({}, { approvals: [APPROVAL], approvalsOmitted: 2 }));
    renderPanel();
    await openApprovals();
    expect(
      await screen.findByRole('link', { name: 'Send a message · a me@example.com' }),
    ).toHaveAttribute('href', '/c/conv-9');
    expect(screen.getByText('Approvata · sempre')).toBeInTheDocument();
    expect(screen.getByText('Altre 2')).toBeInTheDocument();
    expect(screen.queryByText('Tre notizie')).toBeNull();
    expect(screen.queryByRole('heading', { name: 'Prossime' })).toBeNull();
  });

  it('shows the masked arguments only on expand', async () => {
    serve(snapshot({}, { approvals: [APPROVAL] }));
    renderPanel();
    await openApprovals();
    const toggle = await screen.findByRole('button', { name: 'Dettagli' });
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
    expect(screen.queryByText(APPROVAL.brief ?? '')).toBeNull();
    fireEvent.click(toggle);
    expect(screen.getByText(APPROVAL.brief ?? '')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Nascondi dettagli' }));
    expect(screen.queryByText(APPROVAL.brief ?? '')).toBeNull();
  });

  it('says Niente for a day with no decided card', async () => {
    serve(snapshot());
    renderPanel();
    await openApprovals();
    expect(await screen.findByRole('heading', { name: 'Oggi' })).toBeInTheDocument();
    expect(screen.getAllByText('Niente')).toHaveLength(2);
  });

  it('lists the active grants first, titled by their card, named on Revoca', async () => {
    serve(snapshot({}, { approvals: [APPROVAL] }), { grants: [GRANT] });
    renderPanel();
    await openApprovals();
    const grants = await screen.findByRole('heading', { name: 'Autorizzazioni attive' });
    const today = screen.getByRole('heading', { name: 'Oggi' });
    expect(grants.compareDocumentPosition(today) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(
      screen.getByText('send · mail_send send · sempre consentito · dal 20 dic 2026'),
    ).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Revoca Send a message' })).toBeInTheDocument();
  });

  it('names a grant made before titles were kept by its tool', async () => {
    const { title: _title, ...untitled } = GRANT;
    serve(snapshot(), { grants: [{ ...untitled, action: '', subject: 'mail_send' }] });
    renderPanel();
    await openApprovals();
    expect(await screen.findByRole('button', { name: 'Revoca mail_send' })).toBeInTheDocument();
    expect(screen.getByText('sempre consentito · dal 20 dic 2026')).toBeInTheDocument();
  });

  it('leaves the grants section out when there are none', async () => {
    serve(snapshot());
    renderPanel();
    await openApprovals();
    await screen.findByRole('heading', { name: 'Oggi' });
    expect(screen.queryByRole('heading', { name: 'Autorizzazioni attive' })).toBeNull();
  });

  it('says so when the grants cannot be read', async () => {
    serve(snapshot(), { grantsStatus: 500 });
    renderPanel();
    await openApprovals();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Impossibile caricare le autorizzazioni attive.',
    );
  });

  it('revokes a grant by its tool and action, once however fast it is clicked again', async () => {
    let release: (() => void) | undefined;
    const revoked = new Promise<void>((resolve) => {
      release = resolve;
    });
    const fetchMock = serve(snapshot(), { grants: [GRANT], revoked });
    const grantReads = () =>
      fetchMock.mock.calls.filter(([input]) => urlOf(input).endsWith('/api/approvals/grants'))
        .length;
    renderPanel();
    await openApprovals();
    const revoke = await screen.findByRole('button', { name: 'Revoca Send a message' });
    fireEvent.click(revoke);
    await waitFor(() => {
      expect(revoke).toBeDisabled();
    });
    fireEvent.click(revoke);
    const [, init] = revokeCalls(fetchMock)[0] ?? [];
    expect(revokeCalls(fetchMock)).toHaveLength(1);
    expect(init?.method).toBe('POST');
    expect(JSON.parse(init?.body as string)).toEqual({ tool: 'mail_send', action: 'send' });
    const readsBefore = grantReads();
    release?.();
    await waitFor(() => {
      expect(grantReads()).toBeGreaterThan(readsBefore);
    });
  });

  it('keeps the grant and says so when the revoke fails', async () => {
    serve(snapshot(), { grants: [GRANT], revokeStatus: 500 });
    renderPanel();
    await openApprovals();
    fireEvent.click(await screen.findByRole('button', { name: 'Revoca Send a message' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Non sono riuscito a revocare questa approvazione. Non è cambiato niente.',
    );
    expect(screen.getByRole('button', { name: 'Revoca Send a message' })).toBeEnabled();
  });
});
