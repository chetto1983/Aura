package mailalert

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// fakeGofer answers the tools as the fork's handlers do: structured JSON, newest first, a page
// at a time with next_offset.
type fakeGofer struct {
	accounts             []map[string]any
	folders              []map[string]any
	inbox                map[string][]map[string]any
	all                  []map[string]any
	sent                 []map[string]any
	sentFolders          map[string][]map[string]any
	read                 map[string]map[string]any
	failList             map[string]bool
	failAccounts         bool
	syncs                int
	failRead, failSearch bool
	// failAll fails the listing of every folder, which the tag pass reads; allReads counts it.
	failAll  bool
	allReads int
	// calls counts every call by tool.
	calls map[string]int
}

func (f *fakeGofer) Call(_ context.Context, tool string, args map[string]any) (string, error) {
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[tool]++
	switch tool {
	case "list_accounts":
		if f.failAccounts {
			return "", fmt.Errorf("gofer unreachable")
		}
		return js(map[string]any{"accounts": f.accounts}), nil
	case "list_folders":
		return js(map[string]any{"folders": f.folders}), nil
	case "sync_accounts":
		f.syncs++
		return js(map[string]any{"result": map[string]any{"started": true}}), nil
	case "read_message":
		if f.failRead {
			return "", fmt.Errorf("body of ada@secret.test unavailable")
		}
		if m, ok := f.read[args["message_id"].(string)]; ok {
			return js(m), nil
		}
		return js(map[string]any{"id": args["message_id"], "format": "text", "body": ""}), nil
	case "list_messages":
		if args["folder_id"] == "all" {
			f.allReads++
			if f.failAll {
				return "", fmt.Errorf("every folder unreachable")
			}
			return page(f.all, args), nil
		}
		if rows, ok := f.sentFolders[args["folder_id"].(string)]; ok {
			return page(rows, args), nil
		}
		account := args["account_id"].(string)
		if f.failList[account] {
			return "", fmt.Errorf("mail server unreachable")
		}
		return page(f.inbox[account], args), nil
	case "search_messages":
		if f.failSearch {
			return "", fmt.Errorf("search down")
		}
		return page(f.sent, args), nil
	}
	return "", fmt.Errorf("unknown tool %s", tool)
}

func js(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func page(rows []map[string]any, args map[string]any) string {
	offset, limit := args["offset"].(int), args["limit"].(int)
	end := min(offset+limit, len(rows))
	out := map[string]any{"messages": []map[string]any{}, "total": len(rows)}
	if offset < end {
		out["messages"] = rows[offset:end]
	}
	if end < len(rows) {
		out["next_offset"] = end
	}
	return js(out)
}

func account(id, provider string) map[string]any {
	return map[string]any{"id": id, "name": id, "email": id + "@example.test", "provider": provider, "mail_sync": true, "contacts_sync": false, "calendar_sync": false}
}

func row(id, account, from string, at time.Time, tags ...string) map[string]any {
	m := map[string]any{
		"id": id, "account_id": account, "folder_id": account + "-inbox", "date": at.Format(time.RFC3339),
		"from": map[string]any{"name": "Someone", "email": from}, "subject": "s", "read": false,
	}
	if len(tags) > 0 {
		m["tags"] = tags
	}
	return m
}

func fixedNow() time.Time {
	return time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
}

func noSettle(t *testing.T) {
	t.Helper()
	old := syncSettle
	syncSettle = 0
	t.Cleanup(func() { syncSettle = old })
}
