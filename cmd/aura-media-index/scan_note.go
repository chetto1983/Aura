package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const (
	// A page that gives no answer is asked again at the ingest's next passes, no sooner than
	// scanTryGap after the last time, and the scan is left alone after scanTries of them: they span
	// more than an hour, so a provider that fails for that long costs a good scan nothing.
	scanTries  = 4
	scanTryGap = 25 * time.Minute
	// A scan left alone is asked again after a day, then after twice as long each time.
	scanFirstWait = 24 * time.Hour
	scanLastWait  = 30 * 24 * time.Hour
)

// scanNote is what earlier passes learnt of one scan, so that no page is paid for twice and none for
// ever. services/ingest/scans.py names the file after the scan's content, reads retry_at and done,
// and removes it.
type scanNote struct {
	// Pages is what each page read so far says, "" for one with nothing on it.
	Pages map[int]string `json:"pages,omitempty"`
	// Unfinished are the pages the model answered twice without finishing, or refused.
	Unfinished []int `json:"unfinished,omitempty"`
	// Failed are the pages that gave no answer: asked last, so they do not keep the others waiting.
	Failed  []int     `json:"failed,omitempty"`
	Tries   int       `json:"tries,omitempty"`
	LastTry time.Time `json:"last_try,omitzero"`
	// Waits counts the times the scan was left alone, and RetryAt ends the last, in Unix seconds.
	Waits   int   `json:"waits,omitempty"`
	RetryAt int64 `json:"retry_at,omitempty"`
	// Done says the scan's text was handed over whole.
	Done bool `json:"done,omitempty"`

	path string
}

// loadScanNote reads the note at path, a new one when there is none or it is no note. An empty path
// is a scan nothing is remembered of.
func loadScanNote(path string) (*scanNote, error) {
	note := &scanNote{path: path}
	if path != "" {
		// #nosec G304 -- the caller names its own state file.
		raw, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("read the scan's note: %w", err)
		}
		if err == nil && json.Unmarshal(raw, note) != nil {
			note = &scanNote{path: path}
		}
	}
	if note.Pages == nil {
		note.Pages = map[int]string{}
	}
	return note, nil
}

// save replaces the note in one step: a run stopped in the middle leaves the note before it.
func (n *scanNote) save() error {
	if n.path == "" {
		return nil
	}
	raw, err := json.Marshal(n)
	if err != nil {
		return fmt.Errorf("write the scan's note: %w", err)
	}
	dir := filepath.Dir(n.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("write the scan's note: %w", err)
	}
	draft, err := os.CreateTemp(dir, filepath.Base(n.path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("write the scan's note: %w", err)
	}
	_, err = draft.Write(raw)
	if err = errors.Join(err, draft.Close()); err == nil {
		err = os.Rename(draft.Name(), n.path)
	}
	if err != nil {
		return fmt.Errorf("write the scan's note: %w", errors.Join(err, os.Remove(draft.Name())))
	}
	return nil
}

// triedJustNow says the last try is too recent for another. A clock set back does not hold it.
func (n *scanNote) triedJustNow(now time.Time) bool {
	since := now.Sub(n.LastTry)
	return n.Tries > 0 && since >= 0 && since < scanTryGap
}

// resting says the scan was left alone and its wait is not over.
func (n *scanNote) resting(now time.Time) bool {
	return !n.Done && now.Unix() < n.RetryAt
}

// waiting is the pages of a scan of count pages still to be asked, those that failed before last.
func (n *scanNote) waiting(count int) []int {
	var fresh, failed []int
	for page := 1; page <= count; page++ {
		if _, read := n.Pages[page]; read || slices.Contains(n.Unfinished, page) {
			continue
		}
		if slices.Contains(n.Failed, page) {
			failed = append(failed, page)
		} else {
			fresh = append(fresh, page)
		}
	}
	return append(fresh, failed...)
}

func (n *scanNote) fail(page int) {
	if !slices.Contains(n.Failed, page) {
		n.Failed = append(n.Failed, page)
	}
}

// leaveAlone sets when the scan is next asked, and begins again from the pages it has: the next
// round asks for the others anew.
func (n *scanNote) leaveAlone(now time.Time) {
	wait := scanLastWait
	if n.Waits < 5 {
		wait = min(scanFirstWait<<n.Waits, scanLastWait)
	}
	n.Waits++
	n.RetryAt = now.Add(wait).Unix()
	n.Failed, n.Unfinished, n.Tries, n.LastTry = nil, nil, 0, time.Time{}
}
