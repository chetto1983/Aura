package push

import (
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestPresenceLastsTwoMinutes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var p Presence
		uses := func(when string, anna, bruno bool) {
			t.Helper()
			if gotAnna, gotBruno := p.InUse("anna"), p.InUse("bruno"); gotAnna != anna || gotBruno != bruno {
				t.Errorf("%s in use: anna %t, bruno %t; want %t, %t", when, gotAnna, gotBruno, anna, bruno)
			}
		}
		uses("before any ping", false, false)
		p.Ping("anna")
		uses("at the ping", true, false)
		time.Sleep(2*time.Minute - time.Nanosecond)
		uses("just before two minutes", true, false)
		time.Sleep(time.Nanosecond)
		uses("at two minutes", false, false)
		p.Ping("anna")
		time.Sleep(time.Minute)
		p.Ping("anna")
		p.Ping("bruno")
		time.Sleep(time.Minute)
		uses("two minutes after the first of two pings", true, true)
	})
}

// A page that goes out of front ends it at once, for its own person, until they are back.
func TestPresenceEndsWhenThePageGoes(t *testing.T) {
	var p Presence
	p.Away("anna")
	p.Ping("anna")
	p.Ping("bruno")
	p.Away("anna")
	if p.InUse("anna") || !p.InUse("bruno") {
		t.Errorf("after anna's page went: anna %t, bruno %t; want only bruno", p.InUse("anna"), p.InUse("bruno"))
	}
	p.Ping("anna")
	if !p.InUse("anna") {
		t.Error("anna is back and does not count")
	}
}

// Who left is forgotten at the next ping of anybody.
func TestPresenceForgetsWhoLeft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var p Presence
		for i := range 1000 {
			p.Ping(fmt.Sprint(i))
		}
		time.Sleep(2 * time.Minute)
		p.Ping("anna")
		if len(p.pinged) != 1 {
			t.Errorf("%d people are kept, want the one who is here", len(p.pinged))
		}
	})
}

func TestPresenceTakesPingsAtOnce(t *testing.T) {
	var p Presence
	var pages sync.WaitGroup
	for i := range 8 {
		pages.Go(func() {
			for range 100 {
				p.Ping(fmt.Sprint(i % 2))
				p.InUse("0")
			}
		})
	}
	pages.Wait()
	if !p.InUse("0") || !p.InUse("1") || p.InUse("2") {
		t.Error("the pings at once were not all kept")
	}
}
