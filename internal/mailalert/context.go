package mailalert

import (
	"context"
	"errors"
	"time"
)

// Context is what the operator's own data says about one mail's sender and conversation.
type Context struct {
	InCRM, OpenDeal, WroteBefore, OwnThread bool
}

// ErrNotConfigured is a mount the person does not have: the caller answers it without a call.
var ErrNotConfigured = errors.New("the mount is not configured")

// CRM looks an address up in the team CRM.
type CRM interface {
	Lookup(ctx context.Context, address string) (inCRM, openDeal bool, err error)
}

const (
	crmSearchLimit = 5
	crmPerson      = "person"
	crmCompany     = "company"
	crmOpportunity = "opportunity"
)

type crmHit struct {
	Type     string `json:"type"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
}

// CRMSearcher is a CRM over the `crm` mount's `search` tool (internal/mcp/crm_records.go, CRMSearch).
type CRMSearcher struct {
	Caller Caller
}

func (s CRMSearcher) search(ctx context.Context, query string) ([]crmHit, error) {
	var answer struct {
		Results []crmHit `json:"results"`
	}
	args := map[string]any{"query": query, "limit": crmSearchLimit}
	if err := call(ctx, s.Caller, "search", args, &answer); err != nil {
		return nil, err
	}
	return answer.Results, nil
}

// Lookup finds the address among the CRM's people and companies. Relaticle's search gives no
// stage, so openDeal says only that a deal, open or closed, matches the address or carries the
// found record's company as its subtitle: a hit, not an open deal.
func (s CRMSearcher) Lookup(ctx context.Context, address string) (bool, bool, error) {
	hits, err := s.search(ctx, address)
	if err != nil {
		return false, false, err
	}
	inCRM, openDeal, company := false, false, ""
	for _, h := range hits {
		switch h.Type {
		case crmOpportunity:
			openDeal = true
		case crmCompany:
			inCRM, company = true, h.Title
		case crmPerson:
			inCRM = true
			if company == "" {
				company = h.Subtitle
			}
		}
	}
	if !inCRM || openDeal || company == "" {
		return inCRM, openDeal, nil
	}
	deals, err := s.search(ctx, company)
	if err != nil {
		return false, false, err
	}
	for _, h := range deals {
		if h.Type == crmOpportunity && h.Subtitle == company {
			return true, true, nil
		}
	}
	return true, false, nil
}

// Gatherer gathers a Context per mail. It remembers what it asked, so a sender's Sent search and
// an account's Sent folders are read once per run, an error included; a CRM lookup is kept only
// when it answers. A CRM the person does not have gives no CRM facts (Ruling 4), and is not asked
// again in the run.
type Gatherer struct {
	c          Caller
	crm        CRM
	noCRM      bool
	deals      map[string]crmAnswer
	firstWrote map[string]firstWrite
	threads    map[string]sentThreads
}

type crmAnswer struct{ inCRM, openDeal bool }

// firstWrite is FirstWroteTo's answer for one address, or the error its search failed with.
type firstWrite struct {
	at  time.Time
	err error
}

// sentThreads is an account's Sent threads, each at the date of its oldest row, or the error
// that read failed with.
type sentThreads struct {
	first map[string]time.Time
	err   error
}

// NewGatherer gathers over one mail session and one CRM.
func NewGatherer(c Caller, crm CRM) *Gatherer {
	return &Gatherer{
		c: c, crm: crm, deals: map[string]crmAnswer{},
		firstWrote: map[string]firstWrite{}, threads: map[string]sentThreads{},
	}
}

// Gather is one mail's Context as it stood when the mail arrived: a Sent row counts only when it
// is older than m.Received, since a reply sent after is the operator's answer to the mail, not
// something known on arrival. A call that fails is an error: a mail is never gathered as "no"
// for want of an answer.
func (g *Gatherer) Gather(ctx context.Context, m Mail) (Context, error) {
	address := bareAddress(m.From)
	if address == "" {
		return Context{}, errors.New("a mail with no sender")
	}
	var x Context
	crm, err := g.lookup(ctx, address)
	if err != nil {
		return Context{}, err
	}
	x.InCRM, x.OpenDeal = crm.inCRM, crm.openDeal
	if x.WroteBefore, err = g.wroteBefore(ctx, address, m.Received); err != nil {
		return Context{}, err
	}
	if x.OwnThread, err = g.ownThread(ctx, m); err != nil {
		return Context{}, err
	}
	return x, nil
}

func (g *Gatherer) lookup(ctx context.Context, address string) (crmAnswer, error) {
	if got, ok := g.deals[address]; ok || g.noCRM {
		return got, nil
	}
	in, deal, err := g.crm.Lookup(ctx, address)
	if errors.Is(err, ErrNotConfigured) {
		g.noCRM = true
		return crmAnswer{}, nil
	}
	if err != nil {
		return crmAnswer{}, err
	}
	g.deals[address] = crmAnswer{in, deal}
	return g.deals[address], nil
}

func (g *Gatherer) wroteBefore(ctx context.Context, address string, at time.Time) (bool, error) {
	first, ok := g.firstWrote[address]
	if !ok {
		first.at, first.err = FirstWroteTo(ctx, g.c, address)
		g.firstWrote[address] = first
	}
	if first.err != nil {
		return false, first.err
	}
	return !first.at.IsZero() && first.at.Before(at), nil
}

func (g *Gatherer) ownThread(ctx context.Context, m Mail) (bool, error) {
	if m.ThreadID == "" {
		return false, nil
	}
	read, ok := g.threads[m.Account]
	if !ok {
		read.first, read.err = g.readSentThreads(ctx, m.Account)
		g.threads[m.Account] = read
	}
	if read.err != nil {
		return false, read.err
	}
	first, found := read.first[m.ThreadID]
	return found && first.Before(m.Received), nil
}

// readSentThreads is the thread ids of the rows in the account's own Sent folders: a thread id is
// one conversation per account, so another account's equal string means nothing.
func (g *Gatherer) readSentThreads(ctx context.Context, account string) (map[string]time.Time, error) {
	sent, err := foldersWithRole(ctx, g.c, "sent")
	if err != nil {
		return nil, err
	}
	first := map[string]time.Time{}
	for _, f := range sent {
		if f.AccountID != account {
			continue
		}
		args := map[string]any{"folder_id": f.ID, "by_message": true}
		err := readPages(ctx, g.c, "list_messages", args, func(m wireMessage) (bool, error) {
			if m.ThreadID == "" {
				return true, nil
			}
			got, err := toMail(m)
			if err != nil {
				return false, err
			}
			if at, seen := first[m.ThreadID]; !seen || got.Received.Before(at) {
				first[m.ThreadID] = got.Received
			}
			return true, nil
		})
		if err != nil {
			return nil, err
		}
	}
	return first, nil
}
