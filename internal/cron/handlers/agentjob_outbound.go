package handlers

import "slices"

// outboundRefusedLine closes the outcome of a job whose send to recipient was refused against its
// consent: without it, the model's own last words ("done, sent") were the whole report.
func outboundRefusedLine(recipient string) string {
	return "A message to `" + recipient + "` was not sent: it is not among this task's approved recipients."
}

// refusedRecipientLines is one outboundRefusedLine for each recipient a run's refused sends named,
// in the order the run first reached for them.
func refusedRecipientLines(refused []refusedCall) []string {
	var recipients []string
	for _, c := range refused {
		for _, r := range c.recipients {
			if !slices.Contains(recipients, r) {
				recipients = append(recipients, r)
			}
		}
	}
	lines := make([]string, len(recipients))
	for i, r := range recipients {
		lines[i] = outboundRefusedLine(r)
	}
	return lines
}
