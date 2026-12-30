package docfields

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestARowSaysWhatBecameOfItsReading(t *testing.T) {
	rows := decodeRows([]map[string]any{
		{"file_name": "new.pdf"},
		{"file_name": "read.pdf", "df_fill": "filled"},
		{"file_name": "photo.jpg", "df_fill": "skipped"},
	})
	for i, want := range []string{"", "filled", "skipped"} {
		if rows[i].Fill != want {
			t.Errorf("%s: fill %q, want %q", rows[i].FileName, rows[i].Fill, want)
		}
		raw, err := json.Marshal(rows[i])
		if err != nil {
			t.Fatal(err)
		}
		said := strings.Contains(string(raw), `"fill":"`+want+`"`)
		if want == "" {
			said = !strings.Contains(string(raw), `"fill"`)
		}
		if !said {
			t.Errorf("%s: %s", rows[i].FileName, raw)
		}
	}
}
