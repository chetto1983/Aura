//go:build db_integration

package crm_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

// A save that waits for its turn to read a large text holds neither a transaction nor a connection: eight of
// them leave a pool of four free for everybody else.
func TestLargeNotesWaitWithNothingHeld(t *testing.T) {
	_, caller, plain, _ := writing(t)
	config, err := pgxpool.ParseConfig(plain.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	config.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	store, note := crm.New(pool, crm.Options{}), kind(t, "note")
	held, err := store.Create(t.Context(), caller, byHand, note, write(t, note, `{"title":"Corta"}`))
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(strings.Repeat("Una riga di una nota molto lunga.\n\n", 2500))
	if err != nil {
		t.Fatal(err)
	}
	large := write(t, note, `{"title":"Lunga","custom_fields":{"body":`+string(body)+`}}`)

	release, readBefore := crm.HoldLargeTexts(), pool.Stat().AcquireCount()
	saved := make(chan error, 8)
	for i := range 8 {
		go func() {
			var err error
			if i%2 == 0 {
				_, err = store.Create(t.Context(), caller, byHand, note, large)
			} else {
				_, err = store.Update(t.Context(), caller, byHand, note, held.ID, large)
			}
			saved <- err
		}()
	}
	// Each reads the fields first. After the eight readings no connection is held, and stays so.
	deadline := time.Now().Add(20 * time.Second)
	for free := 0; free < 30; time.Sleep(10 * time.Millisecond) {
		free++
		if now := pool.Stat(); now.AcquiredConns() != 0 || now.AcquireCount() < readBefore+8 {
			free = 0
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d connections are held by saves that wait", pool.Stat().AcquiredConns())
		}
	}
	if done := len(saved); done != 0 {
		t.Errorf("%d saves did not wait for their turn", done)
	}
	reading, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := store.Get(reading, caller, note, held.ID, nil); err != nil {
		t.Errorf("a read while eight saves wait: %v", err)
	}
	release()
	for range 8 {
		if err := <-saved; err != nil {
			t.Error(err)
		}
	}

	// A caller who gives up while waiting saves nothing.
	release = crm.HoldLargeTexts()
	defer release()
	before := crmtest.Rows(t, plain)
	giving, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer stop()
	if _, err := store.Create(giving, caller, byHand, note, large); err == nil {
		t.Error("a save was made without its turn")
	}
	for table, sum := range crmtest.Rows(t, plain) {
		if before[table] != sum {
			t.Errorf("a save given up changes %s", table)
		}
	}
}

// A rich text that another writer kept in its own form, and that ours would keep as what is sent, is no change.
func TestAStoredTextOursWouldKeepTheSameIsNoChange(t *testing.T) {
	t.Parallel()
	store, caller, pool, _ := writing(t)
	note := kind(t, "note")
	made, err := store.Create(t.Context(), caller, byHand, note, write(t, note, `{"title":"Forma","custom_fields":{"body":"<p>Ciao</p>"}}`))
	if err != nil {
		t.Fatal(err)
	}
	exec(t, pool, "UPDATE custom_field_values SET text_value = '<div>Ciao</div>' WHERE entity_id = '"+made.ID+"' AND text_value = '<p>Ciao</p>'")
	before := crmtest.Rows(t, pool)
	if _, err := store.Update(t.Context(), caller, byHand, note, made.ID, write(t, note, `{"custom_fields":{"body":"<p>Ciao</p>"}}`)); err != nil {
		t.Fatal(err)
	}
	for table, sum := range crmtest.Rows(t, pool) {
		if before[table] != sum {
			t.Errorf("the same text sent again changes %s", table)
		}
	}
}
