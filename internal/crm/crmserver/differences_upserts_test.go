//go:build db_integration

package crmserver_test

// Of the rows of an import. TestOldDuplicatesAsk has the question about two records of one value, which here
// cannot come to be.
func init() {
	accepted = append(accepted,
		difference{reason: "R13: the words of a refusal are ours", settle: ourRefusal, files: []string{"scenarios/upsert-*"}},
		difference{reason: "W17: an owner is not read from a row, and is refused, not ignored", settle: undeclaredRefused,
			files: []string{"scenarios/upsert-an-owner#0[12]", "scenarios/upsert-keeps-what-the-file-lacks#02"}},
		difference{reason: "W20: an email in other letters is the same", files: []string{"scenarios/upsert-a-value-of-two-records#02"},
			settle: refusedInstead("Email: Doppia@importata.example è già di Doppia Uno.")},
		difference{reason: "W20: there is one record of the value", files: []string{"scenarios/upsert-a-value-of-two-records#0[34]"},
			settle: foundInstead},
		difference{reason: "W20: an email in other letters is the same", files: []string{"scenarios/upsert-clashes-with-another-record#03"},
			settle: refusedInstead("Email: Bruna@damico.example è già di Bruna Prova.")},
		difference{reason: "W11: a list that a merge made longer than its limit may be saved again", settle: savedNothingInstead,
			files: []string{"scenarios/upsert-merges-past-the-limit#02"}},
		difference{reason: "W70: a phone field holds up to five numbers", settle: savedNothingInstead,
			files: []string{"scenarios/upsert-merges-past-the-limit#05"}},
		difference{reason: "W12: the value a row is matched on is always kept", files: []string{"scenarios/upsert-without-the-matched-field-in-the-body#05"},
			settle: swapped(
				`["altra@importata.example"]`, `["altra@importata.example","chiave@importata.example"]`,
				`"altra@importata.example"`, `"altra@importata.example, chiave@importata.example"`,
				`[{"id":"altra@importata.example","label":"altra@importata.example"}]`,
				`[{"id":"altra@importata.example","label":"altra@importata.example"},{"id":"chiave@importata.example","label":"chiave@importata.example"}]`)},
		difference{reason: "W12: the same row finds its record again", files: []string{"scenarios/upsert-without-the-matched-field-in-the-body#06"},
			settle: savedNothingInstead},
	)
}
