// The person's «Non disturbare» on the Profile pane (QuietHoursSection): the hours when a notice
// waits for the window's end. An urgent or destructive one still goes out at once.

export const quietHoursEn = {
  heading: 'Do not disturb',
  pitch:
    'In the hours you choose, Aura keeps notices aside and sends them when the hours end. Urgent ones still arrive at once.',
  from: 'From',
  to: 'To',
  save: 'Save',
  same: 'The start and the end must differ.',
  unread: "Couldn't read your quiet hours.",
  error: "Couldn't save. Try again.",
} as const;

export const quietHoursIt = {
  heading: 'Non disturbare',
  pitch:
    'Nelle ore che scegli, Aura tiene da parte gli avvisi e te li manda quando finiscono. Quelli urgenti arrivano subito.',
  from: 'Dalle',
  to: 'Alle',
  save: 'Salva',
  same: "L'inizio e la fine devono essere diversi.",
  unread: 'Non riesco a leggere le tue ore di silenzio.',
  error: 'Non sono riuscita a salvare. Riprova.',
} as const;
