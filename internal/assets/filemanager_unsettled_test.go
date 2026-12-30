package assets

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/docfields"
)

const allItHad = "notes, history, confirmation"

// keptRecords is a fields store that holds records and whose move may lose its answer or be refused:
// answer is given the number of the call and what applies it.
type keptRecords struct {
	fakeFields
	at     map[string]string
	answer func(call int, apply func()) error
}

func (k *keptRecords) Move(_ context.Context, _, fromKey, toKey string) error {
	k.calls = append(k.calls, fromKey+" -> "+toKey)
	return k.answer(len(k.calls), func() {
		record, held := k.at[fromKey]
		delete(k.at, toKey)
		delete(k.at, fromKey)
		if held {
			k.at[toKey] = record
		}
	})
}

var errLost = errors.New("the answer did not come")

// done moves the record, and doneOnce refuses every move after the first.
func done(_ int, apply func()) error { apply(); return nil }

func doneOnce(call int, apply func()) error {
	if call > 1 {
		return docfields.ErrNotMoved
	}
	return done(call, apply)
}

// lossyRows is an asset store whose relocation loses its answer, applied or not, and which may not be
// reached any more after it.
type lossyRows struct {
	*fakeAssetStore
	applies, unreachable, asked bool
}

func (r *lossyRows) Relocate(ctx context.Context, identityID, bucket string, moves []KeyMove) error {
	r.asked = true
	if r.applies {
		return errors.Join(errLost, r.fakeAssetStore.Relocate(ctx, identityID, bucket, moves))
	}
	return errLost
}

func (r *lossyRows) KeysHeld(ctx context.Context, identityID string, keys []string) ([]string, error) {
	if r.asked && r.unreachable {
		return nil, errors.New("database unreachable")
	}
	return r.fakeAssetStore.KeysHeld(ctx, identityID, keys)
}

// A write whose answer is lost may have been done. The record with the notes, the history and the
// confirmation, and the row a chat opens its attachment by, must then still stand over the bytes.
func TestARenameWhoseAnswerIsLostKeepsThePaperWhole(t *testing.T) {
	onlyOld, onlyNew, both := []string{"chat/a.pdf"}, []string{"chat/b.pdf"}, []string{"chat/a.pdf", "chat/b.pdf"}
	for name, tc := range map[string]struct {
		fields    func(int, func()) error
		rows      *lossyRows
		unsettled bool
		keys      []string
		record    string
	}{
		"the fields went": {
			fields:    func(_ int, apply func()) error { apply(); return errLost },
			unsettled: true, keys: both, record: "chat/b.pdf",
		},
		"the fields did not go": {
			fields:    func(int, func()) error { return errLost },
			unsettled: true, keys: both, record: "chat/a.pdf",
		},
		"the fields were refused": {
			fields: func(int, func()) error { return docfields.ErrNotMoved }, keys: onlyOld, record: "chat/a.pdf",
		},
		"the row went":       {fields: done, rows: &lossyRows{applies: true}, keys: onlyNew, record: "chat/b.pdf"},
		"the row did not go": {fields: done, rows: &lossyRows{}, keys: onlyOld, record: "chat/a.pdf"},
		"nobody can say where the row is": {
			fields: done, rows: &lossyRows{applies: true, unreachable: true},
			unsettled: true, keys: both, record: "chat/a.pdf",
		},
		"the fields cannot come back": {
			fields: doneOnce, rows: &lossyRows{},
			unsettled: true, keys: both, record: "chat/b.pdf",
		},
	} {
		t.Run(name, func(t *testing.T) {
			browser := opsFixture(t, "chat/a.pdf")
			rows := withAssetRow(browser, keyedRow("asset-row", "owner-1", "aura-assets", "chat/a.pdf", "a.pdf"))
			if tc.rows != nil {
				tc.rows.fakeAssetStore, browser.Rows = rows, tc.rows
			}
			fields := &keptRecords{at: map[string]string{"chat/a.pdf": allItHad}, answer: tc.fields}
			browser.Fields = fields

			_, err := browser.Rename(t.Context(), "owner-1", "/chat/a.pdf", "b.pdf")

			if renamed := slices.Equal(tc.keys, onlyNew); (err == nil) != renamed || errors.Is(err, ErrUnsettled) != tc.unsettled {
				t.Fatalf("err = %v, want unsettled %v", err, tc.unsettled)
			}
			keys := allKeys(t, browser)
			if slices.Sort(keys); !slices.Equal(keys, tc.keys) {
				t.Fatalf("keys = %v, want %v", keys, tc.keys)
			}
			if len(fields.at) != 1 || fields.at[tc.record] != allItHad {
				t.Fatalf("records = %v, want the paper's on %s", fields.at, tc.record)
			}
			if row, _ := rows.row("asset-row"); !slices.Contains(keys, row.ObjectKey) || !slices.Contains(keys, tc.record) {
				t.Fatalf("the row is on %s and the record on %s, with bytes on %v", row.ObjectKey, tc.record, keys)
			}
		})
	}
}

