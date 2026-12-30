package arcadedb

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A file that cannot be read has no text and an all-zero vector, so it scores under every dense
// floor. It is found by the words of its name alone.

const (
	// unreadableNamed is how many of them one search answers, and unreadableFetch how many the
	// full-text index is asked for: it matches the extension too, which is not a word of the name.
	unreadableNamed = 3
	unreadableFetch = 50
)

// UnreadableByName is the files that cannot be read whose name, its extension apart, shares a word
// with the query, best match first. They carry no score: they were not ranked against the others.
func (d *DocumentIndex) UnreadableByName(ctx context.Context, filter CandidateFilter, query string) ([]DocumentCard, error) {
	filter, err := d.normalizeCandidateFilter(filter)
	if err != nil {
		return nil, err
	}
	if query, err = d.validQuery(query); err != nil {
		return nil, err
	}
	asked := wordsAsked(query)
	if len(asked) == 0 {
		return nil, nil
	}
	where, params, _ := candidateWhere(filter)
	params["query"] = escapeLucene(strings.Join(asked, " "))
	client, err := d.tenantClient(ctx, filter.IdentityID)
	if err != nil {
		return nil, err
	}
	rows, err := client.Query(ctx, "SELECT "+documentCardFields+", $score AS card_score FROM "+IndexedDocumentType+
		" WHERE SEARCH_INDEX('"+IndexedDocumentType+"[file_name_words]', :query) = true"+
		" AND ifnull(unreadable, '') <> '' AND "+where+
		" ORDER BY card_score DESC, search_document_id ASC LIMIT "+strconv.Itoa(unreadableFetch), params)
	if err != nil {
		if missingIndexedDocumentType(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("arcadedb: unreadable documents by name: %w", err)
	}
	var named []DocumentCard
	for index, row := range rows {
		card, err := decodeDocumentCard(row)
		if err != nil {
			return nil, fmt.Errorf("arcadedb: unreadable document %d: %w", index, err)
		}
		stem := wordsOfName(strings.TrimSuffix(card.FileName, path.Ext(card.FileName)))
		if !slices.ContainsFunc(stem, func(word string) bool { return slices.Contains(asked, word) }) {
			continue
		}
		card.Score = 0
		if named = append(named, card); len(named) == unreadableNamed {
			break
		}
	}
	return named, nil
}

// wordsOfName splits as the name is indexed (services/ingest/file_names.py name_words): on every
// run that is neither letter nor digit.
func wordsOfName(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
}

// wordsAsked is what the question can name a file by. A year, a month or a day says which file only beside
// nothing else, as "quanto nel 2026" names no "Contratto 2026.pdf"; a longer number is an invoice's or an
// order's.
func wordsAsked(query string) []string {
	asked := slices.DeleteFunc(wordsOfName(query), func(word string) bool {
		_, stop := documentStopwords[word]
		return stop
	})
	if words := slices.DeleteFunc(slices.Clone(asked), partOfADate); len(words) > 0 {
		return words
	}
	return asked
}

func partOfADate(word string) bool {
	if strings.ContainsFunc(word, func(r rune) bool { return !unicode.IsNumber(r) }) {
		return false
	}
	year := len(word) == 4 && (strings.HasPrefix(word, "19") || strings.HasPrefix(word, "20"))
	return year || utf8.RuneCountInString(word) <= 2
}
