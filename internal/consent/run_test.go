package consent

import (
	"context"
	"testing"
)

func TestTheConsentRidesTheContext(t *testing.T) {
	t.Parallel()
	if _, ok := FromContext(context.Background()); ok {
		t.Fatal("a context outside a run carries a consent")
	}
	c, ok := FromContext(WithContext(context.Background(), Consent{TaskID: "t"}))
	if !ok || c.TaskID != "t" {
		t.Fatalf("FromContext = %+v, %v; want the run's consent", c, ok)
	}
}
