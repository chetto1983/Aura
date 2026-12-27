//go:build crm_oracle

package oracle

import "strings"

// spellings asks for values written otherwise than they are kept: what does not count, and what does.
func (q *questions) spellings() {
	q.linkAndDomainSpellings()
	q.phoneSpellings()
	q.blanksAndCapitals()

	// finishByHand empties the choice of `rossi`.
	emptied := func(condition m) m {
		return where(m{"name": m{"$eq": "Rossi Srl"}, "custom_fields": m{"pagamento": condition}})
	}
	q.ask("choice-emptied-is-empty", companies, emptied(m{"$is_empty": true}))
	q.none("choice-emptied-is-not-empty", companies, emptied(m{"$is_empty": false}))
	q.ask("choice-emptied-is-not-another", companies, emptied(m{"$not_in": l{"Carta"}}))

	q.ask("search-across-a-line-break", "search", m{"query": "riga uno riga due"})
	q.none("search-words-a-line-break-divides", "search", m{"query": "unoriga"})
	q.none("search-across-two-paragraphs", "search", m{"query": "sconto alfa"})
	q.none("search-a-hard-blank-as-a-blank", "search", m{"query": "prezzo netto"})
	q.ask("search-a-hard-blank", "search", m{"query": "prezzo\u00a0netto"})
}

func hasAny(code, value string) m { return where(custom(code, m{"$has_any": l{value}})) }

func hasNone(code, value string) m { return first(3, custom(code, m{"$has_none": l{value}})) }

func (q *questions) linkAndDomainSpellings() {
	// Made with one final slash, with two and with none (makeCompanies).
	for _, link := range [][2]string{{"one", "https://nord.example"}, {"two", "https://minuscola.example/a"}, {"none", "https://lunga.example/a"}} {
		made := "link-made-with-slashes-" + link[0]
		q.ask(made+"-asked-without", companies, hasAny("sito", link[1]))
		q.ask(made+"-asked-with-one", companies, hasAny("sito", link[1]+"/"))
		q.ask(made+"-asked-with-two", companies, hasAny("sito", link[1]+"//"))
	}
	q.ask("link-has-none-with-a-slash", companies, hasNone("sito", "https://nord.example/"))
	q.ask("link-with-blanks-around", companies, hasAny("sito", " https://nord.example "))
	q.none("link-with-another-path", companies, hasAny("sito", "https://nord.example/a"))

	for _, domain := range [][2]string{
		{"an-email", "mario@damico.example"}, {"a-blank-after", "damico.example "}, {"a-blank-before", " damico.example"},
		{"a-path", "damico.example/a/b/"}, {"a-port", "damico.example:8080"}, {"a-user", "https://mario@damico.example/x"},
		{"a-final-dot", "damico.example."}, {"a-query", "damico.example?a=1"},
	} {
		q.ask("domain-asked-with-"+domain[0], companies, hasAny("domains", domain[1]))
		q.ask("domain-has-none-with-"+domain[0], companies, hasNone("domains", domain[1]))
	}
	q.ask("domain-made-from-an-address", companies, hasAny("domains", "via.example"))

	inside := func(code, domain string) m { return where(custom(code, m{"domain": m{"$in": l{domain}}})) }
	q.ask("email-domain-with-blanks", people, inside("emails", " damico.example "))
	q.none("email-domain-with-www", people, inside("emails", "www.damico.example"))
	q.ask("link-domain-with-www", companies, inside("sito", "www.damico.example"))
	q.refuse("email-domain-as-an-address", people, inside("emails", "ada@damico.example"))
	q.refuse("link-domain-as-an-address", companies, inside("sito", "https://damico.example/"))
}

