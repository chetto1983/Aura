package agent

import (
	"bytes"
	"encoding/json"
	"strings"
)

// repeatedKey returns the first two keys of one object, at any depth of raw, that encoding/json
// decodes into the same field: keys equal under bytes.EqualFold (encoding/json fold.go, Unicode
// folding included), a key written twice among them. The decoder keeps the last of them, while a
// record's jsonb keeps its keys sorted by length then bytes, so after the round trip another one
// is last: the accepted call would run with arguments the card never showed (Task 14 review,
// Important-1). raw is expected to be valid JSON; anything else has no repeat.
func repeatedKey(raw json.RawMessage) (earlier, later string, found bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	earlier, later, err := scanRepeatedKey(dec)
	return earlier, later, err == nil && later != ""
}

// scanRepeatedKey reads one value from dec, stopping at the first repeated key it finds.
func scanRepeatedKey(dec *json.Decoder) (earlier, later string, err error) {
	token, err := dec.Token()
	if err != nil {
		return "", "", err
	}
	open, ok := token.(json.Delim)
	if !ok {
		return "", "", nil
	}
	var keys []string
	for dec.More() {
		if open == '{' {
			token, err := dec.Token()
			if err != nil {
				return "", "", err
			}
			key, _ := token.(string)
			for _, seen := range keys {
				if strings.EqualFold(seen, key) {
					return seen, key, nil
				}
			}
			keys = append(keys, key)
		}
		if earlier, later, err := scanRepeatedKey(dec); err != nil || later != "" {
			return earlier, later, err
		}
	}
	_, err = dec.Token() // the closing delimiter
	return "", "", err
}
