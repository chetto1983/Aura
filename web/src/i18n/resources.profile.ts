import { profileDefaultNotifyEn, profileDefaultNotifyIt } from './resources.profileDefaultNotify';

export const profileEn = {
  profile: {
    heading: 'Your profile',
    body: 'What Aura knows about you by declaration rather than by inference. It rides every turn, so keep it current — and clear anything that stops being true.',
    loading: 'Loading your profile...',
    error: "Couldn't load your profile. Check the server and try again.",
    saved: 'Profile saved.',
    saveError:
      "Couldn't save: {{message}}. Your changes are still here — fix the value and try again.",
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
      defaultNotify: 'Channel for reminders and scheduled results',
    },
    hints: {
      list: 'Comma-separated.',
      customInstructions: 'A sentence or two Aura should follow in every conversation.',
      vetoes:
        'Hard rules, comma-separated. These are prohibitions, not preferences — Aura is told them on every turn.',
      defaultNotify: 'Used when you do not name a channel. Aura says which channel it used.',
    },
    defaultNotify: profileDefaultNotifyEn,
    animate: {
      heading: 'Animate Aura',
      hint: "Stops Aura's animations in the chat.",
    },
    actions: {
      save: 'Save profile',
    },
  },
} as const;

export const profileIt = {
  profile: {
    heading: 'Il tuo profilo',
    body: "Quello che Aura sa di te perche gliel'hai detto, non perche l'ha dedotto. Viaggia in ogni turno: tienilo aggiornato e cancella cio che non e piu vero.",
    loading: 'Caricamento del profilo...',
    error: 'Impossibile caricare il profilo. Controlla il server e riprova.',
    saved: 'Profilo salvato.',
    saveError:
      'Salvataggio non riuscito: {{message}}. Le modifiche sono ancora qui — correggi il valore e riprova.',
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
      defaultNotify: 'Canale per promemoria e risultati pianificati',
    },
    hints: {
      list: 'Separati da virgola.',
      customInstructions: 'Una o due frasi che Aura deve seguire in ogni conversazione.',
      vetoes:
        'Regole dure, separate da virgola. Sono divieti, non preferenze — Aura le legge a ogni turno.',
      defaultNotify: 'Si usa quando non indichi un canale. Aura dice quale ha usato.',
    },
    defaultNotify: profileDefaultNotifyIt,
    animate: {
      heading: 'Anima Aura',
      hint: 'Ferma le animazioni di Aura nella chat.',
    },
    actions: {
      save: 'Salva profilo',
    },
  },
} as const;
