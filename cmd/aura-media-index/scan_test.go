package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/multimodal"
	"github.com/chetto1983/aura/internal/testenv"
)

// pageAnswer is what the model says of one page. An empty finish is a page read whole.
type pageAnswer struct {
	status int
	text   string
	finish string
	hangs  bool
}

func says(text string) pageAnswer { return pageAnswer{text: text} }

var (
	refused    = pageAnswer{status: http.StatusBadRequest}
	unfinished = pageAnswer{finish: "content_filter"}
	hangs      = pageAnswer{hangs: true}
)

// scanDesk reads one scan over several passes, as the ingest does, and counts what it asks.
type scanDesk struct {
	t       *testing.T
	runtime mediaRuntime
	clock   time.Time
	// answer is what the model says of a page; asked is the pages of the last pass, in order.
	answer func(page int) pageAnswer
	asked  []int
}

var pageOfImage = regexp.MustCompile(`base64,([A-Za-z0-9+/=]+)`)

// RoundTrip is the model: the picture of page 2 is the text "2".
func (d *scanDesk) RoundTrip(r *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	image, err := base64.StdEncoding.DecodeString(string(pageOfImage.FindSubmatch(body)[1]))
	if err != nil {
		return nil, err
	}
	page, err := strconv.Atoi(string(image))
	if err != nil {
		return nil, err
	}
	d.asked = append(d.asked, page)
	answer := d.answer(page)
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	if answer.hangs {
		return nil, context.DeadlineExceeded
	}
	said := fmt.Sprintf(`{"choices":[{"message":{"content":%q},"finish_reason":%q}]}`, answer.text, answer.finish)
	return &http.Response{StatusCode: cmp.Or(answer.status, http.StatusOK), Body: io.NopCloser(strings.NewReader(said))}, nil
}

func newScanDesk(t *testing.T, pages int) *scanDesk {
	t.Helper()
	desk := &scanDesk{t: t, clock: time.Date(2026, 12, 30, 22, 0, 0, 0, time.UTC)}
	cfg := &config.Config{LLM: llm.Config{Provider: "ollama", Model: "m", BaseURL: "http://model"}}
	desk.runtime = newMediaRuntime(cfg, storedServicesKey("k"), &http.Client{Transport: desk}, true, nil)
	desk.runtime.notePath = filepath.Join(t.TempDir(), "scans", "ab12.json")
	desk.runtime.now = func() time.Time { return desk.clock }
	desk.runtime.renderPDF = func(_ context.Context, _, outDir string) ([]string, error) {
		names := make([]string, pages)
		for i := range names {
			names[i] = filepath.Join(outDir, fmt.Sprintf("page-%d.png", i+1))
			if err := os.WriteFile(names[i], []byte(strconv.Itoa(i+1)), 0o600); err != nil {
				return nil, err
			}
		}
		return names, nil
	}
	return desk
}

// waitADay has the scan's first wait end with the next pass.
func (d *scanDesk) waitADay() { d.clock = d.clock.Add(scanFirstWait - 30*time.Minute) }

// pass is one ingest pass, the next full one after the last.
func (d *scanDesk) pass() (string, error) {
	d.clock = d.clock.Add(30 * time.Minute)
	d.asked = nil
	return d.runtime.describeScannedPDF(d.t.Context(), "scan.pdf")
}

func (d *scanDesk) expect(when string, err error, asked ...int) {
	d.t.Helper()
	if err == nil {
		d.t.Fatalf("%s: the scan was handed over", when)
	}
	if !slices.Equal(d.asked, asked) {
		d.t.Fatalf("%s: asked for the pages %v, want %v", when, d.asked, asked)
	}
}

// failing answers every page with its own number, and the given ones with something else.
func failing(answer pageAnswer, pages ...int) func(int) pageAnswer {
	return func(page int) pageAnswer {
		if slices.Contains(pages, page) {
			return answer
		}
		return says(fmt.Sprintf("testo %d", page))
	}
}

// A page the model says nothing of, without finishing, is asked for once more and then named: the
// scan gets its record at the first pass.
func TestAPageTheModelDoesNotFinishIsNamedAndTheScanIsRead(t *testing.T) {
	desk := newScanDesk(t, 3)
	desk.answer = failing(unfinished, 2)
	text, err := desk.pass()
	if want := "PDF page 1:\ntesto 1\n\nPDF page 2: could not be read\n\nPDF page 3:\ntesto 3"; err != nil || text != want {
		t.Fatalf("text %q, %v", text, err)
	}
	if !slices.Equal(desk.asked, []int{1, 2, 2, 3}) {
		t.Fatalf("asked for %v", desk.asked)
	}
}

