import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { mail } from '../approvals/__tests__/approvalCardHarness';
import i18n from '../i18n/i18n';
import { APPROVAL, GRANT, renderPanel, serve, snapshot, urlOf } from '../test/activityServer';

const caps = vi.hoisted(() => ({ policiesInert: false, grantsInert: false }));

vi.mock('../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: true, ...caps }),
}));

beforeEach(async () => {
  await i18n.changeLanguage('it');
});

afterEach(() => {
  vi.unstubAllGlobals();
  caps.policiesInert = false;
  caps.grantsInert = false;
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

  it('shows the card arguments one per line, and the brief when the card kept none', async () => {
    const details = 'to: ••••\nbody: ciao\n  a presto\nsubject: «prova»';
    serve(
      snapshot(
        {},
        {
          approvals: [
            { ...APPROVAL, details },
            { ...APPROVAL, id: 'ap-2', brief: '(args: name: x)', at: '2026-12-20T08:00:00Z' },
            { ...APPROVAL, id: 'ap-3', brief: '', details: 'name: y', at: '2026-12-20T07:00:00Z' },
          ],
        },
      ),
    );
    renderPanel();
    await openApprovals();
    const toggles = await screen.findAllByRole('button', { name: 'Dettagli' });
    expect(toggles).toHaveLength(3);
    toggles.forEach((toggle) => {
      fireEvent.click(toggle);
    });
    const shown = toggles.map(
      (toggle) => document.getElementById(toggle.getAttribute('aria-controls') ?? '')?.textContent,
    );
    expect(shown).toEqual([details, '(args: name: x)', 'name: y']);
    expect(screen.queryByText(APPROVAL.brief ?? '')).toBeNull();
  });

  it('keeps the name and the size of the files a card showed', async () => {
    const files = [
      { name: 'prova.png', size: 3_250_000 },
      { name: 'nota.pdf', size: 2048 },
    ];
    serve(
      snapshot(
        {},
        {
          approvals: [
            { ...APPROVAL, details: 'to: anna@x.test', files },
            { ...APPROVAL, id: 'ap-2', files: files.slice(1), at: '2026-12-20T08:00:00Z' },
          ],
        },
      ),
    );
    renderPanel();
    await openApprovals();
    const shown = (await screen.findAllByRole('button', { name: 'Dettagli' })).map((toggle) => {
      fireEvent.click(toggle);
      return document.getElementById(toggle.getAttribute('aria-controls') ?? '')?.textContent;
    });
    expect(shown).toEqual([
      'to: anna@x.test\nFile: prova.png, 3,1 MB\nFile: nota.pdf, 2,0 KB',
      'File: nota.pdf, 2,0 KB',
    ]);
  });

  it('says what the card limit cut in the cockpit language', async () => {
    const cut = { ...APPROVAL, details: 'body: ciao…', omittedChars: 120, omittedArgs: 1 };
    serve(snapshot({}, { approvals: [cut] }));
    renderPanel();
    await openApprovals();
    const toggle = await screen.findByRole('button', { name: 'Dettagli' });
    fireEvent.click(toggle);
    const shown = () =>
      document.getElementById(toggle.getAttribute('aria-controls') ?? '')?.textContent;
    expect(shown()).toBe(
      'body: ciao…\n… 120 caratteri oltre il limite della scheda.\n… 1 argomento oltre il limite della scheda.',
    );
    await i18n.changeLanguage('en');
    await waitFor(() => {
      expect(shown()).toBe(
        'body: ciao…\n… 120 more characters not shown: the card has a length limit.\n… 1 more argument not shown: the card has a length limit.',
      );
    });
  });

  it('says a message was corrected before it was sent, and shows the text that was', async () => {
    const edits = [{ name: 'subject', value: 'Offerta 2' }];
    const details = 'to: anna@x.test\nsubject: Offerta 2';
    serve(snapshot({}, { approvals: [{ ...APPROVAL, scope: 'once', details, edits }] }));
    renderPanel();
    await openApprovals();
    expect(
      await screen.findByText('Approvata · solo questa volta · Modificato'),
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Dettagli' }));
    expect(screen.getByText(/subject: Offerta 2/)).toBeInTheDocument();
  });

  // The row that was answered has left "Da decidere": its place in the history says it, on screen.
  it.each([
    ['the same conversation', 'conv-9', () => i18n.t('approval.message.held')],
    ['another one', 'conv-b', () => `Approvata · ${i18n.t('activity.approval.notSentYet')}`],
  ])('says what an approved message waits for while a card of %s waits', async (_, conv, line) => {
    const accepted = { ...APPROVAL, status: 'accepted', scope: 'once' };
    serve(snapshot({}, { approvals: [accepted] }), {
      approvals: [{ ...mail('m2'), conversation_id: conv }],
    });
    renderPanel();
    await openApprovals();
    expect(await screen.findByText(line())).toBeInTheDocument();
  });

  it('says a failed approved call failed', async () => {
    serve(snapshot({}, { approvals: [{ ...APPROVAL, scope: 'once', failed: true }] }));
    renderPanel();
    await openApprovals();
    expect(
      await screen.findByText('Approvata · solo questa volta · non riuscita'),
    ).toBeInTheDocument();
  });

  it('folds yesterday under its count, and leaves today open', async () => {
    const yesterday = { ...APPROVAL, id: 'old', conversationId: 'conv-8' };
    const days = snapshot({}, { approvals: [APPROVAL] }).days.map((day, i) =>
      i === 0 ? day : { ...day, approvals: [yesterday], approvalsOmitted: 4 },
    );
    serve(snapshot({ days }));
    renderPanel();
    await openApprovals();
    const folded = (await screen.findByRole('heading', { name: 'Ieri · 5' })).closest('details');
    expect(folded?.open).toBe(false);
    expect(folded?.querySelector('a')?.getAttribute('href')).toBe('/c/conv-8');
    const open = screen.getByRole('heading', { name: 'Oggi' });
    expect(open.closest('details')).toBeNull();
    expect(open.parentElement?.querySelector('a')?.getAttribute('href')).toBe('/c/conv-9');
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
    expect(screen.getByText('sempre consentito · dal 20 dic 2026')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Revoca Send a message' })).toBeInTheDocument();
  });

  it.each([
    ['policies', 'Su questo profilo (dev o local_trusted)'],
    ['grants', 'Su questo profilo (server_production)'],
  ])('warns that the grants do not apply when the %s are inert', async (inert, warning) => {
    caps.policiesInert = inert === 'policies';
    caps.grantsInert = inert === 'grants';
    serve(snapshot(), { grants: [GRANT] });
    renderPanel();
    await openApprovals();
    expect(await screen.findByText(warning, { exact: false })).toHaveAttribute('role', 'status');
  });

  it('says nothing of the profile when the grants apply', async () => {
    serve(snapshot(), { grants: [GRANT] });
    renderPanel();
    await openApprovals();
    await screen.findByRole('button', { name: 'Revoca Send a message' });
    expect(screen.queryByText(/Su questo profilo/)).toBeNull();
  });

  it('tells apart the Revoca of two grants that share a title', async () => {
    const shell = { tool: 'shell_exec', granted_at: '2026-12-20T08:00:00Z' };
    serve(snapshot(), {
      grants: [
        { ...shell, action: 'rm -rf build', subject: 'shell_exec rm -rf build' },
        { ...shell, action: 'mv a b', subject: 'shell_exec mv a b' },
      ],
    });
    renderPanel();
    await openApprovals();
    expect(
      await screen.findByRole('button', { name: 'Revoca shell_exec · rm -rf build' }),
    ).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Revoca shell_exec · mv a b' })).toBeInTheDocument();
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
      'Non sono riuscita a revocare questa approvazione. Non è cambiato niente.',
    );
    expect(screen.getByRole('button', { name: 'Revoca Send a message' })).toBeEnabled();
  });
});
