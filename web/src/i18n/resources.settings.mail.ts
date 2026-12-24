// The «Posta e calendario» page of the settings: the way to the accounts in Posta, the mail alerts, and
// for an admin the OAuth client each provider signs members in with.

export const mailEn = {
  accountsNote: 'Accounts are added and removed in Mail.',
  openPosta: 'Manage accounts in Mail',
  providerApps: {
    heading: 'Provider OAuth apps',
    summary: '{{configured}} of {{total}} configured',
    intro:
      'Set once per provider. Members then connect Google and Microsoft accounts in Mail without typing a client ID or secret.',
    configured: 'configured',
    notConfigured: 'not configured',
    secretStored:
      'A secret is stored. Leave empty to keep it; a new client ID needs its own secret.',
    save: 'Save',
    saved: 'Saved.',
    redirectHeading: 'Register this redirect URI',
    redirectHint:
      "Register this exact redirect URI in your Google Cloud 'Web application' OAuth client. It is the same for every Aura install, so registering it once is enough.",
    providerLabel: 'Provider',
    providers: {
      google: 'Google',
      microsoft365: 'Microsoft 365',
      outlookCom: 'Outlook.com',
    },
    fields: {
      clientId: 'Client ID',
      clientSecret: 'Client secret',
      tenantId: 'Tenant ID',
      tenantIdHint:
        'The directory (tenant) ID of your organization, one of its domains, or "organizations" for any work account.',
    },
  },
  alert: {
    pitch:
      'Aura reads your new mail and tells you when one matters. It never alerts you twice about the same mail.',
    off: 'The important mail alerts are off.',
    stateOn: 'Alerts on',
    stateOff: 'Alerts off',
    consent:
      'Turning this on lets Aura have a model read the sender, the subject and the first 600 characters of each new mail.',
    sentenceLabel: 'Alert me for…',
    sentencePlaceholder:
      'Avvisami per le mail di clienti, colleghi e persone con cui sto trattando qualcosa, e per scadenze o problemi che richiedono una mia azione.',
    sentenceHint: 'In your own words.',
    sentenceCount: '{{count}} of {{max}}',
    save: 'Save',
    memoryLabel: 'Add what Aura remembers about the sender',
    memoryPitch:
      "Searches Aura's memory for the sender and has the model read up to 600 characters of what it finds.",
    documentsLabel: 'Add your documents',
    documentsPitch:
      'Searches your documents for the mail’s subject and has the model read up to 600 characters of the passage it finds.',
    unread: "Couldn't read your mail alerts.",
    retry: 'Try again',
    error: "Couldn't save. Try again.",
  },
} as const;

export const mailIt = {
  accountsNote: 'Gli account si aggiungono e si rimuovono in Posta.',
  openPosta: 'Gestisci gli account in Posta',
  providerApps: {
    heading: 'App OAuth dei provider',
    summary: '{{configured}} su {{total}} configurati',
    intro:
      'Si impostano una volta per provider. Gli utenti poi collegano gli account Google e Microsoft in Posta senza inserire client ID o secret.',
    configured: 'configurato',
    notConfigured: 'non configurato',
    secretStored:
      'Un secret è salvato. Lascia vuoto per mantenerlo; un nuovo client ID richiede il suo secret.',
    save: 'Salva',
    saved: 'Salvato.',
    redirectHeading: 'Registra questo redirect URI',
    redirectHint:
      "Registra esattamente questo redirect URI nel tuo client OAuth Google Cloud di tipo 'Applicazione web'. È lo stesso per ogni installazione di Aura: basta registrarlo una volta.",
    providerLabel: 'Provider',
    providers: {
      google: 'Google',
      microsoft365: 'Microsoft 365',
      outlookCom: 'Outlook.com',
    },
    fields: {
      clientId: 'Client ID',
      clientSecret: 'Client secret',
      tenantId: 'Tenant ID',
      tenantIdHint:
        'Il Directory (tenant) ID della tua organizzazione, un suo dominio, oppure "organizations" per qualsiasi account di lavoro.',
    },
  },
  alert: {
    pitch:
      'Aura legge la posta nuova e ti avvisa quando ne arriva una che conta. Non ti avvisa due volte per la stessa mail.',
    off: 'Gli avvisi delle mail importanti sono spenti.',
    stateOn: 'Avvisi attivi',
    stateOff: 'Avvisi spenti',
    consent:
      'Accendendo l’interruttore autorizzi Aura a far leggere a un modello il mittente, l’oggetto e i primi 600 caratteri di ogni mail nuova.',
    sentenceLabel: 'Avvisami per…',
    sentencePlaceholder:
      'Avvisami per le mail di clienti, colleghi e persone con cui sto trattando qualcosa, e per scadenze o problemi che richiedono una mia azione.',
    sentenceHint: 'Con parole tue.',
    sentenceCount: '{{count}} su {{max}}',
    save: 'Salva',
    memoryLabel: 'Aggiungi ciò che Aura ricorda del mittente',
    memoryPitch:
      'Cerca il mittente nella memoria di Aura e fa leggere al modello fino a 600 caratteri di ciò che trova.',
    documentsLabel: 'Aggiungi i tuoi documenti',
    documentsPitch:
      'Cerca l’oggetto della mail nei tuoi documenti e fa leggere al modello fino a 600 caratteri del passaggio trovato.',
    unread: 'Non riesco a leggere i tuoi avvisi di posta.',
    retry: 'Riprova',
    error: 'Non sono riuscita a salvare. Riprova.',
  },
} as const;
