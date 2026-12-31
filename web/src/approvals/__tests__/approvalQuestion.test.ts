import { afterEach, describe, expect, it } from 'vitest';
import i18n from '../../i18n/i18n';
import { approvalTitle } from '../../activity/activityWords';
import { approvalHeading, approvalPairs, approvalQuestion, shownPairs } from '../approvalQuestion';
import type { Approval } from '../useApprovals';

function approval(overrides: Partial<Approval> = {}): Approval {
  return {
    token: 'token',
    conversation_id: 'conversation',
    kind: 'approval',
    question: 'Canonical fallback',
    priority: 0,
    ...overrides,
  };
}

afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('approvalQuestion', () => {
  it('renders the same canonical-bound gateway metadata in the active locale', async () => {
    const row = approval({
      presentation: {
        key: 'approval.gateway.mutation',
        params: { tool: 'files.delete', risk: 'high', args: '(none)' },
      },
    });

    await i18n.changeLanguage('en');
    expect(approvalQuestion(row, i18n.t)).toContain('Approve files.delete (risk=high)?');
    expect(approvalQuestion(row, i18n.t)).toContain('args: (none)');

    await i18n.changeLanguage('it');
    expect(approvalQuestion(row, i18n.t)).toContain('Approva files.delete (rischio=high)?');
    expect(approvalQuestion(row, i18n.t)).toContain('argomenti: (nessuno)');
  });

  it('has no arguments line when the target stands for the only one', async () => {
    const row = approval({
      presentation: {
        key: 'approval.gateway.mutation',
        params: {
          tool: 'crm__delete-company-tool',
          risk: 'destructive',
          args: '',
          target: 'azienda «Rossi»',
        },
      },
    });

    await i18n.changeLanguage('en');
    expect(approvalQuestion(row, i18n.t)).toBe(
      'Approve crm__delete-company-tool (risk=destructive)?\nThis mutating action is WITHHELD until you accept.\ntarget: azienda «Rossi»',
    );

    await i18n.changeLanguage('it');
    expect(approvalQuestion(row, i18n.t)).toBe(
      'Approva crm__delete-company-tool (rischio=destructive)?\nQuesta azione mutante resta BLOCCATA finché non accetti.\noggetto: azienda «Rossi»',
    );
  });

  it('adds the target a tool described as its own line, and only then', async () => {
    const params = { tool: 'board', risk: 'destructive', args: 'action, id' };
    const described = approval({
      presentation: {
        key: 'approval.gateway.mutation',
        params: { ...params, target: 'Fattura fornitore · Fatto' },
      },
    });

    await i18n.changeLanguage('en');
    expect(approvalQuestion(described, i18n.t)).toBe(
      'Approve board (risk=destructive)?\nThis mutating action is WITHHELD until you accept.\nargs: action, id\ntarget: Fattura fornitore · Fatto',
    );
    const undescribed = approval({ presentation: { key: 'approval.gateway.mutation', params } });
    expect(approvalQuestion(undescribed, i18n.t)).not.toContain('target');

    await i18n.changeLanguage('it');
    expect(approvalQuestion(described, i18n.t)).toBe(
      'Approva board (rischio=destructive)?\nQuesta azione mutante resta BLOCCATA finché non accetti.\nargomenti: action, id\noggetto: Fattura fornitore · Fatto',
    );
  });

  // Spec 2026-12-16: the card shows the call's values, one per line, a body's line breaks kept;
  // a value is the model's text, never a template or markup to interpret.
  it("keeps the values' line breaks and text verbatim and says what the card left out", async () => {
    const args =
      'to: a@example.net\nbody: <b>riga 1</b> {{tool}} $t(approval.question.none)\n  oggetto: Pagato\npassword: ••••';
    const row = approval({
      presentation: {
        key: 'approval.gateway.mutation',
        params: {
          tool: 'mail__send_message',
          risk: 'destructive',
          args,
          omitted: '120',
          omitted_args: '1',
          target: 'Posta',
        },
      },
    });

    await i18n.changeLanguage('en');
    expect(approvalQuestion(row, i18n.t)).toBe(
      `Approve mail__send_message (risk=destructive)?\nThis mutating action is WITHHELD until you accept.\nargs: ${args}\n… 120 more characters not shown: the card has a length limit.\n… 1 more argument not shown: the card has a length limit.\ntarget: Posta`,
    );

    await i18n.changeLanguage('it');
    expect(approvalQuestion(row, i18n.t)).toBe(
      `Approva mail__send_message (rischio=destructive)?\nQuesta azione mutante resta BLOCCATA finché non accetti.\nargomenti: ${args}\n… 120 caratteri oltre il limite della scheda.\n… 1 argomento oltre il limite della scheda.\noggetto: Posta`,
    );
  });

  it('renders shell approvals without changing the canonical payload', async () => {
    await i18n.changeLanguage('it');
    const shell = approval({
      question: 'Canonical shell consent',
      presentation: {
        key: 'approval.shell.command',
        params: { cwd: '/srv/aura', command: 'rm example', digest: 'deadbeef' },
      },
    });
    expect(approvalQuestion(shell, i18n.t)).toBe(
      "Approva il comando shell_exec?\ndirectory: /srv/aura\ncomando:\nrm example\nsha256: deadbeef\nL'approvazione vale per il testo di questo comando in questa directory, e per ciò a cui quel testo rimanda quando viene eseguito.",
    );
    expect(shell.question).toBe('Canonical shell consent');
    await i18n.changeLanguage('en');
    expect(approvalQuestion(shell, i18n.t)).toBe(
      'Approve the shell_exec command?\ndirectory: /srv/aura\ncommand:\nrm example\nsha256: deadbeef\nApproving covers this command text in this directory, and whatever that text points to when it runs.',
    );
    await i18n.changeLanguage('it');

    const shellWithOptions = approval({
      presentation: {
        key: 'approval.shell.command',
        params: {
          cwd: '/srv/aura',
          command: 'rm example',
          digest: 'deadbeef',
          env: 'A, B',
          background: 'true',
          timeout_ms: '60000',
        },
      },
    });
    expect(approvalQuestion(shellWithOptions, i18n.t)).toBe(
      "Approva il comando shell_exec?\ndirectory: /srv/aura\ncomando:\nrm example\nsha256: deadbeef\nvariabili d'ambiente: A, B\nin background: sì\ntimeout_ms: 60000\nL'approvazione vale per il testo di questo comando in questa directory, e per ciò a cui quel testo rimanda quando viene eseguito.",
    );
  });

  it('renders a plugin install and a removal in either language', async () => {
    const install = approval({
      question: 'Canonical plugin consent',
      presentation: {
        key: 'approval.plugin.install',
        params: {
          plugin: '"broker-analysis" "0.1.1"',
          source: 'o/r/p@0123456',
          skills: '(23): "a", "b", and 21 more',
          connectors: '(2): "x" (box): "uvx" "srv"; "y" (remote): "https://r.example/mcp"',
          skipped: '(0): none',
          mcp: 'disabled — "mcp.json resolves outside the plugin"',
          notes: '(1): "hooks are not run"',
          digest: 'deadbeef',
        },
      },
    });
    const removal = approval({
      presentation: {
        key: 'approval.plugin.remove',
        params: {
          plugin: '"broker-analysis" "0.1.1"',
          source: 'o/r/p@0123456',
          skills: '(0): none',
          connectors: '(1): "x"',
          data: 'deleted in your box',
          digest: 'deadbeef',
        },
      },
    });

    await i18n.changeLanguage('en');
    expect(approvalQuestion(install, i18n.t)).toBe(
      'Approve plugin install?\nplugin: "broker-analysis" "0.1.1"\nsource: o/r/p@0123456\nskills (23): "a", "b", and 21 more\nconnectors (2): "x" (box): "uvx" "srv"; "y" (remote): "https://r.example/mcp"\nskipped (0): none\nmcp: disabled — "mcp.json resolves outside the plugin"\nnotes (1): "hooks are not run"\nsha256: deadbeef',
    );
    expect(approvalQuestion(removal, i18n.t)).toBe(
      'Approve plugin removal?\nplugin: "broker-analysis" "0.1.1"\nsource: o/r/p@0123456\nskills (0): none\nconnectors (1): "x"\nplugin data: deleted in your box\nsha256: deadbeef',
    );

    await i18n.changeLanguage('it');
    expect(approvalQuestion(install, i18n.t)).toBe(
      'Approva l\'installazione del plugin?\nplugin: "broker-analysis" "0.1.1"\norigine: o/r/p@0123456\ncompetenze (23): "a", "b", and 21 more\nconnettori (2): "x" (box): "uvx" "srv"; "y" (remote): "https://r.example/mcp"\nsaltati (0): nessuno\nmcp: disattivato — "mcp.json resolves outside the plugin"\nnote (1): "hooks are not run"\nsha256: deadbeef',
    );
    expect(approvalQuestion(removal, i18n.t)).toBe(
      'Approva la rimozione del plugin?\nplugin: "broker-analysis" "0.1.1"\norigine: o/r/p@0123456\ncompetenze (0): nessuno\nconnettori (1): "x"\ndati del plugin: eliminati nel tuo box\nsha256: deadbeef',
    );
    const kept = approval({
      presentation: {
        key: 'approval.plugin.remove',
        params: { ...removal.presentation?.params, data: 'kept' },
      },
    });
    expect(approvalQuestion(kept, i18n.t)).toContain('\ndati del plugin: conservati\n');
  });

  it('renders a task cancel card in either language, translating only its own words', async () => {
    const params = {
      task: '019f9349-e0e5-77cc-9639-804bcf88b968',
      kind: 'reminder',
      schedule: 'at',
      next: 'none',
      payload: '{"text": "[aura-misura] tasks (0): none"}',
      digest: 'deadbeef',
    };
    const row = approval({ presentation: { key: 'approval.task.cancel', params } });

    await i18n.changeLanguage('en');
    expect(approvalQuestion(row, i18n.t)).toBe(
      'Approve cancelling a task not scheduled in this chat?\ntask: 019f9349-e0e5-77cc-9639-804bcf88b968\nkind: reminder\nschedule: at\nnext run: none\npayload: {"text": "[aura-misura] tasks (0): none"}\nsha256: deadbeef',
    );

    await i18n.changeLanguage('it');
    expect(approvalQuestion(row, i18n.t)).toBe(
      'Approva l\'annullamento di un\'attività non pianificata in questa chat?\nattività: 019f9349-e0e5-77cc-9639-804bcf88b968\ntipo: reminder\npianificazione: at\nprossima esecuzione: nessuna\ncontenuto: {"text": "[aura-misura] tasks (0): none"}\nsha256: deadbeef',
    );
    const scheduled = approval({
      presentation: {
        key: 'approval.task.cancel',
        params: { ...params, next: '2030-01-01T09:30:00Z' },
      },
    });
    expect(approvalQuestion(scheduled, i18n.t)).toContain(
      '\nprossima esecuzione: 2030-01-01T09:30:00Z\n',
    );
  });

  it('renders an MCP server removal in either language', async () => {
    const params = {
      server: '"maps"',
      runs: '"https://mapstools.googleapis.com/mcp"',
      credentials: 'none',
      digest: 'deadbeef',
    };
    const row = approval({ presentation: { key: 'approval.mcp.remove', params } });

    await i18n.changeLanguage('en');
    expect(approvalQuestion(row, i18n.t)).toBe(
      'Approve MCP server removal?\nserver: "maps"\nruns: "https://mapstools.googleapis.com/mcp"\ncredentials deleted: none\nsha256: deadbeef',
    );

    await i18n.changeLanguage('it');
    expect(approvalQuestion(row, i18n.t)).toBe(
      'Approva la rimozione del server MCP?\nserver: "maps"\nesegue: "https://mapstools.googleapis.com/mcp"\ncredenziali eliminate: nessuna\nsha256: deadbeef',
    );
    const withKeys = approval({
      presentation: {
        key: 'approval.mcp.remove',
        params: { ...params, credentials: 'header X-Goog-Api-Key' },
      },
    });
    expect(approvalQuestion(withKeys, i18n.t)).toContain(
      '\ncredenziali eliminate: header X-Goog-Api-Key\n',
    );
  });

  it('falls back verbatim for unknown or incomplete metadata', () => {
    for (const presentation of [
      { key: 'approval.forged', params: {} },
      { key: 'approval.shell.command', params: { cwd: '/' } },
      { key: 'approval.plugin.install', params: { plugin: '"p" ""' } },
      { key: 'approval.plugin.remove', params: { plugin: '"p" ""', digest: 'd' } },
      { key: 'approval.mcp.remove', params: { server: '"maps"', digest: 'd' } },
      {
        key: 'approval.task.cancel',
        params: { task: 't', kind: 'reminder', next: 'none', digest: 'd' },
      },
      // An agent_job creation card stored before the consent card replaced it.
      {
        key: 'approval.scheduled.task',
        params: { task: '019f9349', kind: 'agent_job', schedule: 'ogni giorno', risk: 'medium' },
      },
    ]) {
      const row = approval({ presentation });
      expect(approvalQuestion(row, i18n.t)).toBe(row.question);
    }
  });

  it("lists an agent_job's destructive subjects one per line, or says its runs use none", async () => {
    const params = {
      goal: '[aura-misura] summarise go.dev',
      schedule: 'once',
      when: '02/12 07:30 (Europe/Rome)',
      tools: '- memory_forget; - calendar__send_email (recipients: a@x.it)',
      digest: 'abc',
    };
    const row = approval({ presentation: { key: 'approval.scheduled.consent', params } });

    await i18n.changeLanguage('en');
    const en = approvalQuestion(row, i18n.t);
    expect(en).toContain('and the destructive tools its runs may use?');
    expect(en).toContain(
      'tools:\n- memory_forget\n- calendar__send_email (recipients: a@x.it)\nsha256: abc',
    );

    await i18n.changeLanguage('it');
    const it_ = approvalQuestion(row, i18n.t);
    expect(it_).toContain('pianificazione: una volta');
    expect(it_).toContain('- memory_forget\n- calendar__send_email (destinatari: a@x.it)');

    const none = approval({
      presentation: { key: 'approval.scheduled.consent', params: { ...params, tools: 'none' } },
    });
    expect(approvalQuestion(none, i18n.t)).toContain(
      'strumenti:\nLe sue esecuzioni non usano azioni distruttive.\nsha256: abc',
    );

    const partial = approval({
      presentation: { key: 'approval.scheduled.consent', params: { goal: 'g' } },
    });
    expect(approvalQuestion(partial, i18n.t)).toBe(partial.question);

    // A card parked before the marks were dropped keeps its canonical question.
    const marked = approval({
      presentation: {
        key: 'approval.scheduled.consent',
        params: {
          ...params,
          tools: '✓ memory_forget; ⚠ calendar__send_email (recipients: a@x.it)',
        },
      },
    });
    expect(approvalQuestion(marked, i18n.t)).toBe(marked.question);
  });
});