// OpenRouter answers a call that failed on the way with status 200 and finish_reason "error": the provider's
// fault, so the pages are asked for again and the scan is not kept without them.
func TestAProviderThatFailsInsideItsAnswerLosesNoPage(t *testing.T) {
	for name, broken := range map[string]pageAnswer{
		"nothing said": {finish: "error"}, "cut": {text: "a met", finish: "error"}, "a reason of its own": {finish: "overloaded"},
	} {
		desk := newScanDesk(t, 5)
		desk.answer = failing(broken, 3, 4, 5)
		_, err := desk.pass()
		desk.expect(name+", first pass", err, 1, 2, 3, 4)
		desk.answer = failing(broken)
		text, err := desk.pass()
		want := "PDF page 1:\ntesto 1\n\nPDF page 2:\ntesto 2\n\nPDF page 3:\ntesto 3\n\nPDF page 4:\ntesto 4\n\nPDF page 5:\ntesto 5"
		if err != nil || text != want || !slices.Equal(desk.asked, []int{5, 3, 4}) {
			t.Errorf("%s: text %q after %v, %v", name, text, desk.asked, err)
		}
	}
}

// An empty answer can be a glitch, and one whose second asking says something is no blank page.
func TestAPageThatSaysNothingIsAskedOnceMore(t *testing.T) {
	for name, first := range map[string]pageAnswer{"finished": {finish: "stop"}, "not finished": unfinished} {
		desk := newScanDesk(t, 1)
		desk.answer = func(int) pageAnswer {
			if len(desk.asked) == 1 {
				return first
			}
			return says("uno")
		}
		if text, err := desk.pass(); err != nil || text != "PDF page 1:\nuno" {
			t.Errorf("%s: text %q, %v", name, text, err)
		}
	}
}

// The page that fails is the only one asked for again, and after a few passes the scan is handed
// over without it, to be asked for again in a day.
func TestAPageThatAlwaysFailsIsAskedAFewTimesAndTheOthersOnce(t *testing.T) {
	for name, answer := range map[string]pageAnswer{"refused": refused, "too slow": hangs} {
		desk := newScanDesk(t, 4)
		desk.answer = failing(answer, 2)
		_, err := desk.pass()
		desk.expect(name+", first pass", err, 1, 2, 3, 4)
		for range scanTries - 2 {
			_, err = desk.pass()
			desk.expect(name+", later pass", err, 2)
		}
		text, err := desk.pass()
		want := "PDF page 1:\ntesto 1\n\nPDF page 2: could not be read\n\nPDF page 3:\ntesto 3\n\nPDF page 4:\ntesto 4"
		if !errors.Is(err, errLeftAlone) || text != want {
			t.Fatalf("%s: text %q, %v", name, text, err)
		}
		note, err := loadScanNote(desk.runtime.notePath)
		if err != nil || note.RetryAt != desk.clock.Add(24*time.Hour).Unix() || note.Done {
			t.Fatalf("%s: note %+v, %v", name, note, err)
		}
		// Under another name meanwhile, it is handed over as it is.
		left := desk.clock
		if text, err = desk.pass(); !errors.Is(err, errLeftAlone) || text != want || len(desk.asked) != 0 {
			t.Fatalf("%s: resting: text %q after %v, %v", name, text, desk.asked, err)
		}
		// It comes back: only the missing page is asked for.
		desk.clock = left
		desk.waitADay()
		desk.answer = failing(answer)
		text, err = desk.pass()
		if err != nil || !slices.Equal(desk.asked, []int{2}) || text != "PDF page 1:\ntesto 1\n\nPDF page 2:\ntesto 2\n\nPDF page 3:\ntesto 3\n\nPDF page 4:\ntesto 4" {
			t.Fatalf("%s: back: text %q after %v, %v", name, text, desk.asked, err)
		}
	}
}

