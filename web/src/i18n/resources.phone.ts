// The phone frame's strings (`phone.*`), split out of resources.ts to keep that file under the
// 600-LOC cap. Add every key to BOTH en AND it.

export const phoneEn = {
  phone: {
    menu: 'Menu',
    menuUpdate: 'Menu, an update is waiting',
    more: 'More',
    waiting_one: '{{count}} decision is waiting',
    waiting_other: '{{count}} decisions are waiting',
    conversation: {
      actions: 'Conversation actions',
      busy: 'An agent is working',
    },
    conversations: {
      options: 'List options',
    },
    composer: {
      more: 'Add or adjust',
    },
  },
};

export const phoneIt = {
  phone: {
    menu: 'Menu',
    menuUpdate: "Menu, c'è un aggiornamento",
    more: 'Altro',
    waiting_one: '{{count}} decisione ti aspetta',
    waiting_other: '{{count}} decisioni ti aspettano',
    conversation: {
      actions: 'Azioni della conversazione',
      busy: 'Un agente sta lavorando',
    },
    conversations: {
      options: "Opzioni dell'elenco",
    },
    composer: {
      more: 'Aggiungi o regola',
    },
  },
};
