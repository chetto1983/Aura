package messagedrafts

import (
	"encoding/json"
	"testing"
)

// The review shows what will be sent: the operator's edit when there is one.
func TestReviewReadsTheEditedArgumentsFirst(t *testing.T) {
	t.Parallel()
	whatsapp := Draft{
		Target:        whatsAppTarget,
		OriginalArgs:  json.RawMessage(`{"recipient":"10000000000","message":"Original"}`),
		EffectiveArgs: json.RawMessage(`{"recipient":"10000000000","message":"Edited"}`),
	}
	if got := whatsapp.InlineReview(); got.Recipient != "10000000000" || got.Text != "Edited" || !got.Complete {
		t.Fatalf("whatsapp review = %+v", got)
	}
	whatsapp.EffectiveArgs = nil
	if got := whatsapp.InlineReview(); got.Text != "Original" {
		t.Fatalf("unedited review text = %q", got.Text)
	}
}

// A draft carrying a key the review cannot show is never offered for an inline send: the operator
// would approve fields they were not shown. A blank recipient or message is not complete either.
func TestWhatsAppDraftTheCardCannotShowIsNotComplete(t *testing.T) {
	t.Parallel()
	for _, args := range []string{
		`{"recipient":"1","message":"m","quoted_message_id":"q"}`,
		`{"recipient":"","message":"m"}`,
		`{"recipient":"1","message":""}`,
		`{`,
	} {
		if (Draft{Target: whatsAppTarget, OriginalArgs: json.RawMessage(args)}).InlineReview().Complete {
			t.Errorf("%s is complete", args)
		}
	}
}
