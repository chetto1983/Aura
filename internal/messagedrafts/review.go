package messagedrafts

import (
	"bytes"
	"encoding/json"
)

// reviewArgs are the fields a review shows, from the trusted send's arguments.
type reviewArgs struct {
	Recipient string `json:"recipient"`
	Message   string `json:"message"`
}

// reviewed reads what will be sent: the edited arguments when the review fixed them, else the
// original ones.
func (d Draft) reviewed() (reviewArgs, error) {
	raw := d.EffectiveArgs
	if len(raw) == 0 {
		raw = d.OriginalArgs
	}
	var args reviewArgs
	// Additional fields (such as WhatsApp quote metadata) cannot be approved on a surface that
	// only shows these fields. The decoder records an unknown key and still decodes the rest.
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(&args)
	return args, err
}

// InlineContent contains the fields an operator can review on a text-only card.
type InlineContent struct {
	Recipient, Text string
	Complete        bool
}

// InlineReview marks content complete only when every outbound field can be shown, and never for
// a draft no review can send.
func (d Draft) InlineReview() InlineContent {
	args, err := d.reviewed()
	return InlineContent{
		Recipient: args.Recipient, Text: args.Message,
		Complete: err == nil && d.Target == whatsAppTarget && args.Recipient != "" && args.Message != "",
	}
}
