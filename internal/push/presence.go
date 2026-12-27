package push

import (
	"maps"
	"sync"
	"time"
)

// inUseFor is how long a ping of the cockpit counts.
const inUseFor = 2 * time.Minute

// Presence is who is using the cockpit now. It is kept in memory: after a restart nobody is, until
// their page pings again, and a notice too many is the worst that comes of it.
type Presence struct {
	mu     sync.Mutex
	pinged map[string]time.Time
}

// Ping says that the person has just touched the cockpit in front of them.
func (p *Presence) Ping(identityID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	maps.DeleteFunc(p.pinged, func(_ string, at time.Time) bool { return time.Since(at) >= inUseFor })
	if p.pinged == nil {
		p.pinged = map[string]time.Time{}
	}
	p.pinged[identityID] = time.Now()
}

// InUse reports whether the person pinged in the last two minutes.
func (p *Presence) InUse(identityID string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	at, ok := p.pinged[identityID]
	return ok && time.Since(at) < inUseFor
}
