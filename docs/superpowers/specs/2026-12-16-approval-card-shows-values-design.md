# The approval card shows what it approves

Date: 2026-12-16. Status: approved by the operator in chat the same day.

## Why

On the lab VM, 2026-12-16, the agent asked to schedule a mail with `mail__send_message`. The card
read `argomenti: account_id, body, from, send_at, subject, to`: the names, not the values. The
operator: "non si vede il corpo della mail e così nessuno potrà accettare una cosa che non si
vede". The recipient, subject and body were only in the collapsed tool row, which the card covers.
The 2026-12-14 verification had noted the same gap and deferred it.

The gateway hid the values on purpose (`internal/gateway/review.go`, "secrets and message bodies
stay off the channel"), because the card also goes to Telegram, a third-party channel.

## Threat before defence

- **What the card protects:** the operator's decision on a gated action (a send, a delete that
  cannot be undone). A decision made without the content protects nothing: a mail to the wrong
  person, or a wrong body, is approved blind.
- **What hiding protected:** secrets the call carries (a mailbox password in Gofer's `add_account`
  and `update_account`) from being echoed into the cockpit's history and onto Telegram.
- **What already contains it:** nothing else shows the decision. The stored fingerprint pins what
  runs, not what was seen.

## Decision (operator, 2026-12-16)

The card shows every argument's value, in the cockpit and on Telegram. A value whose property the
tool's input schema marks `writeOnly: true` (JSON Schema's mark for a value that is written and
never read back) shows as `••••`. A tool's server marks its secrets; Aura reads the mark, with no
table of field names (CLAUDE.md, "No per-MCP code in Aura"). Gofer marks its two password fields in
the fork and upstream.

## LibreChat / Hermes

Read at LibreChat `0587a819` and Hermes `0f229601e3`.
- **LibreChat:** the approval sits on the tool call part itself (`client/src/components/Chat/
  Messages/Content/Part.tsx`, `ApprovalContext.tsx`), whose arguments are in view when the user
  decides. Its MCP schema code lists `writeOnly` only to strip it for Gemini
  (`packages/api/src/mcp/zod.ts`), so it masks nothing.
- **Hermes:** the ACP approval (`acp_adapter/permissions.py`) shows the full command and its
  description.
- **What Aura takes:** values in view, as both do. Aura adds the `writeOnly` mask, because its card
  also goes to Telegram.

## Approaches

1. **Values everywhere, `writeOnly` masked (chosen).** One rendering for every surface, the same
  as the shell card, which already shows the whole command on Telegram.
2. **Values in the cockpit only, names on Telegram.** Nothing new on Telegram, but a card approved
  from the phone stays blind. The operator chose 1.
3. **A table of secret field names in Aura** (`password`, `token`, …). Rejected: it is per-MCP
  knowledge in Aura, and it is a guess about names.

## Shape

- **The values.** Top-level arguments, one per line as `name: value`, in the order the call gives
  them. Strings print as they are, line breaks kept. Numbers and booleans print as literals. An
  array of strings prints joined with `, `. Anything else prints as compact JSON. Each line still
  passes `approvalLine`'s one-line rule for the name.
- **The mask.** `••••` replaces the value of any property whose schema has `writeOnly: true`, at
  any depth of nested object properties. In a nested object the whole object prints as JSON with
  the marked members masked.
- **Size.** The card has room for a real mail body. Telegram's 4096-character message limit is
  respected by the Telegram renderer, which cuts the values and says how many characters it left
  out and that the cockpit shows them all. A value cut on the cockpit side says so too; nothing is
  cut silently.
- **Surfaces.** The gateway card (`approvaltext.GatewayKey`): cockpit through i18next, Telegram
  through `RenderItalian`, and the gateway's English fallback question. The `target` line
  (`oggetto:`) stays.
- **Unchanged:** the fingerprint, the scopes, the three options, the shell card, the message-draft
  card, the scheduled-consent card.

### Rulings taken while building it (2026-12-16)

- **One text on every surface.** The cockpit's approvals endpoint passed the card through the
  log redactor, which turned `••••` into `[REDACTED]` and rewrote unmarked values that looked like
  tokens. The gateway card now reaches the cockpit as the gateway built it; the schema mask is the
  only mask.
- **A cut Telegram card is approved in the cockpit.** Telegram cuts each value, never a whole
  argument, so every name shows. When it had to cut anything, the card says how many characters it
  left out and offers no Approve on Telegram; declining stays there. A card that fits keeps its
  buttons. This follows the operator's rule that nobody accepts what they cannot see.
- **A card the gateway cut stays approvable in the cockpit.** Past 16 KiB of values the gateway
  shortens the longest values and says how many characters and arguments it left out; the tool
  call's own row, above the card, holds the whole call.
- **No forged lines.** A value's continuation lines are indented by two spaces, so only a real
  argument line starts at the margin, and the `oggetto:` line is always last. A name is one line
  without `: `.
- **Invisible characters.** Values drop the invisible format characters names already drop (line
  breaks and tabs kept). Emoji joined by ZWJ and text that needs ZWNJ may show slightly differently
  from what is sent.
- **Schemas Aura cannot read are masked.** The walk reads `properties`, `additionalProperties`,
  `items`, `allOf`/`anyOf`/`oneOf` and local `$ref`/`$defs`. A value that only `patternProperties`,
  `prefixItems` or a tuple `items` describes is masked, not shown.

## Not in scope

- A card for a tool whose server marks no secret but takes one: fixed in that server, as Gofer is.
- The model's own prose before the card.

## Left to the builder

The exact byte budgets (the card's limit and Telegram's cut), the rendering of nested arrays, and
how Gofer sets `WriteOnly` on the inferred schema.