// Of a folder, what went before the lost answer comes back, and what may have gone keeps both its files.
func TestAFolderWhoseAnswerIsLostKeepsEveryPaperWhole(t *testing.T) {
	browser := opsFixture(t, "rossi/a.pdf", "rossi/b.pdf")
	fields := &keptRecords{
		at: map[string]string{"rossi/a.pdf": "a", "rossi/b.pdf": "b"},
		answer: func(call int, apply func()) error {
			apply()
			if call == 2 {
				return errLost
			}
			return nil
		},
	}
	browser.Fields = fields
	if _, err := browser.Rename(t.Context(), "owner-1", "/rossi", "bianchi"); !errors.Is(err, ErrUnsettled) {
		t.Fatalf("err = %v, want ErrUnsettled", err)
	}
	keys := allKeys(t, browser)
	for key := range fields.at {
		if !slices.Contains(keys, key) {
			t.Fatalf("a record on %s, with bytes on %v", key, keys)
		}
	}
	if len(fields.at) != 2 || len(fields.calls) != 3 {
		t.Fatalf("records %v after %v", fields.at, fields.calls)
	}
}

// arrivingRows is asked about a name, and a file with an asset row lands on it before the answer.
type arrivingRows struct {
	*fakeAssetStore
	arrive func()
}

func (r arrivingRows) KeysHeld(_ context.Context, _ string, keys []string) ([]string, error) {
	r.arrive()
	return keys, nil
}

func TestARefusedRenameRemovesNothingItDidNotCopy(t *testing.T) {
	browser := opsFixture(t, "chat/a.pdf")
	browser.Rows = arrivingRows{withAssetRow(browser), func() { putObject(t, browser, "chat/b.pdf", "theirs") }}
	if _, err := browser.Rename(t.Context(), "owner-1", "/chat/a.pdf", "b.pdf"); !errors.Is(err, ErrDestinationHeld) {
		t.Fatalf("err = %v, want ErrDestinationHeld", err)
	}
	if keys := allKeys(t, browser); len(keys) != 2 {
		t.Fatalf("keys = %v, want the file that arrived kept", keys)
	}
}

// A paper moved while it is renamed ended in two files: each had copied it before the other removed it.
func TestAMoveAndACopyWaitForARename(t *testing.T) {
	for name, write := range map[string]func(*Browser) error{
		"move": func(b *Browser) error {
			_, err := b.Move(context.Background(), "owner-1", []string{"/chat/a.pdf"}, "/archivio")
			return err
		},
		"copy": func(b *Browser) error {
			_, err := b.Copy(context.Background(), "owner-1", []string{"/chat/a.pdf"}, "/archivio")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			browser := opsFixture(t, "chat/a.pdf")
			unlock := LockFiles("owner-1")
			wrote := make(chan error, 1)
			go func() { wrote <- write(browser) }()
			select {
			case <-wrote:
				t.Error("it did not wait")
				unlock()
				return
			case <-time.After(50 * time.Millisecond):
			}
			unlock()
			if err := <-wrote; err != nil {
				t.Fatal(err)
			}
		})
	}
}
