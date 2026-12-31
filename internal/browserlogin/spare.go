package browserlogin

import (
	"context"
	"errors"
	"time"

	"github.com/chetto1983/aura/internal/identityctx"
)

// spareUnused is how long a prepared browser waits for its sign-in. agent-browser closes an idle
// Chrome after as long, counted from a later moment, so this always comes first.
const spareUnused = 3 * time.Minute

// spare is a browser opened before its person asks to sign in: on an empty page, without an
// authorization. Its keeper lets go of it once, to the start that takes it or by closing it.
type spare struct {
	session string
	life    context.Context // ends when nobody wants the browser any more
	drop    context.CancelFunc
	unused  context.Context // ends when a start takes it
	take    context.CancelFunc

	done chan struct{} // the keeper has let go; what follows is set by then
	// browser is nil when there is none to hand over: refused, dead or no longer wanted.
	browser  Session
	steps    steps
	closeErr error
}

// Prepare opens the browser of the owner's next sign-in and returns without waiting for it. It
// visits no page and starts no authorization. An owner has one browser: with an attempt under way
// or a spare already there it does nothing, and it does not make that spare last longer.
func (b *Login) Prepare(ctx context.Context, owner string) error {
	if err := b.options.CheckOwner(ctx, owner); err != nil {
		return err
	}
	for {
		b.mu.Lock()
		select {
		case <-b.closed:
			b.mu.Unlock()
			return errors.New(b.options.Messages.ShuttingDown)
		default:
		}
		p, s := b.pending[owner], b.spares[owner]
		if p == nil && s == nil {
			b.keepSpare(owner)
		}
		b.mu.Unlock()
		var closing <-chan struct{}
		switch {
		case p != nil && p.ctx.Err() != nil:
			closing = p.done
		case s != nil && s.life.Err() != nil:
			closing = s.done
		default:
			return nil
		}
		select {
		case <-closing:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Leave closes the owner's spare, if a start has not taken it.
func (b *Login) Leave(ctx context.Context, owner string) error {
	if err := b.options.CheckOwner(ctx, owner); err != nil {
		return err
	}
	b.mu.Lock()
	s := b.spares[owner]
	if s != nil {
		s.drop()
	}
	b.mu.Unlock()
	if s == nil {
		return nil
	}
	select {
	case <-s.done:
		return s.closeErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

// keepSpare starts a spare and its keeper. Called with b.mu held.
func (b *Login) keepSpare(owner string) {
	s := &spare{session: b.newSession(), done: make(chan struct{})}
	// Not the request's context: the browser outlives the request that asked for it.
	s.life, s.drop = context.WithCancel(identityctx.WithIdentityID(b.root, owner))
	s.unused, s.take = context.WithCancel(s.life)
	b.spares[owner] = s
	b.workers.Add(1)
	go b.keep(owner, s)
}

func (b *Login) keep(owner string, s *spare) {
	defer b.workers.Done()
	expiry := time.AfterFunc(b.spareTTL, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.spares[owner] == s {
			s.drop()
		}
	})
	defer expiry.Stop()
	browser, err := b.open(s.life, s.session, LaunchOptions{}, &s.steps)
	if err == nil {
		// No page, so no callback: this returns when a start takes the browser, when nobody
		// wants it any more or when it dies.
		_, err = browser.Callback(s.unused)
		if errors.Is(err, context.Canceled) && s.life.Err() == nil {
			s.browser = browser
		}
	} else if s.life.Err() == nil {
		b.logger.Info("browser sign-in not prepared", "kind", b.kind(), "identity_id", owner, "step", s.steps.at)
	}
	if s.browser == nil {
		s.drop()
		s.closeErr = b.closeBrowser(owner, browser)
	}
	b.mu.Lock()
	if b.spares[owner] == s {
		delete(b.spares, owner)
	}
	b.mu.Unlock()
	close(s.done)
}

// takeOver waits for the keeper of a spare this sign-in has taken, and returns its browser or nil.
// From here on the browser lives as long as the sign-in.
func (s *spare) takeOver(signIn context.Context) Session {
	context.AfterFunc(signIn, s.drop)
	<-s.done
	return s.browser
}
