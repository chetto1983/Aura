//go:build db_integration

package crmserver_test

import (
	"encoding/json"
	"fmt"
	"slices"
)

// Of the files. A file has its row from the moment it is announced and its place in the bucket from the moment
// its bytes come, so that the hourly cleaning finds whatever stops halfway. TestThreeStepsLeaveTheRecordedRow
// says that the row they end with is the recorded one.
func init() {
	const three, names = "scenarios/files-in-three-steps", "scenarios/files-names-in-three-steps"
	// each is one step of the scenarios that upload one file in three steps.
	each := func(step string, more ...string) []string {
		return append(more,
			"scenarios/files-asked-at-another-address"+step, "scenarios/files-finished-by-another-person"+step,
			"scenarios/files-finished-under-another-name"+step, "scenarios/files-in-a-new-note-of-the-cockpit"+step,
			"scenarios/files-of-the-largest-size"+step)
	}
	accepted = append(accepted,
		difference{reason: "R13: the words of a refusal are ours", settle: ourRefusal, files: []string{"scenarios/files-*"}},
		difference{reason: "a file has its row from when it is announced", settle: announcedFirst,
			files: each("#01", three+"#0[147]", three+"#1[0369]", three+"#2[258]", names+"#0[147]", names+"#10",
				"scenarios/files-content-refused#09", "scenarios/files-content-refused#12", "scenarios/files-too-large#01",
				"scenarios/files-upload-links#01", "scenarios/files-uploaded-twice#01")},
		difference{reason: "a file is put in its place at once", settle: receivedInPlace,
			files: each("#02", three+"#0[258]", three+"#1[147]", three+"#2[0369]", names+"#0[258]", names+"#11",
				"scenarios/files-content-refused#10", "scenarios/files-uploaded-twice#02")},
		difference{reason: "a link to upload is good once", settle: statusInstead("204", "409"), files: []string{"scenarios/files-uploaded-twice#0[36]"}},
		difference{reason: "a link to upload is good once", settle: reworded("193", "191"), files: []string{"scenarios/files-uploaded-twice#04"}},
		difference{reason: "a file finished again is the same file", settle: answeredInstead, files: []string{"scenarios/files-uploaded-twice#05"}},
		difference{reason: "a file finished again is the same file", settle: ourAnswer, files: []string{"scenarios/files-uploaded-twice#07"}},
		difference{reason: "a file is put in its place at once", settle: finishedInPlace,
			files: []string{three + "#0[369]", three + "#1[258]", three + "#2[147]", three + "#30", names + "#0[369]", names + "#12",
				"scenarios/files-asked-at-another-address#03", "scenarios/files-in-a-new-note-of-the-cockpit#03", "scenarios/files-of-the-largest-size#03",
				"scenarios/files-uploaded-twice#04"}},
		difference{reason: "a file is put in its place at once", settle: reworded("<step 3 ", "<step 2 "),
			files: []string{"scenarios/files-asked-at-another-address#04", "scenarios/files-in-a-new-note-of-the-cockpit#04"}},
		difference{reason: "what is kept has the CRM's own address, whichever it was asked at", files: []string{"scenarios/files-asked-at-another-address#0[45]"},
			settle: reworded("127.0.0.1:9999/app/", "127.0.0.1:8089/app/", `127.0.0.1:9999/media/<uuid 1>"`, `127.0.0.1:8089/media/<uuid 1>"`)},
		difference{reason: "only who announced a file finishes it", settle: refusedInstead("il caricamento non c'è o è scaduto"),
			files: []string{"scenarios/files-finished-by-another-person#03"}},
		difference{reason: "a name ends as those of the files that can be attached", settle: refusedInstead("non è di un tipo che si può allegare"),
			files: []string{"scenarios/files-finished-under-another-name#03", "scenarios/files-names-of-another-type#*"}},
		difference{reason: "a file that somebody else has not used yet is theirs", settle: refusedInstead("uno dei file collegati non si può usare qui"),
			files: []string{"scenarios/files-of-another-person#02"}},
		difference{reason: "W60: a file its text no longer links is pending again, for a day", settle: releasedInstead,
			files: []string{"scenarios/files-exchanged-in-a-note#0[45]", "scenarios/files-in-a-task#04", "scenarios/files-taken-out-of-a-note#0[46]"}},
		difference{reason: "W60: a file its text no longer links still opens", settle: answeredInstead, files: []string{"scenarios/files-taken-out-of-a-note#0[57]"}},
		difference{reason: "W60: a file its text links again is the record's again", settle: linkedAgain, files: []string{"scenarios/files-taken-out-of-a-note#08"}},
		difference{reason: "W17: an argument the tool does not declare is refused", settle: undeclaredRefused,
			files: []string{"scenarios/files-with-an-argument-nobody-declared#0[12]"}},
		difference{reason: "spec 8: the history of one record is all of it", settle: sinceEver, files: []string{"scenarios/files-in-a-note#12"}},
		difference{reason: "a name is written so that its link shows it as it is", files: []string{"scenarios/files-names#25"},
			settle: reworded(`[D'Amico & figli <b>.pdf]`, `[D'Amico \& figli \<b>.pdf]`)},
		difference{reason: "a name is written so that its link shows it as it is", files: []string{"scenarios/files-names#29"},
			settle: reworded("[a*b_c`d.pdf]", "[a\\*b\\_c\\`d.pdf]")},
		difference{reason: "a file keeps the name it was announced with", files: []string{names + "#0[369]", names + "#12"},
			settle: reworded("senza-nome-e.pdf", "Senza Nome È.PDF", "a-b.pdf", "a b.pdf", "abc.pdf", `a"b;c.pdf`, "file.pdf", "😀.pdf")},
		difference{reason: "W10: a picture's attributes stay in their order, without a style", files: []string{"scenarios/files-pictures-in-html#0[78]"},
			settle: reworded(`<img alt="q" title="t" width="30" style="width: 30px; height: 20px;" height="20" data-id="<uuid 2>" loading="lazy"`,
				`<img data-id="<uuid 2>" title="t" alt="q" width="30" height="20" loading="lazy"`,
				`<img alt="q" data-id="<uuid 3>"`, `<img data-id="<uuid 3>" alt="q"`)},
		difference{reason: "a link has each of its two parameters once", settle: statusInstead("200", "403"), files: []string{"scenarios/files-read-links#12"}},
		difference{reason: "nothing is looked for before the signature is checked", settle: statusInstead("404", "403"), files: []string{"scenarios/files-read-links#14"}},
		difference{reason: "an empty file is a file refused, not a request without a length", settle: statusInstead("411", "422"),
			files: []string{"scenarios/files-content-refused#13"}},
	)
}

