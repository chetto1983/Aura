// Package proposals keeps what Aura would start from today for a person, shown on their empty chat
// (docs/superpowers/specs/2026-12-27-proposals-design.md).
package proposals

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/utf8cut"
)

// maxItems is the most proposals a look leaves.
const maxItems = 3

// The longest each text may be, in characters.
const (
	titleRunes   = 80
	reasonRunes  = 200
	buttonRunes  = 30
	messageRunes = 200
)

// icons are the ones the page draws; any other is drawn as defaultIcon.
var icons = []string{"mail", "calendar", "task", "chat", "document"}

const defaultIcon = "chat"

// Item is one thing Aura offers to start. Message is what the person's tap sends her, and Until the
// instant after which the offer makes no sense.
type Item struct {
	ID      string     `json:"id"`
	Icon    string     `json:"icon"`
	Title   string     `json:"title"`
	Reason  string     `json:"reason"`
	Button  string     `json:"button"`
	Message string     `json:"message"`
	Until   *time.Time `json:"until,omitempty"`
}

func (i Item) current(now time.Time) bool { return i.Until == nil || i.Until.After(now) }

// Page is a person's row: the proposals, the titles last started or set aside (the newest last), and
// when the last look that kept its proposals ended and the page was last opened, zero for never.
type Page struct {
	Items    []Item
	Gone     []string
	LookedAt time.Time
	SeenAt   time.Time
}

// awayAfter is how long after the last opening the looks stop.
const awayAfter = 7 * 24 * time.Hour

// LookDue reports whether a look at now is worth its cost for a person in loc: they opened the page in
// the last seven days, and either after the last look, or the last look was not made today. So the
// morning is always fresh, and midday and evening are for who has looked.
func (p Page) LookDue(now time.Time, loc *time.Location) bool {
	if p.SeenAt.IsZero() || now.Sub(p.SeenAt) > awayAfter {
		return false
	}
	return p.SeenAt.After(p.LookedAt) || p.LookedAt.In(loc).Format(time.DateOnly) < now.In(loc).Format(time.DateOnly)
}

// itemID names a proposal by its title, so a page that still shows one can set it aside after a look
// has offered it again.
func itemID(title string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(title)))
	return hex.EncodeToString(sum[:8])
}

// Parse reads the first JSON list of objects in a look's answer: at most three whole entries that
// still make sense at now, up to where a cut-off list breaks. With none, an empty list is an answer; a
// list with no usable entry is not.
func Parse(answer string, now time.Time) ([]Item, error) {
	empty := false
	for at, c := range answer {
		if c != '[' {
			continue
		}
		inside := strings.TrimLeft(answer[at+1:], " \t\r\n")
		if strings.HasPrefix(inside, "{") {
			return parseList(answer[at:], now)
		}
		empty = empty || strings.HasPrefix(inside, "]")
	}
	if empty {
		return []Item{}, nil
	}
	return nil, errors.New("the answer holds no list of proposals")
}

func parseList(text string, now time.Time) ([]Item, error) {
	decoder := json.NewDecoder(strings.NewReader(text))
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	var items []Item
	for len(items) < maxItems && decoder.More() {
		var raw json.RawMessage
		if decoder.Decode(&raw) != nil {
			break
		}
		item, whole := parseItem(raw, now)
		if whole && !slices.ContainsFunc(items, func(i Item) bool { return i.ID == item.ID }) {
			items = append(items, item)
		}
	}
	if len(items) == 0 {
		return nil, errors.New("the answer's list holds no usable proposal")
	}
	return items, nil
}

func parseItem(raw json.RawMessage, now time.Time) (Item, bool) {
	var entry struct {
		Icon, Title, Reason, Button, Message, Until string
	}
	if err := json.Unmarshal(raw, &entry); err != nil {
		return Item{}, false
	}
	item := Item{
		Icon:    entry.Icon,
		Title:   label(entry.Title, titleRunes),
		Reason:  label(entry.Reason, reasonRunes),
		Button:  label(entry.Button, buttonRunes),
		Message: label(entry.Message, messageRunes),
	}
	if item.Title == "" || item.Reason == "" || item.Button == "" || item.Message == "" {
		return Item{}, false
	}
	if !slices.Contains(icons, item.Icon) {
		item.Icon = defaultIcon
	}
	if entry.Until != "" {
		until, err := time.Parse(time.RFC3339, entry.Until)
		if err != nil {
			return Item{}, false
		}
		until = until.UTC()
		item.Until = &until
	}
	item.ID = itemID(item.Title)
	return item, item.current(now)
}

func label(text string, runes int) string {
	return utf8cut.EllipsizeRunes(utf8cut.OneLine(text), runes)
}
