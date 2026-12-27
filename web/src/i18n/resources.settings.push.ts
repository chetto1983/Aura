// The notifications on this device, in the settings (DeviceNotificationsSection) and in the
// chat's offer (NotifyOffer). Each state that has no switch has the one sentence that says what
// to do. `devices` is the list of every device that gets them (DeviceList).

export const pushEn = {
  heading: 'Notifications on this device',
  pitch: 'From here Aura tells you even when it is closed.',
  unanswered: "The browser's question was closed without an answer. Press again to answer it.",
  address:
    'From this address the browser does not allow notifications. Open Aura from its remote access address.',
  blocked:
    "Aura's notifications are blocked. Turn them on for {{browser}} in the phone's settings, and for this site in {{browser}}'s settings.",
  homeScreen: 'On iPhone, first add Aura to the Home Screen: Share, then Add to Home Screen.',
  unsupported: 'This browser cannot receive notifications.',
  unread: "Couldn't read this device's notifications.",
  error: "Couldn't save. Try again.",
  offer: {
    question: 'Should I tell you even when Aura is closed?',
    accept: 'Turn on',
    later: 'Not now',
  },
  devices: {
    heading: 'Devices that get notifications',
    here: 'This device',
    unnamed: 'Unnamed device',
    reached: 'Reached {{when}}',
    never: 'Never reached',
    failing: 'Not answering since {{when}}',
    remove: 'Remove',
    removeNamed: 'Remove {{name}}',
    question:
      'It will get no more notifications. Whoever has it stays signed in to Aura: to sign it out, change the password in Security.',
    cancel: 'Cancel',
    unread: "Couldn't read the list of devices.",
  },
} as const;

export const pushIt = {
  heading: 'Notifiche su questo dispositivo',
  pitch: 'Da qui Aura ti avvisa anche quando è chiusa.',
  unanswered:
    'La domanda del navigatore è stata chiusa senza una risposta. Premi di nuovo per rispondere.',
  address:
    "Da questo indirizzo il navigatore non permette le notifiche. Apri Aura dall'indirizzo di accesso remoto.",
  blocked:
    'Le notifiche di Aura sono bloccate. Accendile per {{browser}} nelle impostazioni del telefono, e per questo sito nelle impostazioni di {{browser}}.',
  homeScreen:
    'Su iPhone aggiungi prima Aura alla schermata Home: Condividi, poi Aggiungi alla schermata Home.',
  unsupported: 'Questo navigatore non può ricevere le notifiche.',
  unread: 'Non riesco a leggere le notifiche di questo dispositivo.',
  error: 'Non sono riuscita a salvare. Riprova.',
  offer: {
    question: 'Vuoi che ti avvisi anche ad Aura chiusa?',
    accept: 'Attiva',
    later: 'Non ora',
  },
  devices: {
    heading: 'Dispositivi che ricevono le notifiche',
    here: 'Questo dispositivo',
    unnamed: 'Dispositivo senza nome',
    reached: 'Raggiunto {{when}}',
    never: 'Mai raggiunto',
    failing: 'Non risponde da {{when}}',
    remove: 'Rimuovi',
    removeNamed: 'Rimuovi {{name}}',
    question:
      'Non riceverà più notifiche. Chi ha quel dispositivo resta collegato ad Aura: per scollegarlo cambia la password in Sicurezza.',
    cancel: 'Annulla',
    unread: "Non riesco a leggere l'elenco dei dispositivi.",
  },
} as const;