// mediaRow is the one row that a step changed, when it is of a file: before and after.
func mediaRow(a *answer, change string) (before, after map[string]any) {
	if len(a.Rows) != 1 {
		return nil, nil
	}
	row, _ := a.Rows[0].(map[string]any)
	if row["table"] != "media" || row["change"] != change {
		return nil, nil
	}
	before, _ = row["before"].(map[string]any)
	after, _ = row["after"].(map[string]any)
	return before, after
}

// announcedFirst is the row of a file that is coming, which the recording does not have yet.
func announcedFirst(want, got *answer) {
	_, after := mediaRow(got, "created")
	properties, _ := after["custom_properties"].(map[string]any)
	_, hasType := after["mime_type"]
	if len(want.Rows) == 0 && !got.IsError && after["collection_name"] == "pending-uploads" && properties["source"] == "signed_put" && !hasType {
		got.Rows = want.Rows
	}
}

// receivedInPlace is the row that says what came, and the bytes where they are to stay. What nobody may attach
// goes nowhere.
func receivedInPlace(want, got *answer) {
	before, after := mediaRow(got, "changed")
	kind, isKnown := before["mime_type"]
	if len(want.Rows) != 0 || len(want.Bucket) != 1 || !isKnown || kind != nil {
		return
	}
	if len(got.Bucket) == 1 {
		theirs, ours := want.Bucket[0].(map[string]any), got.Bucket[0].(map[string]any)
		if ours["change"] != "created" || ours["type"] != after["mime_type"] || ours["type"] != theirs["type"] || fmt.Sprint(ours["size"]) != fmt.Sprint(theirs["size"]) {
			return
		}
	} else if len(got.Bucket) != 0 || after["mime_type"] != "application/octet-stream" {
		return
	}
	got.Rows, want.Bucket, got.Bucket = nil, nil, nil
}

// finishedInPlace is an answer about a file that is already where the recording puts it only now.
func finishedInPlace(want, got *answer) {
	if _, after := mediaRow(want, "created"); after != nil && len(want.Bucket) == 2 && !got.IsError && len(got.Rows)+len(got.Bucket) == 0 {
		want.Rows, want.Bucket = nil, nil
	}
}

// releasedInstead is a file that is pending again where the recording takes it away, from its table and from the
// bucket.
func releasedInstead(want, got *answer) {
	theirs := takeFiles(want, func(row, _ map[string]any) bool { return row["change"] == "deleted" })
	ours := takeFiles(got, func(row, after map[string]any) bool {
		return row["change"] == "changed" && after["collection_name"] == "pending-uploads" && after["model_type"] == "workspace"
	})
	if len(theirs) > 0 && slices.Equal(theirs, ours) && len(want.Bucket) == len(theirs) {
		want.Bucket = nil
	}
}

// linkedAgain is a file that the recording has taken away and ours still has: the record has it back, and its link
// opens.
func linkedAgain(want, got *answer) {
	if len(takeFiles(got, func(_, after map[string]any) bool { return after["collection_name"] == "attachments" })) == 1 {
		reworded(`/media/<uuid 1>"`, `/media/<uuid 1>?expires=<now+1800>&amp;signature=<signature>"`)(&answer{Value: want.Value}, nil)
	}
}

// takeFiles takes out of a step's changes the rows of the files that are such, and answers their ids.
func takeFiles(a *answer, isSuch func(row, after map[string]any) bool) (ids []string) {
	a.Rows = slices.DeleteFunc(a.Rows, func(one any) bool {
		row := one.(map[string]any)
		after, _ := row["after"].(map[string]any)
		if row["table"] != "media" || !isSuch(row, after) {
			return false
		}
		ids = append(ids, fmt.Sprint(row["id"]))
		return true
	})
	return ids
}

// sinceEver takes ours, which says that a history has no first day, for the recording's seven.
func sinceEver(want, got *answer) {
	gotten := answers(got)
	for i, wanted := range answers(want) {
		if days, isSaid := gotten[i]["days"]; isSaid && days == nil {
			wanted["days"] = nil
		}
	}
}

// statusInstead is the answer of a signed link with another status.
func statusInstead(theirs, ours string) func(want, got *answer) {
	isStatus := func(a *answer, status string) bool {
		object, _ := a.Value.(map[string]any)
		number, _ := object["status"].(json.Number)
		return number.String() == status
	}
	return func(want, got *answer) {
		if isStatus(want, theirs) && isStatus(got, ours) {
			*want = *got
		}
	}
}
