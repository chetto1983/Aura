package docfill

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/decide"
	"github.com/chetto1983/aura/internal/docfields"
)

const (
	maxDates          = 20
	firstYear         = 1990
	lastYear          = 2040
	runesBefore       = 60
	runesAfter        = 20
	linesOfOneDate    = 2
	betweenLines      = " … "
	monthNamesPattern = "gennaio|febbraio|marzo|aprile|maggio|giugno|luglio|agosto|settembre|ottobre|novembre|dicembre"
)

var (
	monthNames = strings.Split(monthNamesPattern, "|")
	// RE2's \s and \b know ASCII alone, and a PDF's text has other spaces: \pZ stands for them.
	datePattern = regexp.MustCompile(`(?i)(?:(\d{4})[-/.](\d{1,2})[-/.](\d{1,2})` +
		`|(\d{1,2})[-/.](\d{1,2})[-/.](\d{4}|\d{2})` +
		`|(\d{1,2})[\s\pZ]+(` + monthNamesPattern + `)[\s\pZ]+(\d{4}))`)
	cuePattern   = regexp.MustCompile(`(?i)(?:^|[^\pL\pN_])(?:data(?: (?:fattura|emissione|documento))?|emess[ao] il)[\s\pZ]*:?[\s\pZ]*$`)
	placePattern = regexp.MustCompile(`^[\s\pZ]*[A-Z][\pL\pN_]+(?: [\pL\pN_]+)?, (?:lì )?$`)
)

// writtenDate is a date as a paper writes it.
type writtenDate struct {
	iso string
	// line is the date's own line with the date in square brackets, shortened on both sides.
	line string
	// cued says that a cue word or a letter's place stands before it.
	cued bool
}

func (d writtenDate) found() Found {
	return Found{Field: docfields.FieldDocumentDate, Date: d.iso, Evidence: d.line}
}

// datesIn is every date written in text[:end], in order. No digit may touch a date, one after end
// included, where the text was cut.
func datesIn(text string, end int) []writtenDate {
	var out []writtenDate
	for from := 0; from < end; {
		m := nextDate(text, from)
		if m == nil || m[1] > end {
			break
		}
		from = m[1]
		iso, ok := isoOfMatch(text, m)
		if !ok {
			continue
		}
		before := text[strings.LastIndexByte(text[:m[0]], '\n')+1 : m[0]]
		after, _, _ := strings.Cut(text[m[1]:end], "\n")
		out = append(out, writtenDate{
			iso:  iso,
			line: strings.TrimSpace(lastRunes(before, runesBefore) + "[" + text[m[0]:m[1]] + "]" + firstRunes(after, runesAfter)),
			cued: cuePattern.MatchString(before) || placePattern.MatchString(before) && strings.TrimSpace(after) == "",
		})
	}
	return out
}

// nextDate is the next match of datePattern in text at or after from, by positions in text, or nil. No
// digit may touch it.
func nextDate(text string, from int) []int {
	for {
		m := datePattern.FindStringSubmatchIndex(text[from:])
		if m == nil {
			return nil
		}
		for i := range m {
			if m[i] >= 0 {
				m[i] += from
			}
		}
		if !digitAt(text, m[0]-1) && !digitAt(text, m[1]) {
			return m
		}
		from = m[0] + 1
	}
}

func digitAt(text string, i int) bool {
	return i >= 0 && i < len(text) && text[i] >= '0' && text[i] <= '9'
}

// isoOfMatch reads a match of datePattern, the day before the month. A day the calendar does not
// have, as 31/02, is no date.
func isoOfMatch(text string, m []int) (string, bool) {
	group := func(i int) string { return text[m[2*i]:m[2*i+1]] }
	var year, month, day int
	switch {
	case m[2] >= 0:
		year, month, day = number(group(1)), number(group(2)), number(group(3))
	case m[8] >= 0:
		day, month, year = number(group(4)), number(group(5)), number(group(6))
	default:
		day, month, year = number(group(7)), slices.Index(monthNames, strings.ToLower(group(8)))+1, number(group(9))
	}
	if year < 100 {
		year += 2000
	}
	date := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if year < firstYear || year > lastYear || date.Day() != day || int(date.Month()) != month {
		return "", false
	}
	return date.Format(time.DateOnly), true
}

// number reads digits datePattern matched, four at most.
func number(digits string) int {
	n, _ := strconv.Atoi(digits)
	return n
}

// cuedDate is the first date that says it is the document's own.
func cuedDate(dates []writtenDate) (writtenDate, bool) {
	i := slices.IndexFunc(dates, func(d writtenDate) bool { return d.cued })
	if i < 0 {
		return writtenDate{}, false
	}
	return dates[i], true
}

// dateOptions offers each date once, in the order written, with its line, or its first two when it is
// written twice.
func dateOptions(dates []writtenDate) []decide.Option {
	var out []decide.Option
	lines := map[string]int{}
	for _, d := range dates {
		lines[d.iso]++
		switch i := slices.IndexFunc(out, func(o decide.Option) bool { return o.Name == d.iso }); {
		case i < 0 && len(out) < maxDates:
			out = append(out, decide.Option{Name: d.iso, Description: d.line})
		case i >= 0 && lines[d.iso] <= linesOfOneDate:
			out[i].Description += betweenLines + d.line
		}
	}
	return out
}

func firstRunes(s string, n int) string {
	runes := []rune(s)
	return string(runes[:min(n, len(runes))])
}

func lastRunes(s string, n int) string {
	runes := []rune(s)
	return string(runes[max(0, len(runes)-n):])
}
