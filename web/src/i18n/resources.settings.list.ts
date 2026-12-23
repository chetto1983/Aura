// The list of the settings, its pages' titles and what their rows share.

export const listEn = {
  groups: {
    personal: 'For you',
    admin: 'Administration',
  },
  pages: {
    notifications: 'Notifications',
    profile: 'Your profile',
    mail: 'Mail and calendar',
    permissions: "Aura's permissions",
    sharing: 'Shared links',
    security: 'Security',
    model: 'Models',
    budget: 'Spending and limits',
    identities: 'People',
    channels: 'Telegram',
    'remote-access': 'Remote access',
    backends: 'Services',
    'mail-alerts': 'Which mail matters',
    reminders: 'Reminders and results',
  },
  state: {
    on: 'On',
    off: 'Off',
    blocked: 'Blocked',
    unavailable: 'Not available here',
  },
  notifications: {
    off: "Aura can't tell you anything while it is closed.",
    what: 'What tells you',
    waits: 'Aura is waiting for your answer',
    always: 'Always',
    mail: 'Important mail',
    when: 'When',
    error: "Couldn't save. Try again.",
  },
  technical: 'Technical details',
} as const;

export const listIt = {
  groups: {
    personal: 'Per te',
    admin: 'Amministrazione',
  },
  pages: {
    notifications: 'Notifiche',
    profile: 'Il tuo profilo',
    mail: 'Posta e calendario',
    permissions: 'Permessi di Aura',
    sharing: 'Link condivisi',
    security: 'Sicurezza',
    model: 'Modelli',
    budget: 'Spesa e limiti',
    identities: 'Persone',
    channels: 'Telegram',
    'remote-access': 'Accesso remoto',
    backends: 'Servizi',
    'mail-alerts': 'Quali mail contano',
    reminders: 'Promemoria e risultati',
  },
  state: {
    on: 'Attive',
    off: 'Spente',
    blocked: 'Bloccate',
    unavailable: 'Non disponibili qui',
  },
  notifications: {
    off: 'Aura non può avvisarti quando è chiusa.',
    what: 'Che cosa ti avvisa',
    waits: 'Aura aspetta una tua risposta',
    always: 'Sempre',
    mail: 'Mail importanti',
    when: 'Quando',
    error: 'Non sono riuscita a salvare. Riprova.',
  },
  technical: 'Dettagli tecnici',
} as const;