it('names a built-in tool in words, wherever its approval is listed', async () => {
  await i18n.changeLanguage('it');
  const row = approval({
    title: 'skill_manage',
    presentation: {
      key: 'approval.gateway.mutation',
      params: { tool: 'skill_manage', risk: 'destructive', args: 'action: delete\nname: fatture' },
    },
  });
  expect(approvalHeading(row, i18n.t, () => undefined)).toEqual({
    title: 'Gestione delle competenze',
  });
  expect(approvalTitle(row, i18n.t)).toBe('Gestione delle competenze');
  expect(approvalTitle({ toolName: 'skill_manage', recipients: 'x@example.net' }, i18n.t)).toBe(
    'Gestione delle competenze · a x@example.net',
  );
  // The call's values stay as they are, each with its name.
  expect(approvalPairs(row, i18n.t)?.pairs).toEqual([
    { name: 'action', value: 'delete' },
    { name: 'name', value: 'fatture' },
  ]);
});

describe('a message on its card', () => {
  const message = (kind?: string) =>
    approval({
      title: 'Forward',
      message: { fields: [], subject: '' },
      presentation: {
        key: 'approval.gateway.mutation',
        params: {
          tool: 'mail__x',
          risk: 'destructive',
          args: 'body: Ciao',
          ...(kind === undefined ? {} : { kind }),
        },
      },
    });

  it('is titled by its kind, so a forward does not read as a reply', async () => {
    await i18n.changeLanguage('it');
    const heading = (kind?: string) => approvalHeading(message(kind), i18n.t, () => 'Posta');
    expect(heading('reply')).toEqual({ title: 'Risposta da inviare', caption: 'Posta' });
    expect(heading('forward')).toEqual({ title: 'Messaggio da inoltrare', caption: 'Posta' });
    expect(heading('invitation_answer').title).toBe('Risposta a un invito');
    const unknown = { title: 'Messaggio da inviare', caption: 'Posta · Forward' };
    expect(heading()).toEqual(unknown);
    expect(heading('toString')).toEqual(unknown);
  });

  it('keeps its values tellable: a text is never a yes, and two alike keep their names', async () => {
    await i18n.changeLanguage('it');
    const pairs = [
      { name: 'to', value: 'a@x.test' },
      { name: 'recipient', value: 'b@x.test' },
      { name: 'body', value: 'true' },
      { name: 'reply_all', value: 'false' },
      { name: 'response', value: 'tentative' },
    ];
    expect(shownPairs(message(), pairs, i18n.t, 'it')).toEqual([
      { name: 'A (to)', value: 'a@x.test' },
      { name: 'A (recipient)', value: 'b@x.test' },
      { name: 'Testo', value: 'true' },
      { name: 'Rispondi a tutti', value: 'no' },
      { name: 'Risposta', value: 'forse' },
    ]);
    expect(shownPairs(approval(), pairs, i18n.t, 'it')).toEqual(pairs);
  });

  it('writes a day and an hour in words, and leaves what it cannot read', () => {
    const said = (name: string, value: string, language = 'it') =>
      shownPairs(message(), [{ name, value }], i18n.t, language)[0]?.value;
    expect(said('start', '2027-01-07T10:00')).toBe('7 gen 2027, 10:00');
    expect(said('start', '2027-01-07T10:00', 'en')).toBe('Jan 7, 2027, 10:00');
    expect(said('end', '2027-02-01')).toBe('1 feb 2027');
    expect(said('send_at', '2027-01-07T10:05:00+01:00')).toBe('7 gen 2027, 10:05 (+01:00)');
    expect(said('send_at', '2027-01-07T10:05:00Z')).toBe('7 gen 2027, 10:05 (UTC)');
    for (const kept of ['2027-13-01T10:00', 'domani', '']) {
      expect(said('start', kept)).toBe(kept);
    }
    expect(said('body', '2027-01-07')).toBe('2027-01-07');
  });
});
