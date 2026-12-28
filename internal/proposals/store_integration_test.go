//go:build db_integration

package proposals

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
)

func storeFor(t *testing.T) (*Store, *pgxpool.Pool, string) {
	t.Helper()
	pool := pgtest.MigratedPool(t)
	return NewStore(pool), pool, pgtest.SeedIdentity(t, pool, "proposals")
}

func offer(title string) Item {
	return Item{ID: itemID(title), Icon: "mail", Title: title, Reason: "Perché è l'ora.", Button: "Fai"}
}

func read(t *testing.T, s *Store, owner string, at time.Time) []Item {
	t.Helper()
	page, err := s.Read(context.Background(), owner, at)
	if err != nil {
		t.Fatal(err)
	}
	return page.Items
}

func last(t *testing.T, s *Store, owner string) Page {
	t.Helper()
	page, err := s.Last(context.Background(), owner)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func replace(t *testing.T, s *Store, owner string, items ...Item) {
	t.Helper()
	if err := s.Replace(context.Background(), owner, items, now); err != nil {
		t.Error(err)
	}
}

func leave(t *testing.T, s *Store, owner, id string) bool {
	t.Helper()
	left, err := s.Leave(context.Background(), owner, id)
	if err != nil {
		t.Error(err)
	}
	return left
}

func TestThePageRoundTrips(t *testing.T) {
	s, pool, owner := storeFor(t)
	ctx := context.Background()
	if page := last(t, s, owner); !page.SeenAt.IsZero() || !page.LookedAt.IsZero() {
		t.Fatalf("a person who never opened it: %+v", page)
	}
	opened := now.Add(-time.Hour)
	if got := read(t, s, owner, opened); len(got) != 0 {
		t.Fatalf("the first opening: %+v", got)
	}
	until := now.Add(2 * time.Hour)
	limited := offer("<b>Prepararti</b> per le 15:00")
	limited.Until = &until
	replace(t, s, owner, limited, offer("Rispondere"))

	if page := last(t, s, owner); !page.LookedAt.Equal(now) || !page.SeenAt.Equal(opened) {
		t.Fatalf("after a look: %+v", page)
	}
	got := read(t, s, owner, now)
	if len(got) != 2 || got[1] != offer("Rispondere") || got[0].Until == nil || !got[0].Until.Equal(until) || got[0].Title != limited.Title {
		t.Fatalf("read %+v", got)
	}
	if got := read(t, s, owner, until); len(got) != 1 || got[0].Title != "Rispondere" {
		t.Fatalf("past its hour: %+v", got)
	}
	if page := last(t, s, owner); !page.SeenAt.Equal(until) {
		t.Errorf("seen at %v, want %v", page.SeenAt, until)
	}

	replace(t, s, owner)
	var items, gone string
	if err := db.WithIdentityTxRaw(ctx, pool, owner, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT items::text, gone::text FROM aura.proposals WHERE identity_id = $1`, owner).Scan(&items, &gone)
	}); err != nil || items != "[]" || gone != "[]" {
		t.Errorf("empty lists are kept as %q and %q, %v", items, gone, err)
	}
}

// A row saved when a proposal still had a message, which the page never showed.
func TestAnOldRowLosesItsMessage(t *testing.T) {
	s, pool, owner := storeFor(t)
	ctx := context.Background()
	read(t, s, owner, now)
	replace(t, s, owner, offer("a"), offer("b"))
	row := func(sql string) (items string) {
		t.Helper()
		if err := db.WithIdentityTxRaw(ctx, pool, owner, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, sql, owner).Scan(&items)
		}); err != nil {
			t.Fatal(err)
		}
		return items
	}
	old := row(`UPDATE aura.proposals SET items = (SELECT jsonb_agg(i || '{"message":"Manda i contatti"}') FROM jsonb_array_elements(items) i)
		WHERE identity_id = $1 RETURNING items::text`)
	if !strings.Contains(old, "Manda i contatti") {
		t.Fatalf("the old row = %s", old)
	}
	if got := read(t, s, owner, now); len(got) != 2 || got[0] != offer("a") {
		t.Fatalf("read %+v", got)
	}
	leave(t, s, owner, itemID("a"))
	if left := row(`SELECT items::text FROM aura.proposals WHERE identity_id = $1`); strings.Contains(left, "message") || !strings.Contains(left, `"b"`) {
		t.Errorf("saved again as %s", left)
	}
}

func TestOffersOlderThanADayAreNotShown(t *testing.T) {
	s, _, owner := storeFor(t)
	read(t, s, owner, now)
	replace(t, s, owner, offer("a"))
	if got := titles(read(t, s, owner, now.Add(24*time.Hour))); got != "a" {
		t.Errorf("a day after the look: %q, want a", got)
	}
	if got := read(t, s, owner, now.Add(24*time.Hour+time.Second)); len(got) != 0 {
		t.Errorf("past a day: %+v, want none", got)
	}
}

func TestALeftProposalStaysAway(t *testing.T) {
	s, _, owner := storeFor(t)
	if leave(t, s, owner, "none") {
		t.Fatal("left a proposal of a page never opened")
	}
	read(t, s, owner, now)
	replace(t, s, owner, offer("a"), offer("b"))
	if !leave(t, s, owner, itemID("a")) || leave(t, s, owner, itemID("a")) {
		t.Fatal("the first Leave must find it, the second must not")
	}
	// The look that was at work meanwhile offers it again, in other letters.
	replace(t, s, owner, offer("A"), offer("c"))
	shown := read(t, s, owner, now)
	if titles(shown) != "c" {
		t.Fatalf("read %q, want c alone", titles(shown))
	}
	// A page that still shows the offer from before a look sets the repeated one aside.
	replace(t, s, owner, offer("c"))
	if !leave(t, s, owner, shown[0].ID) {
		t.Fatal("the same title is the same proposal after a look")
	}
	if page := last(t, s, owner); !slices.Equal(page.Gone, []string{"a", "c"}) || len(page.Items) != 0 {
		t.Fatalf("last = %+v", page)
	}
	for i := range 25 {
		replace(t, s, owner, offer(fmt.Sprint(i)))
		leave(t, s, owner, itemID(fmt.Sprint(i)))
	}
	if page := last(t, s, owner); len(page.Gone) != 20 || page.Gone[19] != "24" {
		t.Errorf("gone keeps %d titles, %v", len(page.Gone), page.Gone)
	}
}

func TestALookAndANotNowAtOnce(t *testing.T) {
	s, _, owner := storeFor(t)
	read(t, s, owner, now)
	for range 20 {
		if err := s.change(context.Background(), owner, func(p *Page) bool {
			p.Items, p.Gone = []Item{offer("a")}, nil
			return true
		}); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		wg.Go(func() { replace(t, s, owner, offer("a"), offer("b")) })
		wg.Go(func() {
			if !leave(t, s, owner, itemID("a")) {
				t.Error("the proposal was there before and after the look")
			}
		})
		wg.Wait()
		if got := titles(read(t, s, owner, now)); got != "b" {
			t.Fatalf("read %q, want b alone", got)
		}
	}
}

func TestAnotherPersonReadsNothing(t *testing.T) {
	s, pool, owner := storeFor(t)
	other := pgtest.SeedIdentity(t, pool, "proposals-other")
	read(t, s, owner, now)
	replace(t, s, owner, offer("a"))
	if got := read(t, s, other, now); len(got) != 0 {
		t.Fatalf("the other reads %+v", got)
	}
	if leave(t, s, other, itemID("a")) {
		t.Fatal("the other took it away")
	}
	var seen int
	if err := db.WithIdentityTxRaw(context.Background(), pool, other, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM aura.proposals`).Scan(&seen)
	}); err != nil || seen != 1 {
		t.Fatalf("row-level security shows %d rows, %v, want the other's own", seen, err)
	}
	if got := titles(read(t, s, owner, now)); got != "a" {
		t.Fatalf("the owner reads %q", got)
	}
}