func (q *questions) phoneSpellings() {
	// A filter reads the zero in brackets, a search takes the digits as they are.
	search := func(text string) m { return m{"query": text} }
	// People made with the first of the three (makePeople).
	for _, phone := range [][4]string{
		{"44", "+44 (0)20 7946 0958", "+44 20 7946 0958", "+44 020 7946 0958"},
		{"49", "+49 (0)30 123456", "+49 30 123456", "+49 030 123456"},
		{"33", "+33 (0)1 23 45 67 89", "+33 1 23 45 67 89", "+33 01 23 45 67 89"},
		{"41", "+41 (0)44 668 18 00", "+41 44 668 18 00", "+41 044 668 18 00"},
	} {
		q.ask("phone-"+phone[0]+"-with-zero", people, hasAny("phone_number", phone[1]))
		q.ask("phone-"+phone[0]+"-without-zero", people, hasAny("phone_number", phone[2]))
		q.ask("phone-"+phone[0]+"-with-bare-zero", people, hasAny("phone_number", phone[3]))
		q.ask("phone-"+phone[0]+"-has-none-with-zero", people, hasNone("phone_number", phone[1]))
		q.none("search-phone-"+phone[0]+"-with-zero", "search", search(phone[1]))
		q.ask("search-phone-"+phone[0]+"-without-zero", "search", search(phone[2]))
	}
	q.ask("phone-39-with-zero", people, hasAny("phone_number", "+39 (0)2 123456"))
	q.ask("phone-39-made-with-zero", people, hasAny("phone_number", "+39 02 87654321"))
	q.none("phone-39-without-zero", people, hasAny("phone_number", "+39 2 123456"))
	q.refuse("phone-34-with-zero", people, hasAny("phone_number", "+34 (0)91 123 45 67"))
	q.ask("phone-with-blanks", people, hasAny("phone_number", " +39 02 123456 "))
	q.ask("phone-with-hard-blanks", people, hasAny("phone_number", "+44\u00a020\u00a07946\u00a00958"))
	q.ask("search-phone-39-with-zero", "search", search("+39 (0)2 123456"))
	q.none("search-phone-39-begun", "search", search("+39 (0)2"))
	q.none("search-phone-with-zero-and-no-prefix", "search", search("(0)20 7946 0958"))
	q.none("search-phone-with-bare-zero-and-no-prefix", "search", search("020 7946 0958"))
	q.none("search-phone-with-two-zeros", "search", search("0039 02 123456"))

	// Digits together are found as any text is, however few. Apart, from seven on.
	q.ask("search-four-digits-together", "search", search("8765"))
	q.none("search-four-digits-apart", "search", search("87-65"))
	q.none("search-five-digits-apart", "search", search("87-654"))
	q.none("search-six-digits-apart", "search", search("87-65-43"))
	q.ask("search-seven-digits-apart", "search", search("87-65-432"))
	q.ask("search-digits-among-words", "search", search("tel. 87 65 43 21 ufficio"))
}

func (q *questions) blanksAndCapitals() {
	q.ask("tag-with-blanks", companies, hasAny("etichette", " Blu chiaro "))
	q.ask("tag-made-with-blanks", companies, hasAny("etichette", "blu chiaro"))
	q.ask("tag-has-none-with-blanks", companies, hasNone("etichette", " blu chiaro "))
	q.refuse("tag-of-blanks", companies, hasAny("etichette", "  "))
	q.ask("email-with-blanks", people, hasAny("emails", " bruna@damico.example "))
	q.ask("email-has-none-with-blanks", people, hasNone("emails", " bruna@damico.example "))
	q.ask("name-eq-with-blanks", companies, where(m{"name": m{"$eq": " Rossi Srl "}}))
	q.ask("name-contains-with-blanks", companies, where(m{"name": m{"$contains": " rossi "}}))
	q.ask("choice-with-blanks", companies, where(custom("zona", m{"$eq": " Nord "})))

	agora, writer := q.d.id("company", "agora"), q.d.user(carla)
	q.ask("relation-to-an-id-in-capitals", people, where(m{"company": m{"$in": l{strings.ToUpper(agora)}}}))
	q.ask("relation-not-to-an-id-in-capitals", people, first(3, m{"company": m{"$not_in": l{strings.ToUpper(agora)}}}))
	q.ask("writer-by-an-id-in-capitals", companies, where(m{"creator": m{"$in": l{strings.ToUpper(writer)}}}))
	q.ask("relation-to-an-id-with-blanks", people, where(m{"company": m{"$in": l{" " + agora + " "}}}))
}
