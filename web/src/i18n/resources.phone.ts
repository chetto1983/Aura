// The phone frame's strings (`phone.*`), split out of resources.ts to keep that file under the
// 600-LOC cap. Add every key to BOTH en AND it.

export const phoneEn = {
  phone: {
    menu: 'Menu',
    more: 'More',
    waiting_one: '{{count}} decision is waiting',
    waiting_other: '{{count}} decisions are waiting',
    conversation: {
      actions: 'Conversation actions',
    },
    composer: {
      more: 'Add or adjust',
    },
  },
};

export const phoneIt = {
  phone: {
    menu: 'Menu',
    more: 'Altro',
    waiting_one: '{{count}} decisione ti aspetta',
    waiting_other: '{{count}} decisioni ti aspettano',
    conversation: {
      actions: 'Azioni della conversazione',
    },
    composer: {
      more: 'Aggiungi o regola',
    },
  },
};