// Two pages in a row with no answer end the pass, and the next one begins with those not asked yet.
func TestPagesThatFailDoNotKeepTheOthersWaiting(t *testing.T) {
	desk := newScanDesk(t, 5)
	desk.answer = failing(refused, 1, 2)
	_, err := desk.pass()
	desk.expect("first pass", err, 1, 2)
	_, err = desk.pass()
	desk.expect("second pass", err, 3, 4, 5, 1, 2)
	_, err = desk.pass()
	desk.expect("third pass", err, 1, 2)
}

// A provider that gives no answer for an hour costs a good scan nothing.
func TestAnHourWithNoAnswerDoesNotLeaveAGoodScanAlone(t *testing.T) {
	desk := newScanDesk(t, 2)
	desk.answer = failing(hangs, 1, 2)
	for range 3 { // at 0, 30 and 60 minutes
		_, err := desk.pass()
		desk.expect("while it lasts", err, 1, 2)
	}
	desk.answer = failing(hangs)
	if text, err := desk.pass(); err != nil || text != "PDF page 1:\ntesto 1\n\nPDF page 2:\ntesto 2" {
		t.Fatalf("text %q, %v", text, err)
	}
}

// No credit, no key, too many requests, nobody there: it says nothing of the scan, however long.
func TestAServiceThatDoesNotServeIsNoTry(t *testing.T) {
	for _, status := range []int{401, 402, 429, 503, 529} {
		desk := newScanDesk(t, 3)
		desk.answer = failing(pageAnswer{status: status}, 2, 3)
		_, err := desk.pass()
		desk.expect(fmt.Sprint(status), err, 1, 2)
		for range 3 * scanTries {
			_, err = desk.pass()
			desk.expect(fmt.Sprint(status), err, 2)
			if errors.Is(err, errLeftAlone) {
				t.Fatalf("%d: left alone", status)
			}
		}
	}
	desk := newScanDesk(t, 1)
	desk.runtime = newMediaRuntime(&config.Config{LLM: llm.Config{Provider: "ollama", Model: "m", BaseURL: "http://127.0.0.1:1"}},
		storedServicesKey("k"), nil, true, nil)
	desk.runtime.notePath, desk.runtime.renderPDF = filepath.Join(t.TempDir(), "n.json"), newScanDesk(t, 1).runtime.renderPDF
	for range 2 * scanTries {
		if _, err := desk.pass(); err == nil || errors.Is(err, errLeftAlone) {
			t.Fatalf("nobody there: %v", err)
		}
	}
}

// A key refused everything answers 403, and OpenRouter answers it to one flagged page. Once a page has
// been read it is about the page, which is tried a few times and then left out.
func TestAForbiddenPageIsAboutThePageOnceAnotherWasRead(t *testing.T) {
	forbidden := pageAnswer{status: http.StatusForbidden}
	desk := newScanDesk(t, 2)
	desk.answer = failing(forbidden, 1, 2)
	for pass := range 3 * scanTries {
		_, err := desk.pass()
		page := 1
		if pass == 1 {
			page = 2
		}
		desk.expect("a refused key", err, page)
		if errors.Is(err, errLeftAlone) {
			t.Fatal("a refused key left the scan alone")
		}
	}

	desk = newScanDesk(t, 3)
	desk.answer = failing(forbidden, 1)
	_, err := desk.pass()
	desk.expect("the first page flagged", err, 1)
	_, err = desk.pass()
	desk.expect("the others", err, 2, 3, 1)
	for range scanTries - 2 {
		_, err = desk.pass()
		desk.expect("again", err, 1)
	}
	if text, err := desk.pass(); !errors.Is(err, errLeftAlone) || text != "PDF page 1: could not be read\n\nPDF page 2:\ntesto 2\n\nPDF page 3:\ntesto 3" {
		t.Fatalf("text %q, %v", text, err)
	}
}

// refusingReader is Claude or ChatGPT: it answers with err to the given page.
type refusingReader struct {
	desk *scanDesk
	page string
	err  error
}

func (r refusingReader) Describe(_ context.Context, image []byte, _, _ string) (string, error) {
	r.desk.asked = append(r.desk.asked, len(r.desk.asked)+1)
	if string(image) == r.page {
		return "", r.err
	}
	return "testo " + string(image), nil
}

