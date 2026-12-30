export const approvalEn = {
  approval: {
    frame: {
      approval: 'Approval required',
      input: 'Input required',
      shell: 'Shell command',
      destructive: 'Destructive action',
    },
    group: {
      title: '{{count}} requests to approve',
      progress: '{{done}} of {{total}}',
      approved: 'Approved',
      declined: 'Declined',
      gone: 'No longer waiting',
      cancelled: 'Cancelled',
    },
    lock: 'Answer the request above to continue.',
    question: {
      none: '(none)',
      gateway:
        'Approve {{tool}} (risk={{risk}})?\nThis mutating action is WITHHELD until you accept.',
      args: 'args',
      omitted_one: '… {{count}} more character not shown: the card has a length limit.',
      omitted_other: '… {{count}} more characters not shown: the card has a length limit.',
      omittedArgs_one: '… {{count}} more argument not shown: the card has a length limit.',
      omittedArgs_other: '… {{count}} more arguments not shown: the card has a length limit.',
      target: 'target: {{target}}',
      shell:
        'Approve the shell_exec command?\ndirectory: {{cwd}}\ncommand:\n{{command}}\nsha256: {{digest}}',
      shellEnv: 'environment variables: {{env}}',
      shellBackground: 'in the background: yes',
      shellTimeout: 'timeout_ms: {{timeout}}',
      shellScope:
        'Approving covers this command text in this directory, and whatever that text points to when it runs.',
      shellFields: {
        cwd: 'directory',
        command: 'command',
        env: 'environment variables',
        background: 'in the background',
        yes: 'yes',
        timeout: 'timeout_ms',
      },
      once: 'once',
      plugin: {
        install:
          'Approve plugin install?\nplugin: {{plugin}}\nsource: {{source}}\nskills {{skills}}\nconnectors {{connectors}}\nskipped {{skipped}}\nmcp: {{mcp}}\nnotes {{notes}}\nsha256: {{digest}}',
        remove:
          'Approve plugin removal?\nplugin: {{plugin}}\nsource: {{source}}\nskills {{skills}}\nconnectors {{connectors}}\nplugin data: {{data}}\nsha256: {{digest}}',
        none: 'none',
        mcpEnabled: 'enabled',
        mcpDisabled: 'disabled — {{reason}}',
        dataKept: 'kept',
        dataDeleted: 'deleted in your box',
      },
      mcp: {
        remove:
          'Approve MCP server removal?\nserver: {{server}}\nruns: {{runs}}\ncredentials deleted: {{credentials}}\nsha256: {{digest}}',
        noCredentials: 'none',
      },
      task: {
        cancel:
          'Approve cancelling a task not scheduled in this chat?\ntask: {{task}}\nkind: {{kind}}\nschedule: {{schedule}}\nnext run: {{next}}\npayload: {{payload}}\nsha256: {{digest}}',
        noNextRun: 'none',
      },
      scheduledConsent: {
        card: 'Approve this scheduled agent_job and the destructive tools its runs may use?\ngoal: {{goal}}\nschedule: {{schedule}}\nfirst run: {{when}}\ntools:\n{{tools}}\nsha256: {{digest}}',
        recipients: 'recipients',
        noDestructive: 'Its runs use no destructive action.',
        title: 'Scheduled task',
        goal: 'Goal',
        schedule: 'Cadence',
        everyMinutes_one: 'Every minute',
        everyMinutes_other: 'Every {{count}} minutes',
        when: 'First run',
        tools: 'Destructive tools its runs may use',
      },
    },
    // The gateway's approval scopes (amendment #127). It ships a stable code and an
    // English fallback; these are the words the cockpit puts on the buttons.
    scope: {
      once: 'Approve once',
      session: 'Approve {{subject}} for this conversation',
      always: 'Always approve {{subject}}, tasks included',
      more: 'Other durations',
    },
    // A message that leaves is sent or not sent. "Sent" is the answer that lets the turn go on, not
    // proof of delivery; before it, an approved message is held.
    message: {
      send: 'Send',
      decline: "Don't send",
      sent: 'Sent',
      held: 'Approved · leaves once you answer the others',
      notSent: 'Not sent',
    },
    edit: {
      open: 'Edit',
      save: 'Save',
      cancel: 'Cancel',
      edited: 'Edited',
      empty: 'This field cannot be empty.',
      tooLong: 'The text is too long. Shorten it and try again.',
      loadError: 'The full text could not be read. Try again.',
      refused:
        'Your changes were not accepted and nothing was sent. Correct the text and try again.',
    },
    card: {
      freeText: 'Your answer',
      freeTextPlaceholder: 'Type your answer',
      answer: 'Answer',
      decline: 'Decline',
      cancel: 'Cancel run',
      declined: 'Declined.',
      answered: 'Answered.',
      cancelled: 'Run cancelled.',
      confirmCancel: 'Stop this run?',
      confirmCancelYes: 'Stop run',
      confirmCancelNo: 'Keep running',
      error: "Couldn't resume this run. It may have already been answered or cancelled.",
      busy: 'Conversation busy: try again in a moment.',
    },
    terminal: {
      expired: 'Expired — auto-resolved.',
    },
  },
};

