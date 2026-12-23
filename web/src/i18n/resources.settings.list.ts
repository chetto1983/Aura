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
  technical: 'Dettagli tecnici',
} as const;
