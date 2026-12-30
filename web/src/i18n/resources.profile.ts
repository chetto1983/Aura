import { profileDefaultNotifyEn, profileDefaultNotifyIt } from './resources.profileDefaultNotify';

export const profileEn = {
  profile: {
    body: 'What Aura knows about you because you told it.',
    loading: 'Loading your profile...',
    error: "Couldn't load your profile. Check the server and try again.",
    saved: 'Profile saved.',
    saveError: "Couldn't save. Your changes are still here: try again.",
    refused: {
      tooLong:
        '{{field}} is too long, the limit is {{max}} characters (accented letters count double).',
      tooMany: '{{field}}: at most {{max}} entries.',
      entryTooLong:
        '{{field}}: one entry is too long, the limit is {{max}} characters (accented letters count double).',
    },
    fields: {
      name: 'Name',
      role: 'Role',
      company: 'Company',
      location: 'Location',
      timezone: 'Time zone',
      lang: 'Language',
      tonePreference: 'Tone',
      responseLength: 'Response length',
      expertise: 'Expertise',
      stack: 'Stack',
      projects: 'Projects',
      goals: 'Goals',
      interests: 'Interests',
      people: 'People',
      customInstructions: 'Custom instructions',
      vetoes: 'Never do',
    },
    hints: {
      list: 'Comma-separated.',
      company:
        'If your papers are made out to more than one company, write them all, separated by commas.',
      customInstructions: 'A sentence or two Aura should follow in every conversation.',
      vetoes:
        'Hard rules, comma-separated. These are prohibitions, not preferences — Aura is told them on every turn.',
      defaultNotify:
        'For reminders and results it applies when you name no channel. Followed mails go to Aura’s chat, or to Telegram if it is linked and you chose neither “Aura” nor “No notification”.',
    },
    defaultNotify: profileDefaultNotifyEn,
    actions: {
      save: 'Save profile',
    },
  },
} as const;

export const profileIt = {
  profile: {
    body: 'Quello che Aura sa di te perché gliel’hai detto tu.',
    loading: 'Caricamento del profilo...',
    error: 'Impossibile caricare il profilo. Controlla il server e riprova.',
    saved: 'Profilo salvato.',
    saveError: 'Non sono riuscita a salvare. Le modifiche sono ancora qui: riprova.',
    refused: {
      tooLong:
        '{{field}}: testo troppo lungo, il limite è {{max}} caratteri (le lettere accentate contano doppio).',
      tooMany: '{{field}}: al massimo {{max}} voci.',
      entryTooLong:
        '{{field}}: una voce è troppo lunga, il limite è {{max}} caratteri (le lettere accentate contano doppio).',
    },
    fields: {
      name: 'Nome',
      role: 'Ruolo',
      company: 'Azienda',
      location: 'Dove sei',
      timezone: 'Fuso orario',
      lang: 'Lingua',
      tonePreference: 'Tono',
      responseLength: 'Lunghezza risposte',
      expertise: 'Competenze',
      stack: 'Stack',
      projects: 'Progetti',
      goals: 'Obiettivi',
      interests: 'Interessi',
      people: 'Persone',
      customInstructions: 'Istruzioni personali',
      vetoes: 'Non fare mai',
    },
    hints: {
      list: 'Separati da virgola.',
      company:
        'Se le tue carte sono intestate a più ditte, scrivile tutte, separate da una virgola.',
      customInstructions: 'Una o due frasi che Aura deve seguire in ogni conversazione.',
      vetoes:
        'Regole dure, separate da virgola. Sono divieti, non preferenze — Aura le legge a ogni turno.',
      defaultNotify:
        'Per promemoria e risultati vale quando non indichi un canale. Le mail seguite vanno nella chat di Aura, o su Telegram se è collegato e non hai scelto né «Aura» né «Nessuna notifica».',
    },
    defaultNotify: profileDefaultNotifyIt,
    actions: {
      save: 'Salva profilo',
    },
  },
} as const;