export const approvalIt = {
  approval: {
    frame: {
      approval: 'Approvazione richiesta',
      input: 'Input richiesto',
      shell: 'Comando nella shell',
      destructive: 'Azione distruttiva',
    },
    group: {
      title: '{{count}} richieste da approvare',
      progress: '{{done}} di {{total}}',
      approved: 'Approvata',
      declined: 'Rifiutata',
      gone: 'Non più in attesa',
      cancelled: 'Annullata',
    },
    lock: 'Rispondi alla richiesta qui sopra per continuare.',
    question: {
      none: '(nessuno)',
      gateway:
        'Approva {{tool}} (rischio={{risk}})?\nQuesta azione mutante resta BLOCCATA finché non accetti.',
      args: 'argomenti',
      omitted_one: '… {{count}} carattere oltre il limite della scheda.',
      omitted_other: '… {{count}} caratteri oltre il limite della scheda.',
      omittedArgs_one: '… {{count}} argomento oltre il limite della scheda.',
      omittedArgs_other: '… {{count}} argomenti oltre il limite della scheda.',
      target: 'oggetto: {{target}}',
      shell:
        'Approva il comando shell_exec?\ndirectory: {{cwd}}\ncomando:\n{{command}}\nsha256: {{digest}}',
      shellEnv: "variabili d'ambiente: {{env}}",
      shellBackground: 'in background: sì',
      shellTimeout: 'timeout_ms: {{timeout}}',
      shellScope:
        "L'approvazione vale per il testo di questo comando in questa directory, e per ciò a cui quel testo rimanda quando viene eseguito.",
      shellFields: {
        cwd: 'cartella',
        command: 'comando',
        env: "variabili d'ambiente",
        background: 'in background',
        yes: 'sì',
        timeout: 'timeout_ms',
      },
      once: 'una volta',
      plugin: {
        install:
          "Approva l'installazione del plugin?\nplugin: {{plugin}}\norigine: {{source}}\ncompetenze {{skills}}\nconnettori {{connectors}}\nsaltati {{skipped}}\nmcp: {{mcp}}\nnote {{notes}}\nsha256: {{digest}}",
        remove:
          'Approva la rimozione del plugin?\nplugin: {{plugin}}\norigine: {{source}}\ncompetenze {{skills}}\nconnettori {{connectors}}\ndati del plugin: {{data}}\nsha256: {{digest}}',
        none: 'nessuno',
        mcpEnabled: 'attivo',
        mcpDisabled: 'disattivato — {{reason}}',
        dataKept: 'conservati',
        dataDeleted: 'eliminati nel tuo box',
      },
      mcp: {
        remove:
          'Approva la rimozione del server MCP?\nserver: {{server}}\nesegue: {{runs}}\ncredenziali eliminate: {{credentials}}\nsha256: {{digest}}',
        noCredentials: 'nessuna',
      },
      task: {
        cancel:
          "Approva l'annullamento di un'attività non pianificata in questa chat?\nattività: {{task}}\ntipo: {{kind}}\npianificazione: {{schedule}}\nprossima esecuzione: {{next}}\ncontenuto: {{payload}}\nsha256: {{digest}}",
        noNextRun: 'nessuna',
      },
      scheduledConsent: {
        card: 'Approva questa attività pianificata e gli strumenti distruttivi che le sue esecuzioni possono usare?\nobiettivo: {{goal}}\npianificazione: {{schedule}}\nprima esecuzione: {{when}}\nstrumenti:\n{{tools}}\nsha256: {{digest}}',
        recipients: 'destinatari',
        noDestructive: 'Le sue esecuzioni non usano azioni distruttive.',
        title: 'Attività pianificata',
        goal: 'Obiettivo',
        schedule: 'Cadenza',
        everyMinutes_one: 'Ogni minuto',
        everyMinutes_other: 'Ogni {{count}} minuti',
        when: 'Prima esecuzione',
        tools: 'Strumenti distruttivi che le sue esecuzioni possono usare',
      },
    },
    scope: {
      once: 'Approva una volta',
      session: 'Approva {{subject}} per questa conversazione',
      always: 'Approva sempre, anche nei task: {{subject}}',
      more: 'Altre durate',
    },
    message: {
      send: 'Invia',
      decline: 'Non inviare',
      sent: 'Inviata',
      held: 'Approvata · parte quando rispondi anche alle altre',
      notSent: 'Non inviata',
    },
    edit: {
      open: 'Modifica',
      save: 'Salva',
      cancel: 'Annulla',
      edited: 'Modificato',
      empty: 'Questo campo non può restare vuoto.',
      tooLong: 'Il testo è troppo lungo. Accorcialo e riprova.',
      loadError: 'Non riesco a leggere il testo intero. Riprova.',
      refused:
        'Le modifiche non sono state accettate e non è partito niente. Correggi il testo e riprova.',
    },
    card: {
      freeText: 'La tua risposta',
      freeTextPlaceholder: 'Scrivi la tua risposta',
      answer: 'Rispondi',
      decline: 'Rifiuta',
      cancel: 'Annulla esecuzione',
      declined: 'Rifiutata.',
      answered: 'Risposta inviata.',
      cancelled: 'Esecuzione annullata.',
      confirmCancel: 'Fermare questa esecuzione?',
      confirmCancelYes: 'Ferma esecuzione',
      confirmCancelNo: 'Continua',
      error:
        'Impossibile riprendere questa esecuzione. Potrebbe essere già stata gestita o annullata.',
      busy: 'Conversazione occupata: riprova tra poco.',
    },
    terminal: {
      expired: 'Scaduta — risolta automaticamente.',
    },
  },
};