// A page the model refuses is named and the others are kept, the first page too: it is not a model that
// reads no images, of which nothing is kept.
func TestAPageTheModelRefusesIsNamed(t *testing.T) {
	for err, readable := range map[error]bool{llm.ErrImageRefused: true, llm.ErrMandatoryModalityUnavailable: false} {
		desk := newScanDesk(t, 2)
		cfg := &config.Config{LLM: llm.Config{Provider: "anthropic", Model: "m"}}
		runtime := newMediaRuntime(cfg, storedServicesKey("k"), nil, true, refusingReader{desk: desk, page: "1", err: fmt.Errorf("%w: refused", err)})
		runtime.notePath, runtime.now, runtime.renderPDF = desk.runtime.notePath, desk.runtime.now, desk.runtime.renderPDF
		desk.runtime = runtime
		text, got := desk.pass()
		if readable && (got != nil || text != "PDF page 1: could not be read\n\nPDF page 2:\ntesto 2" || len(desk.asked) != 2) {
			t.Errorf("%v: text %q after %d calls, %v", err, text, len(desk.asked), got)
		}
		if !readable && !errors.Is(got, multimodal.ErrNoVisionRoute) {
			t.Errorf("%v: text %q, %v", err, text, got)
		}
	}
}

// Passes that come one after the other, after a restart or a change, are not tries: nothing is asked.
func TestAPassTooSoonAfterAFailedOneAsksForNothing(t *testing.T) {
	desk := newScanDesk(t, 1)
	desk.answer = failing(refused, 1)
	_, err := desk.pass()
	desk.expect("first pass", err, 1)
	for range 3 * scanTries {
		desk.clock = desk.clock.Add(-29 * time.Minute)
		if _, err = desk.pass(); !errors.Is(err, errTooSoon) || len(desk.asked) != 0 {
			t.Fatalf("asked for %v, %v", desk.asked, err)
		}
	}
	// A clock set back by a day does not stop the scan for a day.
	desk.clock = desk.clock.Add(-24 * time.Hour)
	_, err = desk.pass()
	desk.expect("the clock set back", err, 1)
}

// A scan of which nothing at all was read is not one without text for ever.
func TestAScanWithNothingReadIsAskedForAgainLater(t *testing.T) {
	desk := newScanDesk(t, 2)
	desk.answer = failing(unfinished, 1, 2)
	text, err := desk.pass()
	if !errors.Is(err, errLeftAlone) || text != "" || !slices.Equal(desk.asked, []int{1, 1, 2, 2}) {
		t.Fatalf("text %q after %v, %v", text, desk.asked, err)
	}
	left := desk.clock
	if text, err = desk.pass(); !errors.Is(err, errLeftAlone) || text != "" || len(desk.asked) != 0 {
		t.Fatalf("resting: text %q after %v, %v", text, desk.asked, err)
	}
	desk.clock = left
	desk.waitADay()
	desk.answer = failing(unfinished)
	if text, err = desk.pass(); err != nil || text != "PDF page 1:\ntesto 1\n\nPDF page 2:\ntesto 2" {
		t.Fatalf("back: text %q, %v", text, err)
	}
}

func TestEachWaitIsTwiceTheLastUpToAMonth(t *testing.T) {
	note, now := &scanNote{}, time.Unix(1_000_000, 0)
	for _, days := range []int64{1, 2, 4, 8, 16, 30, 30, 30} {
		note.leaveAlone(now)
		if got := (note.RetryAt - now.Unix()) / 86400; got != days {
			t.Fatalf("wait %d is %d days, want %d", note.Waits, got, days)
		}
	}
}

// Stopped in the middle, the run leaves what it had read; the text already handed over is had again
// for nothing.
func TestAPassStoppedInTheMiddleAsksOnlyForTheRest(t *testing.T) {
	desk := newScanDesk(t, 4)
	ctx, stop := context.WithCancel(t.Context())
	desk.answer = func(page int) pageAnswer {
		if page == 3 {
			stop()
		}
		return says("x")
	}
	if _, err := desk.runtime.describeScannedPDF(ctx, "scan.pdf"); err == nil {
		t.Fatal("a stopped run handed the scan over")
	}
	desk.answer = failing(refused)
	if _, err := desk.pass(); err != nil || !slices.Equal(desk.asked, []int{3, 4}) {
		t.Fatalf("asked for %v, %v", desk.asked, err)
	}
	text, err := desk.pass()
	if err != nil || len(desk.asked) != 0 || text != "PDF page 1:\nx\n\nPDF page 2:\nx\n\nPDF page 3:\ntesto 3\n\nPDF page 4:\ntesto 4" {
		t.Fatalf("again: text %q after %v, %v", text, desk.asked, err)
	}
}

