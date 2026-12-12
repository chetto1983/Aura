package arcadedb

import (
	"context"
	"fmt"
	"strings"
)

// TermFacet counts the matches per value of one property. Missing is the matches with no value.
type TermFacet struct {
	Counts  map[string]int
	Missing int
}

// TermFacets is the facets member of an answer. Incomplete, when not empty, says why the counts
// must not be used.
type TermFacets struct {
	ByProperty map[string]TermFacet
	Incomplete string
}

// facetMember is one member of the answer's facets: a property's facet, or meta, which holds
// Exact alone. The two counts are pointers so that one the server left out is not read as zero.
type facetMember struct {
	Exact      bool   `json:"exact"`
	Source     string `json:"source"`
	Reason     string `json:"reason"`
	OtherCount *int   `json:"otherCount"`
	Missing    *int   `json:"missing"`
	Buckets    []struct {
		Value any `json:"value"`
		Count int `json:"count"`
	} `json:"buckets"`
}

// QueryTermFacets runs a SELECT whose FACETS clause asks TERMS of the named properties.
func (c *Client) QueryTermFacets(ctx context.Context, statement string, params map[string]any,
	properties ...string) ([]map[string]any, TermFacets, error) {
	if strings.TrimSpace(statement) == "" {
		return nil, TermFacets{}, ErrEmptyStatement
	}
	var decoded struct {
		Result []map[string]any       `json:"result"`
		Facets map[string]facetMember `json:"facets"`
	}
	if err := c.executeJSON(ctx, c.queryURL, "", statementPayload("sql", statement, params), &decoded); err != nil {
		return nil, TermFacets{}, err
	}
	return decoded.Result, termFacets(decoded.Facets, properties), nil
}

// termFacets keeps the counts only when they are the whole truth. A facet with source "scan" is:
// the server counted the records instead of reading the index.
func termFacets(members map[string]facetMember, properties []string) TermFacets {
	if !members["meta"].Exact {
		return TermFacets{Incomplete: "the counts are not exact"}
	}
	facets := TermFacets{ByProperty: make(map[string]TermFacet, len(properties))}
	for _, property := range properties {
		facet, reason := members[property].termFacet()
		if reason != "" {
			return TermFacets{Incomplete: property + ": " + reason}
		}
		facets.ByProperty[property] = facet
	}
	return facets
}

// termFacet is the member's counts, or why they are not complete.
func (m facetMember) termFacet() (TermFacet, string) {
	switch {
	case m.Source == "unavailable":
		return TermFacet{}, "unavailable, " + m.Reason
	case m.Missing == nil || m.OtherCount == nil || m.Buckets == nil:
		return TermFacet{}, "no counts in the answer"
	case *m.OtherCount != 0:
		return TermFacet{}, fmt.Sprintf("values left out, counted %d times", *m.OtherCount)
	}
	facet := TermFacet{Counts: make(map[string]int, len(m.Buckets)), Missing: *m.Missing}
	for _, bucket := range m.Buckets {
		value, _ := bucket.Value.(string)
		if value == "" {
			return TermFacet{}, "a count of no value"
		}
		if _, repeated := facet.Counts[value]; repeated {
			return TermFacet{}, "a value counted twice"
		}
		facet.Counts[value] = bucket.Count
	}
	return facet, ""
}
