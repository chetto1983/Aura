// The «Sicurezza» Settings pane: two-step sign-in (TOTP) through Authula's own routes. The key and
// the backup codes are shown once, at activation, and never again.

export const securityEn = {
  heading: 'Security',
  totp: {
    title: 'Two-step sign-in',
    description: 'After your password, Aura asks for a code from an authenticator app.',
    statusOn: 'On',
    statusOff: 'Off',
    statusUnknown: "Couldn't read whether two-step sign-in is on. Reload the page to try again.",
    enable: 'Turn on two-step sign-in',
    enabling: 'Starting…',
    scan: 'Scan this QR code with your authenticator app.',
    qrLabel: 'QR code for your authenticator app',
    keyLabel: 'Or type this key in the app',
    copyKey: 'Copy key',
    copied: 'Copied',
    codeLabel: '6-digit code from the app',
    confirm: 'Confirm and turn on',
    confirming: 'Checking…',
    cancel: 'Cancel',
    wrongCode: 'That code is not right. Check the app and try again.',
    actionFailed: "Couldn't complete the request. Try again.",
    enabledNotice: 'Two-step sign-in is on. Your next sign-in asks for a code.',
    backup: {
      title: 'Backup codes',
      help: 'Each code signs you in once if you lose your phone. Save them now: Aura will not show them again.',
      copy: 'Copy codes',
      download: 'Download .txt',
      fileHeader: 'Aura backup codes. Each code works once.',
    },
  },
} as const;

export const securityIt = {
  heading: 'Sicurezza',
  totp: {
    title: 'Verifica in due passaggi',
    description: "Dopo la password, Aura ti chiede un codice dall'app di autenticazione.",
    statusOn: 'Attiva',
    statusOff: 'Disattivata',
    statusUnknown:
      'Impossibile sapere se la verifica in due passaggi è attiva. Ricarica la pagina per riprovare.',
    enable: 'Attiva la verifica in due passaggi',
    enabling: 'Avvio…',
    scan: 'Inquadra questo codice QR con la tua app di autenticazione.',
    qrLabel: "Codice QR per l'app di autenticazione",
    keyLabel: "Oppure inserisci questa chiave nell'app",
    copyKey: 'Copia chiave',
    copied: 'Copiato',
    codeLabel: "Codice a 6 cifre dall'app",
    confirm: 'Conferma e attiva',
    confirming: 'Verifica…',
    cancel: 'Annulla',
    wrongCode: "Il codice non è corretto. Controlla l'app e riprova.",
    actionFailed: 'Non è stato possibile completare la richiesta. Riprova.',
    enabledNotice:
      'La verifica in due passaggi è attiva. Al prossimo accesso ti chiederà un codice.',
    backup: {
      title: 'Codici di backup',
      help: 'Ogni codice ti fa entrare una volta se perdi il telefono. Salvali ora: Aura non te li mostrerà più.',
      copy: 'Copia codici',
      download: 'Scarica .txt',
      fileHeader: 'Codici di backup di Aura. Ogni codice vale una volta.',
    },
  },
} as const;
