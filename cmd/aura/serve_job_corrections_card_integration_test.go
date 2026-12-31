//go:build db_integration

package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/swarm"
)

// corrects sends a change to the chat's only job, as the chat's model does.
func (c *jobChat) corrects(text string) {
	c.t.Helper()
	ctx, err := idempotency.WithWake(c.ctx, c.owner, c.convID, "test", text)
	if err != nil {
		c.t.Fatal(err)
	}
	if got, err := c.server.CorrectJob(ctx, c.owner, c.convID, "", text); err != nil || got.Outcome != "corrected" {
		c.t.Fatalf("correct = %+v, %v", got, err)
	}
}

// answersCard gives the answer to the one open card, and its worker goes on.
func (c *jobChat) answersCard(text string) {
	c.t.Helper()
	pending, err := c.run.PendingFor(c.ctx, c.convID)
	if err != nil || len(pending) != 1 {
		c.t.Fatalf("cards %+v, %v", pending, err)
	}
	if _, err := c.run.SubmitAnswer(c.ctx, pending[0].Token, runner.ResponseInput{Action: askuser.ActionAccept, Content: text}); err != nil {
		c.t.Fatal(err)
	}
	if n, err := swarm.NewDelegationResumeObserver(c.jobs).ProcessOnce(c.ctx, c.owner, 10); err != nil || n != 1 {
		c.t.Fatalf("%d workers go on, %v", n, err)
	}
	c.work()
}

var asks = agenttest.ToolCallTurn(newCall("ask_user", `{"question":"Quale listino?","kind":"clarification"}`))

// steps is a worker's model that takes one step after the other, and keeps what it was asked last.
func (c *jobChat) steps(last *llm.Request, steps ...func() agenttest.FakeTurn) {
	c.workers = saysFor(func(req llm.Request) agenttest.FakeTurn {
		*last = req
		if len(steps) == 0 {
			c.t.Error("the worker was asked once more")
			return agenttest.TextChunks("stop", "x")
		}
		step := steps[0]
		steps = steps[1:]
		return step()
	})
}

func gives(turn agenttest.FakeTurn) func() agenttest.FakeTurn {
	return func() agenttest.FakeTurn { return turn }
}

// inOrder fails unless the request holds each of texts once, in this order.
func inOrder(t *testing.T, req llm.Request, texts ...string) {
	t.Helper()
	var all strings.Builder
	for _, m := range req.Messages {
		all.WriteString(m.Content + "\n")
	}
	var found []string
	for _, text := range texts {
		if n := strings.Count(all.String(), text); n != 1 {
			t.Errorf("the worker reads %q %d times", text, n)
		}
		found = append(found, text)
	}
	slices.SortStableFunc(found, func(a, b string) int { return strings.Index(all.String(), a) - strings.Index(all.String(), b) })
	if !slices.Equal(found, texts) {
		t.Errorf("the worker reads %q, want %q", found, texts)
	}
}

// The person says "solo diretti", the worker reads it and then asks: their answer is their newest word,
// and the old change does not come back after it. The same when aura restarts with the card open, when
// the worker stops to ask a second time, and with a change of each moment.
func TestAnOldChangeDoesNotComeBackAfterAnAnswer(t *testing.T) {
	c := newJobChat(t)
	c.during = func() { c.corrects("solo diretti") }
	var last llm.Request
	c.steps(&last,
		gives(agenttest.ToolCallTurn(newCall("meanwhile", `{}`))),
		gives(asks),
		gives(asks),
		gives(agenttest.TextChunks("stop", "Parti alle 7")),
	)
	c.boots(agenttest.NewFakeClient())
	c.sendsOut("Voli", "voli per Oslo")
	c.work()
	inOrder(t, last, "voli per Oslo", "solo diretti")

	c.corrects("solo di mattina") // with the card open
	c.boots(agenttest.NewFakeClient())
	c.answersCard("anche con uno scalo")
	inOrder(t, last, "voli per Oslo", "solo diretti", "anche con uno scalo", "solo di mattina")

	c.answersCard("anche di sera")
	inOrder(t, last, "voli per Oslo", "solo diretti", "anche con uno scalo", "solo di mattina", "anche di sera")
	if c.working() != 0 {
		t.Error("the worker did not end")
	}
}

// The change comes when the worker has read its queue for the last time and is about to ask.
func TestAChangeBetweenTheLastReadingAndTheQuestionIsNotLost(t *testing.T) {
	c := newJobChat(t)
	var last llm.Request
	c.steps(&last,
		func() agenttest.FakeTurn { c.corrects("solo diretti"); return asks },
		gives(agenttest.TextChunks("stop", "Parti alle 7")),
	)
	c.boots(agenttest.NewFakeClient())
	c.sendsOut("Voli", "voli per Oslo")
	c.work()
	c.answersCard("il nuovo")
	inOrder(t, last, "voli per Oslo", "il nuovo", "solo diretti")
}

// An attempt that began with the change and stops to ask: the change is in its beginning, once. The
// attempt after the answer fails, and the next one goes on from the card with the same order.
func TestAChangeTheWorkerBeganWithStaysAtItsBeginning(t *testing.T) {
	c := newJobChat(t)
	var last llm.Request
	c.steps(&last,
		gives(asks),
		gives(agenttest.TextThenErr(errNoPage)),
		gives(agenttest.TextChunks("stop", "Parti alle 7")),
	)
	c.boots(agenttest.NewFakeClient())
	c.sendsOut("Voli", "voli per Oslo")
	c.corrects("solo diretti")
	c.work()
	c.answersCard("il nuovo")
	inOrder(t, last, "voli per Oslo", "solo diretti", "il nuovo")
	if c.working() != 0 {
		t.Error("the worker did not end")
	}
}
