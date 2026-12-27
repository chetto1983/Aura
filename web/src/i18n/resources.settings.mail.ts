// The «Posta e calendario» page of the settings: the way to the accounts in Posta and,
// for an admin, the OAuth client each provider signs members in with.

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
} as const;
