// The channels of the reminders and the results (RemindersPage), keyed by route; `unset` is the empty value.
export const profileDefaultNotifyEn = {
  unset: 'Ask me every time',
  telegram: 'Telegram',
  whatsapp: 'WhatsApp',
  stdout: 'Main chat',
  none: 'No notification',
} as const;

export const profileDefaultNotifyIt = {
  unset: 'Chiedimi ogni volta',
  telegram: 'Telegram',
  whatsapp: 'WhatsApp',
  stdout: 'Chat principale',
  none: 'Nessuna notifica',
} as const;
