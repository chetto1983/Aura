package mailalert

import "context"

// Context is what the operator's own data says about one mail's sender and conversation.
// List is a fact like the others, not a skip.
type Context struct {
	InCRM, OpenDeal, WroteBefore, OwnThread, List bool
}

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
// stage, so a deal counts as open when one carries the found record's company as its subtitle.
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

// Gatherer gathers a Context per mail and remembers what it read of the Sent folders.
type Gatherer struct {
	c       Caller
	crm     CRM
	threads map[string]map[string]bool
	wrote   map[string]bool
}

// NewGatherer gathers over one session pair and keeps what it reads of the Sent folders.
func NewGatherer(c Caller, crm CRM) *Gatherer {
	return &Gatherer{c: c, crm: crm, threads: map[string]map[string]bool{}, wrote: map[string]bool{}}
}

// Gather is one mail's Context. A call that fails is an error: a mail is never gathered as
// "no" for want of an answer.
func Gather(ctx context.Context, c Caller, crm CRM, m Mail) (Context, error) {
	return NewGatherer(c, crm).Gather(ctx, m)
}

// Gather is Gather on this Gatherer's caches.
func (g *Gatherer) Gather(ctx context.Context, m Mail) (Context, error) {
	address := bareAddress(m.From)
	x := Context{List: m.Bulk}
	var err error
	if x.InCRM, x.OpenDeal, err = g.crm.Lookup(ctx, address); err != nil {
		return Context{}, err
	}
	if x.WroteBefore, err = g.wroteTo(ctx, address); err != nil {
		return Context{}, err
	}
	if x.OwnThread, err = g.ownThread(ctx, m); err != nil {
		return Context{}, err
	}
	return x, nil
}

func (g *Gatherer) wroteTo(ctx context.Context, address string) (bool, error) {
	if got, ok := g.wrote[address]; ok {
		return got, nil
	}
	got, err := WroteTo(ctx, g.c, address)
	if err == nil {
		g.wrote[address] = got
	}
	return got, err
}

func (g *Gatherer) ownThread(ctx context.Context, m Mail) (bool, error) {
	if m.ThreadID == "" {
		return false, nil
	}
	if _, ok := g.threads[m.Account]; !ok {
		ids, err := g.sentThreads(ctx, m.Account)
		if err != nil {
			return false, err
		}
		g.threads[m.Account] = ids
	}
	return g.threads[m.Account][m.ThreadID], nil
}

// sentThreads is the thread ids of the rows in the account's own Sent folders: a thread id is
// one conversation per account, so another account's equal string means nothing.
func (g *Gatherer) sentThreads(ctx context.Context, account string) (map[string]bool, error) {
	sent, err := foldersWithRole(ctx, g.c, "sent")
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, f := range sent {
		if f.AccountID != account {
			continue
		}
		args := map[string]any{"folder_id": f.ID, "by_message": true}
		err := readPages(ctx, g.c, "list_messages", args, func(m wireMessage) (bool, error) {
			if m.ThreadID != "" {
				ids[m.ThreadID] = true
			}
			return true, nil
		})
		if err != nil {
			return nil, err
		}
	}
	return ids, nil
}