type said struct {
	role, content string
	age           time.Duration
}

func addChat(t *testing.T, pool *pgxpool.Pool, owner, id, title, status string, turns ...said) {
	t.Helper()
	ctx := context.Background()
	if err := db.WithIdentityTxRaw(ctx, pool, owner, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO aura.conversations (id, title, identity_id, model, status)
			VALUES ($1, NULLIF($2, ''), $3, 'm', $4)`, id, title, owner, status); err != nil {
			return err
		}
		for i, turn := range turns {
			if _, err := tx.Exec(ctx, `INSERT INTO aura.conversation_turns (conversation_id, seq, role, content, created_at)
				VALUES ($1, $2, $3, $4, $5)`, id, i+1, turn.role, turn.content, time.Now().Add(-turn.age)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestChatsAreTheOnesThePersonWroteIn(t *testing.T) {
	s, pool, owner := storeFor(t)
	other := pgtest.SeedIdentity(t, pool, "proposals-chats")
	v7 := func() string { return uuid.Must(uuid.NewV7()).String() }
	hour := time.Hour
	addChat(t, pool, owner, v7(), "Offerta", "active", said{"user", "prima", 5 * hour}, said{"assistant", "ecco", 5 * hour},
		said{"user", "e il prezzo?", 4 * hour}, said{"assistant", "la chiudo domani", 4 * hour})
	addChat(t, pool, owner, v7(), "", "active", said{"user", "ciao", hour})
	addChat(t, pool, owner, v7(), "⏰ le notizie", "active", said{"assistant", "le notizie", hour})
	addChat(t, pool, owner, v7(), "Vecchia", "active", said{"user", "tempo fa", 100 * hour}, said{"assistant", "un report", hour})
	addChat(t, pool, owner, v7(), "Archiviata", "archived", said{"user", "x", hour})
	addChat(t, pool, owner, uuid.NewSHA1(uuid.New(), []byte("42")).String(), "Telegram", "active", said{"user", "dal telefono", 2 * hour})
	addChat(t, pool, other, v7(), "Altrui", "active", said{"user", "x", hour})

	got, err := s.Chats(context.Background(), owner, time.Now().Add(-72*hour))
	want := []Chat{{Asked: "ciao"}, {Title: "Telegram", Asked: "dal telefono"}, {Title: "Offerta", Asked: "e il prezzo?", Answered: "la chiudo domani"}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("chats = %+v, %v, want %+v", got, err, want)
	}
}

// In the main chat the turn written last may be a scheduled job's record, with a stranger's words in
// it: the look is told the last answer, not the record.
func TestAScheduledRecordIsNotTheLastAnswer(t *testing.T) {
	s, pool, owner := storeFor(t)
	id := uuid.Must(uuid.NewV7()).String()
	addChat(t, pool, owner, id, "Aura", "active", said{"user", "che ore sono?", time.Hour}, said{"assistant", "le tre", time.Hour},
		said{"assistant", "[Scheduled task agent_job 0199]\n\nrapporto di uno sconosciuto", time.Minute})
	if err := db.WithIdentityTxRaw(context.Background(), pool, owner, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(),
			`UPDATE aura.conversation_turns SET delivery_key = 'run:7' WHERE conversation_id = $1 AND seq = 3`, id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Chats(context.Background(), owner, time.Now().Add(-72*time.Hour))
	want := []Chat{{Title: "Aura", Asked: "che ore sono?", Answered: "le tre"}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("chats = %+v, %v, want %+v", got, err, want)
	}
}

// After a /clear the look is told only what was said since, and nothing of a chat where nothing was.
func TestAClearedChatIsToldFromItsClear(t *testing.T) {
	s, pool, owner := storeFor(t)
	closed, goesOn, noAnswer := uuid.NewString(), uuid.NewString(), uuid.NewString()
	before := []said{{"user", "il contratto", 5 * time.Hour}, {"assistant", "eccolo", 4 * time.Hour}}
	addChat(t, pool, owner, closed, "Chiusa", "active", before...)
	addChat(t, pool, owner, goesOn, "Ripartita", "active",
		append(before, said{"user", "la cena", 2 * time.Hour}, said{"assistant", "alle otto", 2 * time.Hour})...)
	addChat(t, pool, owner, noAnswer, "Senza risposta", "active", append(before, said{"user", "sei lì?", time.Hour})...)
	if err := db.WithIdentityTxRaw(context.Background(), pool, owner, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `UPDATE aura.conversations SET metadata = '{"cleared": {"seq": 2}}'
			WHERE id = ANY($1::uuid[])`, []string{closed, goesOn, noAnswer})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Chats(context.Background(), owner, time.Now().Add(-72*time.Hour))
	want := []Chat{{Title: "Senza risposta", Asked: "sei lì?"}, {Title: "Ripartita", Asked: "la cena", Answered: "alle otto"}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("chats = %+v, %v, want %+v", got, err, want)
	}
}
