// The main chat as the server lists it: always there, and first.
export const MAIN_CHAT = {
  ID: 'main-1',
  Title: 'Aura',
  TitleSet: true,
  Status: 'active',
  Kind: 'main',
  CreatedAt: '2026-01-01T00:00:00Z',
} as const;

/** What a test that mocks the conversations hooks puts in place of the list's reads. */
export const mainChatHooks = {
  useMainChat: () => MAIN_CHAT,
  useMainChatQuery: () => ({ chat: MAIN_CHAT, failed: false, retry: () => undefined }),
  useConversation: () => ({ data: undefined, error: null }),
};
