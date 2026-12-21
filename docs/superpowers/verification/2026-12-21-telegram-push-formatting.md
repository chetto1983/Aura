# A Telegram push is formatted as a chat answer, its links' addresses shown (2026-12-21)

Commit 92a476cf7. Scheduled results reached Telegram with their Markdown raw (`**bold**`), because a
push went with no parse mode. The operator chose to format pushes as chat answers are, with every
link written out as "words (address)" so a mail subject cannot hide where a link goes (spec
2026-10-31-mail-calendar-watch-design.md §5.6, amended the same day).

## How it ran

- Lab VM on `aura:lab-fcf274ae1`, which contains 92a476cf7.
- At 22:27 the cockpit asked Aura for a one-off task at 22:30 sending this text unchanged to
  Telegram: `**[aura-misura] prova formato** — questa parola è in *corsivo* e questo è un
  collegamento: [sito di esempio](https://example.com)`.
- At 22:30 it arrived in the bot's chat, read in Telegram Web in the operator's Chrome.

## Measured

- `[aura-misura] prova formato` is bold, with no asterisks.
- The link reads `sito di esempio (https://example.com)`: the words, then the address, which
  Telegram makes clickable. No link preview.
- `*corsivo*` came out bold, not italic: the converter (gotg_md2html V2) follows Telegram's own
  Markdown, where a single asterisk is bold and an underscore italic. The chat path renders through
  the same function, so the same text in chat is bold too. Not changed by this commit.

## What this does not prove

- A mail alert with a subject carrying Markdown or a link: covered by the unit tests
  (`TestAPushIsFormattedWithItsLinksShownAndNoPreview`, the alert tests), not live.
- The plain-text fallback when Telegram refuses the HTML: unit test only.
- A push long enough to be split.
