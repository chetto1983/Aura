// The Activity panel's words (`activity.*`, spec 2026-12-20-activity-panel-design.md). Add every
// key to BOTH en AND it: a missing key in either language fails the parity gate.

export const activityEn = {
  activity: {
    title: 'Activity',
    toggleAria: 'Activity',
    resize: 'Resize activity sidebar',
    upcoming: 'Next',
    today: 'Today',
    yesterday: 'Yesterday',
    empty: 'Nothing',
    more: '{{count}} more',
    openBoard: 'See all activity',
    running: 'Running',
    retries: '{{count}} attempts',
    interrupted: 'Interrupted (restart)',
    close: 'Close the activity panel',
    loading: 'Loading activity…',
    error: 'Could not load the activity.',
  },
};

export const activityIt = {
  activity: {
    title: 'Attività',
    toggleAria: 'Attività',
    resize: 'Ridimensiona barra attività',
    upcoming: 'Prossime',
    today: 'Oggi',
    yesterday: 'Ieri',
    empty: 'Niente',
    more: 'Altre {{count}}',
    openBoard: 'Vedi tutte le attività',
    running: 'In corso',
    retries: '{{count}} tentativi',
    interrupted: 'Interrotta (riavvio)',
    close: 'Chiudi il pannello attività',
    loading: 'Caricamento attività…',
    error: 'Impossibile caricare le attività.',
  },
};