// With nowhere to write its note a scan would be paid for at every pass, so nothing is asked.
func TestAScanWhoseNoteCannotBeWrittenAsksForNothing(t *testing.T) {
	desk := newScanDesk(t, 1)
	desk.answer = failing(refused)
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	desk.runtime.notePath = filepath.Join(file, "ab12.json")
	_, err := desk.pass()
	desk.expect("no note", err)
}

// A note cut by a full disk, or by hand, is a note begun again.
func TestABrokenNoteIsBegunAgain(t *testing.T) {
	desk := newScanDesk(t, 1)
	desk.answer = failing(refused)
	for _, broken := range []string{"", "{\"pages\":{\"1\":\"vec", `{"pages":{"1":"vecchio"},"tries":"x"}`, "null"} {
		if err := os.MkdirAll(filepath.Dir(desk.runtime.notePath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(desk.runtime.notePath, []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		if text, err := desk.pass(); err != nil || text != "PDF page 1:\ntesto 1" {
			t.Errorf("%q: text %q, %v", broken, text, err)
		}
	}
}

// With no note, as outside the ingest, nothing counts the passes: a page missing fails the scan.
func TestAScanWithNoNoteIsNeverLeftAlone(t *testing.T) {
	for _, answer := range []pageAnswer{refused, unfinished} {
		desk := newScanDesk(t, 1)
		desk.runtime.notePath = ""
		desk.answer = failing(answer, 1)
		for range 2 * scanTries {
			if text, err := desk.pass(); err == nil || errors.Is(err, errLeftAlone) || text != "" {
				t.Fatalf("text %q, %v", text, err)
			}
		}
	}
}

// Two runs on one scan at once can pay for a page twice, and leave a whole note.
func TestTwoRunsOnOneScanLeaveAWholeNote(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scans", "ab12.json")
	done := make(chan error, 2)
	for run := range 2 {
		go func() {
			var err error
			for page := range 50 {
				note, loadErr := loadScanNote(path)
				if loadErr == nil {
					note.Pages[page] = fmt.Sprint(run)
					loadErr = note.save()
				}
				err = errors.Join(err, loadErr)
			}
			done <- err
		}()
	}
	if err := errors.Join(<-done, <-done); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || !json.Valid(raw) {
		t.Fatalf("note %q, %v", raw, err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "*.tmp")); len(left) != 0 {
		t.Fatalf("drafts left behind: %v", left)
	}
}

// services/ingest/media.py reads exit 6 as a scan left alone, and scans.py its retry_at.
func TestRunLeavesAScanAloneWithItsOwnExitCode(t *testing.T) {
	testenv.Executable(t, "pdfinfo")
	testenv.Executable(t, "pdftoppm")
	reader := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":""},"finish_reason":"length"}]}`)
	}))
	defer reader.Close()
	t.Chdir(t.TempDir())
	t.Setenv("AURA_DB_URL", "")
	t.Setenv("AURA_LLM_PROVIDER", "llamacpp")
	t.Setenv("AURA_LLM_MODEL", "text-only-model")
	t.Setenv("AURA_LLM_BASE_URL", "http://127.0.0.1:1/v1")
	t.Setenv("OPENROUTER_API_KEY", "")
	t.Setenv("MULTIMODAL_BASE_URL", reader.URL)
	t.Setenv("MULTIMODAL_MODEL", "glm-ocr")
	scan, note := filepath.Join(t.TempDir(), "scan.pdf"), filepath.Join(t.TempDir(), "scans", "ab12.json")
	if err := os.WriteFile(scan, blankPDF(1), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run(t.Context(), []string{"-kind", "pdf", "-name", "scan.pdf", "-note", note, scan}, &stdout, &stderr)
	if code != exitLeftAlone || stdout.String() != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	var kept struct {
		RetryAt int64 `json:"retry_at"`
	}
	if raw, err := os.ReadFile(note); err != nil || json.Unmarshal(raw, &kept) != nil || kept.RetryAt <= time.Now().Unix() {
		t.Fatalf("note %+v, %v", kept, err)
	}
}
