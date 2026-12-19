package mailalert

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestPoolMarks(t *testing.T) {
	now := fixedNow()
	t.Run("feedback beats the tag, which beats not alerted", func(t *testing.T) {
		ledger := newFakeLedger()
		text := Text{From: "Ada <ada@x.it>", Subject: "s", Lead: "l"}
		for id, r := range map[string]struct {
			verdict         Verdict
			tagged          bool
			feedback        string
			noText          bool
			want, inThePool bool
		}{
			"useful quiet":          {verdict: VerdictQuiet, feedback: FeedbackUseful, want: true, inThePool: true},
			"not useful tagged":     {verdict: VerdictAlerted, tagged: true, feedback: FeedbackNotUseful, inThePool: true},
			"tagged quiet":          {verdict: VerdictQuiet, tagged: true, want: true, inThePool: true},
			"quiet":                 {verdict: VerdictQuiet, inThePool: true},
			"alerted":               {verdict: VerdictAlerted},
			"alerted useful":        {verdict: VerdictAlerted, feedback: FeedbackUseful, want: true, inThePool: true},
			"capped":                {verdict: VerdictBaselineCap, inThePool: true},
			"capped, alerted":       {verdict: VerdictBaselineCapAlerted},
			"capped, alerted, no":   {verdict: VerdictBaselineCapAlerted, feedback: FeedbackNotUseful, inThePool: true},
			"refused":               {verdict: VerdictBaselineRejected},
			"refused, tagged":       {verdict: VerdictBaselineRejected, tagged: true},
			"refused, alerted, yes": {verdict: VerdictBaselineRejectedAlerted, feedback: FeedbackUseful},
			"unjudged":              {verdict: VerdictUnjudged},
			"dropped":               {verdict: VerdictDropped},
			"seen tagged with text": {verdict: VerdictSeen, tagged: true, want: true, inThePool: true},
			"seen tagged, no text":  {verdict: VerdictSeen, tagged: true, noText: true},
			"list, no text":         {verdict: VerdictSkippedList, noText: true},
		} {
			k := Key{Account: "a1", MessageID: id}
			row := Row{Key: k, Received: now.Add(-time.Hour), Verdict: r.verdict, Text: text}
			if r.noText {
				row.Text = Text{}
			}
			ledger.rows[k], ledger.tagged[k], ledger.feedback[k] = row, r.tagged, r.feedback
			pool, err := ledger.Pool(context.Background(), tickOwner, now.Add(-ledgerKeep))
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]bool{}
			for _, it := range pool {
				got[it.Mail.ID] = it.Yes
				if it.Mail.Account != "a1" || !it.Mail.Received.Equal(row.Received) || it.Text != row.Text || it.Mail.From != "ada@x.it" {
					t.Fatalf("%s: a pool mail is its row: %+v", id, it)
				}
			}
			yes, in := got[id]
			if in != r.inThePool || yes != r.want {
				t.Fatalf("%s: in the pool %v, yes %v", id, in, yes)
			}
			delete(ledger.rows, k)
		}
	})

	t.Run("a sender whose name holds a comma ranks by address", func(t *testing.T) {
		it, ok := poolEntry(Row{Received: now, Verdict: VerdictQuiet, Text: Text{From: "Rossi, Ada <Ada@X.it>"}}, false, "")
		if !ok || it.Mail.From != "ada@x.it" {
			t.Fatalf("pool mail %+v, %v", it, ok)
		}
	})

	t.Run("the daily tag pass", func(t *testing.T) {
		g := tickWorld(now)
		ledger := newFakeLedger()
		known, untagged := Key{Account: "a1", MessageID: "k"}, Key{Account: "a1", MessageID: "x"}
		text := Text{From: "Ada <ada@x.it>", Subject: "s", Lead: "l"}
		ledger.rows[known] = Row{Key: known, Received: now.Add(-5 * 24 * time.Hour), Verdict: VerdictQuiet, Text: text}
		ledger.rows[untagged] = Row{Key: untagged, Received: now.Add(-6 * 24 * time.Hour), Verdict: VerdictQuiet, Text: text}
		ledger.tagged[untagged] = true
		g.all = []map[string]any{
			row("k", "a1", "ada@x.it", now.Add(-5*24*time.Hour), "avviso"),
			row("u", "a1", "ugo@x.it", now.Add(-10*24*time.Hour), "Avviso"),
			row("n", "a1", "ugo@x.it", now.Add(-11*24*time.Hour), "altro"),
		}
		g.read["u"] = map[string]any{"id": "u", "from": map[string]any{"name": "Ugo", "email": "ugo@x.it"}, "subject": "Vecchia", "body": "testo"}

		s := chosen("")
		s.TagsReadAt = now.Add(-23 * time.Hour)
		tick(t, modelWatch(g, ledger, now, &tickDecider{}, s))
		if g.allReads != 0 || len(ledger.marked) != 0 {
			t.Fatalf("a pass within the day: %d reads, %d marks", g.allReads, len(ledger.marked))
		}

		s.TagsReadAt = now.Add(-25 * time.Hour)
		out := tick(t, modelWatch(g, ledger, now, &tickDecider{}, s))
		unseen := Key{Account: "a1", MessageID: "u"}
		if len(ledger.marked) != 1 || len(ledger.marked[0]) != 2 || !strings.Contains(out.Summary, "tags=read ") {
			t.Fatalf("marked %v, summary %q", ledger.marked, out.Summary)
		}
		if r := ledger.rows[unseen]; r.Verdict != VerdictSeen || r.Text.Subject != "Vecchia" || r.Text.From != "Ugo <ugo@x.it>" {
			t.Fatalf("a tagged mail the ledger never saw is written with its text: %+v", r)
		}
		pool, err := ledger.Pool(context.Background(), tickOwner, now.Add(-ledgerKeep))
		if err != nil {
			t.Fatal(err)
		}
		marks := map[string]bool{}
		for _, it := range pool {
			marks[it.Mail.ID] = it.Yes
		}
		if len(marks) != 3 || !marks["k"] || !marks["u"] || marks["x"] {
			t.Fatalf("marks %v", marks)
		}
	})

	t.Run("a pass leaves the tick's two days to the tick", func(t *testing.T) {
		g := tickWorld(now, row("1", "a1", "eve@y.it", now.Add(-time.Minute)), row("2", "a1", "ivo@y.it", now.Add(-2*time.Minute)))
		g.all = []map[string]any{
			row("1", "a1", "eve@y.it", now.Add(-time.Minute), "avviso"),
			row("2", "a1", "ivo@y.it", now.Add(-2*time.Minute), "avviso"),
		}
		ledger := newFakeLedger()
		waiting := Key{Account: "a1", MessageID: "2"}
		ledger.rows[waiting] = Row{Key: waiting, Received: now.Add(-2 * time.Minute), Verdict: VerdictUnjudged}
		s := chosen("")
		s.TagsReadAt = time.Time{}
		out := tick(t, modelWatch(g, ledger, now, &tickDecider{p: map[string]float64{"1": 0.9, "2": 0.9}}, s))
		if got := ledger.verdicts(); got["1"] != VerdictAlerted || got["2"] != VerdictAlerted ||
			!strings.Contains(out.Notice, "Offerta 1") || !strings.Contains(out.Notice, "Offerta 2") || len(ledger.marked) != 1 {
			t.Fatalf("a mail tagged on arrival was settled by the pass: verdicts %v, notice %q, marked %v", got, out.Notice, ledger.marked)
		}
	})

	t.Run("a tag pass that fails blocks no alert and is not done", func(t *testing.T) {
		g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-time.Minute)))
		g.failAll = true
		ledger := newFakeLedger()
		s := chosen("")
		s.TagsReadAt = time.Time{}
		out := tick(t, modelWatch(g, ledger, now, &tickDecider{p: map[string]float64{"1": 0.9}}, s))
		if out.Notice == "" || len(ledger.marked) != 0 || !strings.Contains(out.Summary, "tags=failed ") {
			t.Fatalf("notice %q, marked %v, summary %q", out.Notice, ledger.marked, out.Summary)
		}
	})
}
