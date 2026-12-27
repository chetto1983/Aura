package mcptools

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const (
	nsDelimiter    = "__"
	maxToolNameLen = 64
	hashLen        = 12
)

// sanitizeName restricts s to the LLM tool-name char class [a-zA-Z0-9_-], replacing
// every other rune with '_'. An empty result becomes "_" so a name is never blank.
// D-07 keeps '-' (Codex maps it to '_'); Aura is intentionally more permissive.
func sanitizeName(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "_"
	}
	return b.String()
}

// hashSuffix returns a deterministic "_<12hex>" disambiguation suffix for rawIdentity.
// SHA-256 here is a non-cryptographic collision disambiguator (Codex parity), NOT a
// security control: a forced collision still hits registerBridged's all-or-nothing refusal.
func hashSuffix(rawIdentity string) string {
	h := sha256.Sum256([]byte(rawIdentity))
	return "_" + hex.EncodeToString(h[:])[:hashLen]
}

// NamePrefix is what the model-facing names of a namespace's tools begin with.
func NamePrefix(namespace string) string {
	return sanitizeName(namespace) + nsDelimiter
}

// NamespacedName builds the model-facing <namespace>__<tool> name: both sides are
// sanitized, joined with the double-underscore delimiter, and the whole capped at
// maxToolNameLen. On overflow a deterministic hash suffix is appended; the tool part
// is truncated to fit, and the prefix itself is truncated when it alone exceeds the
// budget (WR-01) — so the OUTPUT length is bounded, not just the slice index. Cross-name
// collision disambiguation across one mount's batch is layered on top of this by registerBridged.
func NamespacedName(namespace, tool string) string {
	prefix := NamePrefix(namespace)
	base := prefix + sanitizeName(tool)
	if len(base) <= maxToolNameLen {
		return base
	}
	suffix := hashSuffix(namespace + "\x00" + tool)
	budget := maxToolNameLen - len(suffix)
	if len(prefix) > budget {
		// Truncating prefix[:budget] directly would strip the trailing nsDelimiter for
		// long namespaces, erasing the "__" boundary the shadow-protection invariant
		// relies on. Reserve delimiter space so "__" always survives.
		nsChars := max(budget-len(nsDelimiter), 0)
		return sanitizeName(namespace)[:nsChars] + nsDelimiter + suffix
	}
	return prefix + sanitizeName(tool)[:budget-len(prefix)] + suffix
}
