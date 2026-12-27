# CodeQL Go alerts: triage of the 23 open ones (2026-12-09)

**Status (2026-12-27):** closed, with the alerts opened since
([what was found](../verification/2026-12-27-codeql-go-triage.md)). Approach chosen by the operator in chat on
2026-12-09 ("vai con la 1").

## Intent

Code scanning shows 23 open CodeQL alerts on Aura's Go code. They were opened between
2026-10-27 and 2026-12-05 and nobody has triaged them: 2 critical, 9 high and 12 medium. The
operator wants each one closed for a reason that holds. A real one gets a fix with a test. A false
positive is dismissed with the trace that proves it. Nothing is dismissed unread, because a dismissal
that hides a real finding is the ignore that CLAUDE.md forbids.

## What the triage measured (CodeQL analysis 2356705358, commit `3f8ed2fcc`)

Each value was traced from its origin to the sink. The full traces are in the triage notes, which
the plan's Task 1 copies into the verification file.

| Alerts | Rule | Verdict | Why |
|---|---|---|---|
| #420 | request-forgery, `internal/embeddings/attest.go:57` | false positive | The base URL is the operator's `AURA_EMBED_BASE_URL`, set by env or by the admin-only `POST /api/settings/embedding-route`. The request is a bodiless GET. |
| #423 | request-forgery, `internal/cloudflareapi/client.go:117` | false positive | The host is the constant `https://api.cloudflare.com/client/v4`. Every path segment passes `resourcePath`, which rejects `/ \ ? # %` and dot segments. Redirects are off. |
| #451, #711, #714, #715, #716 | clear-text-logging | false positive, one cause | The source is `cfg.APIKey = rec.Key` (`runner_identity_llm.go:167`). CodeQL taints the whole config struct and the context that carries it. What is logged is errors, UUIDs, tool names and container ids, never the key. `RedactAttr` also scrubs credential shapes. |
| #452, #708, #709, #710, #712, #713, #719, #720, #721, #735 | log-injection | false positive | Every one of the nine sink lines has a constant message, and the tainted value is an attribute. Attributes are escaped by slog's JSON handler and quoted by the default text handler used during boot. |
| #717, #718 | allocation-size-overflow, `document_extract_xlsx.go:211,227` | false positive, code made honest | `col >= maxXlsxCols` (256) runs before `maxCol` grows, so the allocation is at most 256 cells. `colIndex` (`document_extract.go:293`) can still wrap on a very long cell ref, into a map key that is never read. |
| #722 | incorrect-integer-conversion, `storedjson.go:188` | false positive, code made honest | `escapedRune` only gets the 4 hex digits of a `\uXXXX`, so the value is at most 0xFFFF. It is parsed with bit size 32. |
| #535 | reflected-xss, `internal/agui/idempotency_http.go:438` | hardening | `copyTo` replays a mutation handler's response with no `X-Content-Type-Options: nosniff` and no default Content-Type. A cross-site request cannot send the required `Idempotency-Key`, so there is no victim today. The sink relies on every handler setting its own Content-Type. |

## Goals and non-goals

- **Goal.** Every one of the 23 alerts is closed for a reason that holds: either by code, or by a
  dismissal with its trace.
- **Non-goal.** No `redact.Line` wrapping of logged values, and no CodeQL query or config changes.
  Wrapping values is a defence with no threat behind it (CLAUDE.md, "threat before defence"), and a
  config change would hide the rules from every future alert too.

## Approaches

1. **Chosen.** Three code changes, and 18 dismissals with their reasons:
   - #535: `copyTo` sets `nosniff`, and a default Content-Type when the handler set none.
   - #722: `escapedRune` parses with bit size 16, which is the true bound.
   - #717 and #718: `colIndex` saturates instead of wrapping.

   The two behaviour-preserving changes state the invariant in code, so those alerts close because
   the code is right, not because of a dismissal.
2. **Minimal:** fix #535 and dismiss the other 22. Rejected: the wrap in `colIndex` would stay in
   the code.
3. **Wrap every flagged log value in `redact.Line`.** Rejected, for the reasons under Non-goal.

## Decided

- **Default Content-Type in `copyTo`.** When the handler set none, it is `application/json` if the
  body is valid JSON, and `text/plain; charset=utf-8` otherwise. `nosniff` is always set. A
  Content-Type the handler set is kept.
- **The `colIndex` cap.** It saturates at a value at least `maxXlsxCols`, so an oversized reference
  is still skipped by the existing guard.
- **Dismissal reasons.** "False positive" for every alert in the table marked so, each with a
  one-line trace.

## Left to the builder

- Where the `colIndex` cap constant lives.
- How the test captures the response headers.
