package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"

	"github.com/chetto1983/aura/internal/assets"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/llm/openai_compat"
	"github.com/chetto1983/aura/internal/multimodal"
)

var (
	// errLeftAlone comes with what was read: some pages gave no answer, and the scan's note says
	// when to ask for them again.
	errLeftAlone    = errors.New("some pages of the scan could not be read, and are left alone for now")
	errTooSoon      = errors.New("the scan was tried a short while ago and is left for a later pass")
	errPagesMissing = errors.New("not every page of the scan was read")
)

// scanFailuresInARow ends a pass: two pages with no answer one after the other are the service's
// doing more often than theirs, and each can take the whole request timeout.
const scanFailuresInARow = 2

// describeScannedPDF reads a scan page by page. What a page says is kept in the scan's note as soon
// as it is known, so a pass that fails, or is stopped, pays for no page the next one asks for again.
func (r mediaRuntime) describeScannedPDF(ctx context.Context, path string) (string, error) {
	note, err := loadScanNote(r.notePath)
	if err != nil {
		return "", err
	}
	if note.triedJustNow(r.now()) {
		return "", errTooSoon
	}
	// Before anything is paid for: with a note that cannot be written, every pass would pay again.
	if err := note.save(); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp("", "aura-scanned-pdf-")
	if err != nil {
		return "", fmt.Errorf("create scanned PDF workspace: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	pages, err := r.renderPDF(ctx, path, tmp)
	if err != nil {
		return "", err
	}
	if len(pages) == 0 {
		return "", fmt.Errorf("scanned PDF rendered no pages")
	}
	if len(pages) > maxScannedPDFPages {
		return "", fmt.Errorf("scanned PDF renderer returned %d pages, limit %d",
			len(pages), maxScannedPDFPages)
	}
	// Renamed, restored or loaded again, the file has no memo and is read while its scan rests.
	if note.resting(r.now()) {
		text, _ := scanText(note, len(pages))
		return text, errLeftAlone
	}
	failure, err := r.askWaitingPages(ctx, note, pages)
	if err != nil {
		return "", err
	}
	return r.settleScan(note, len(pages), failure)
}

// askWaitingPages asks for the pages the note does not have. failure is the last page that gave no
// answer; err is what stops the pass without counting it as a try.
func (r mediaRuntime) askWaitingPages(ctx context.Context, note *scanNote, pages []string) (failure, err error) {
	reader := r.vision.ForPages()
	inARow := 0
	for _, page := range note.waiting(len(pages)) {
		// #nosec G304 -- the page is produced inside the private renderer workspace.
		raw, err := os.ReadFile(pages[page-1])
		if err != nil {
			return nil, fmt.Errorf("read scanned PDF page %d: %w", page, err)
		}
		text, err := readPage(ctx, reader, raw)
		switch {
		case err == nil:
			note.Pages[page] = text
			inARow = 0
		case errors.Is(err, multimodal.ErrUnfinished), errors.Is(err, llm.ErrImageRefused):
			note.Unfinished = append(note.Unfinished, page)
			inARow = 0
		case errors.Is(err, multimodal.ErrNoVisionRoute), notAnswering(err), ctx.Err() != nil:
			return nil, fmt.Errorf("describe scanned PDF page %d: %w", page, err)
		case statusOf(err) == http.StatusForbidden && len(note.Pages) == 0:
			// The key may be refused everything, or this page alone: the next pass begins with another.
			note.fail(page)
			return nil, errors.Join(fmt.Errorf("describe scanned PDF page %d: %w", page, err), note.save())
		default:
			failure = fmt.Errorf("describe scanned PDF page %d: %w", page, err)
			note.fail(page)
			inARow++
		}
		if err := note.save(); err != nil {
			return nil, err
		}
		if inARow == scanFailuresInARow {
			break
		}
	}
	return failure, nil
}

// readPage asks for one page, and once more when nothing is said of it: a glitch reads as a blank
// page, and taken for one it would be missing from the text for good.
func readPage(ctx context.Context, reader assets.ImageDescriber, raw []byte) (string, error) {
	text, _, err := assets.DescribeImageForRetrieval(ctx, reader, raw, "image/png")
	if errors.Is(err, multimodal.ErrUnfinished) || (err == nil && strings.TrimSpace(text) == "") {
		text, _, err = assets.DescribeImageForRetrieval(ctx, reader, raw, "image/png")
	}
	return text, err
}

// notAnswering says the service was not reached, or does not serve this installation now: no key, no
// credit, too many requests. It says nothing of the page and costs nothing, so it is no try. A 403 is
// not among them: OpenRouter answers it to a flagged input too.
func notAnswering(err error) bool {
	if dial, ok := errors.AsType[*net.OpError](err); ok && dial.Op == "dial" {
		return true
	}
	switch statusOf(err) {
	case http.StatusUnauthorized, http.StatusPaymentRequired,
		http.StatusTooManyRequests, http.StatusServiceUnavailable, 529: // 529: Anthropic is overloaded
		return true
	}
	return false
}

// statusOf is the HTTP status a call failed with, 0 for none.
func statusOf(err error) int {
	if answer, ok := errors.AsType[*multimodal.StatusError](err); ok {
		return answer.StatusCode
	}
	if answer, ok := errors.AsType[*openai_compat.HTTPError](err); ok {
		return answer.StatusCode
	}
	return 0
}

// settleScan hands the scan's text over once every page is settled, or once the passes that failed
// are enough. With no note nothing counts them, and a scan with a page missing always fails.
func (r mediaRuntime) settleScan(note *scanNote, count int, failure error) (string, error) {
	missing := len(note.waiting(count)) > 0
	if missing {
		note.Tries++
		note.LastTry = r.now()
		if note.path == "" || note.Tries < scanTries {
			return "", errors.Join(errPagesMissing, failure, note.save())
		}
	}
	text, read := scanText(note, count)
	if !missing && (read || len(note.Unfinished) == 0) {
		note.Done = true
		return text, note.save()
	}
	if note.path == "" {
		return "", fmt.Errorf("describe scanned PDF: %w", multimodal.ErrUnfinished)
	}
	note.leaveAlone(r.now())
	if err := note.save(); err != nil {
		return "", err
	}
	return text, errLeftAlone
}

// scanText is what the pages say, each under its own number. A page with nothing on it adds nothing,
// and one that was not read is named: the text must not pass for the whole scan. read is false when
// no page says anything, and there is then no text.
func scanText(note *scanNote, count int) (text string, read bool) {
	sections := make([]string, 0, count)
	for page := 1; page <= count; page++ {
		said, known := note.Pages[page]
		switch {
		case !known:
			sections = append(sections, fmt.Sprintf("PDF page %d: could not be read", page))
		case strings.TrimSpace(said) != "":
			read = true
			sections = append(sections, fmt.Sprintf("PDF page %d:\n%s", page, said))
		}
	}
	if !read {
		return "", false
	}
	return strings.Join(sections, "\n\n"), true
}
