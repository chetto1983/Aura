package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/assets"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/multimodal"
	"github.com/chetto1983/aura/internal/settings"
	"github.com/jackc/pgx/v5/pgxpool"
)

type mediaKind string

const (
	mediaKindImage mediaKind = "image"
	mediaKindAudio mediaKind = "audio"
	mediaKindPDF   mediaKind = "pdf"

	maxScannedPDFPages = 20

	// Its own code, because the caller's response differs: ingest degrades a file to
	// card-only on this and retries on any other failure. Collapsing the two would either
	// cache a blank answer for a transient outage or retry a corpus forever for a
	// configuration that can never read an image.
	exitNoVisionRoute = 3
	// The file itself cannot be opened, for its password or its damage: ingest records why and
	// does not try again.
	exitCannotOpen = 4
	// A scan with more pages than are read: as above, a fact about the file.
	exitTooLong = 5

	// One short-lived process asks once; the TTL only bounds the cached answer inside it.
	visionCapabilityTTL = time.Minute
)

type mediaRuntime struct {
	vision    *multimodal.VisionClient
	stt       *multimodal.STTClient
	renderPDF func(context.Context, string, string) ([]string, error)
}

// primaryAcceptsImages is passed in, not probed here: the capability is resolved once at
// the edge so construction stays pure and the route needs no network to be decided. creds
// gives the cloud speech leg the services key, and the primary vision route the same key only
// when that route is OpenRouter. reader, when not nil, is the chosen model reading images
// through its own client (chatGPTRoute, anthropicRoute).
func newMediaRuntime(
	cfg *config.Config, creds settings.Credentials, client *http.Client, primaryAcceptsImages bool,
	reader multimodal.ImageReader,
) mediaRuntime {
	visionCfg := multimodal.VisionConfigFrom(cfg, primaryAcceptsImages,
		creds.PrimaryRouteKey(cfg.LLM.Provider, cfg.LLM.BaseURL))
	visionCfg.HTTPClient = client
	visionCfg.PrimaryReader = reader
	sttCfg := multimodal.STTConfigFrom(cfg, creds.ServicesKey)
	sttCfg.HTTPClient = client
	return mediaRuntime{
		vision:    multimodal.NewVisionClient(visionCfg),
		stt:       multimodal.NewSTTClient(sttCfg),
		renderPDF: renderScannedPDFPages,
	}
}

func (r mediaRuntime) derive(
	ctx context.Context, kind mediaKind, path, fileName string,
) (string, error) {
	switch kind {
	case mediaKindImage:
		// #nosec G304 -- this CLI intentionally reads the operator-selected document path.
		raw, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		text, _, err := assets.DescribeImageForRetrieval(ctx, r.vision, raw, mediaType(path, fileName, raw))
		return text, err
	case mediaKindAudio:
		// #nosec G304 -- this CLI intentionally reads the operator-selected document path.
		raw, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		mimeType := mediaType(path, fileName, raw)
		return assets.TranscribeAudioForRetrieval(
			ctx, r.stt, raw, fileName, assets.AudioFormat(mimeType), nil,
		)
	case mediaKindPDF:
		return r.describeScannedPDF(ctx, path)
	default:
		return "", fmt.Errorf("unsupported media kind %q", kind)
	}
}

func (r mediaRuntime) describeScannedPDF(ctx context.Context, path string) (string, error) {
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
	// A page with nothing on it adds nothing, and a scan with nothing on any page has no text. An
	// answer the model did not finish is an error, never such a page.
	reader := r.vision.ForPages()
	sections := make([]string, 0, len(pages))
	for i, page := range pages {
		// #nosec G304 -- page is produced inside the private renderer workspace.
		raw, readErr := os.ReadFile(page)
		if readErr != nil {
			return "", fmt.Errorf("read scanned PDF page %d: %w", i+1, readErr)
		}
		text, _, visionErr := assets.DescribeImageForRetrieval(ctx, reader, raw, "image/png")
		if visionErr != nil {
			return "", fmt.Errorf("describe scanned PDF page %d: %w", i+1, visionErr)
		}
		if strings.TrimSpace(text) != "" {
			sections = append(sections, fmt.Sprintf("PDF page %d:\n%s", i+1, text))
		}
	}
	return strings.Join(sections, "\n\n"), nil
}

var (
	errCannotOpen = errors.New("cannot open the PDF")
	errTooLong    = errors.New("the scan has more pages than are read")
)

// checkScan asks poppler whether the file opens at all, and how long it is. pdfinfo exits 1 for
// "Error opening a PDF file" (its man page), a password among them; any other failure is not a fact
// about the file.
func checkScan(ctx context.Context, path string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	// #nosec G204 -- pdfinfo receives the operator-selected path as an argument; no shell parses it.
	output, err := exec.CommandContext(ctx, "pdfinfo", path).CombinedOutput()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 {
		return fmt.Errorf("%w: %s", errCannotOpen, strings.TrimSpace(string(output)))
	}
	if err != nil {
		return fmt.Errorf("check the PDF opens: %w", err)
	}
	if pages := pdfPages(string(output)); pages > maxScannedPDFPages {
		return fmt.Errorf("%w: %d pages, limit %d", errTooLong, pages, maxScannedPDFPages)
	}
	return nil
}

// pdfPages is the count on pdfinfo's "Pages:" line, the last one: the document's own title and
// subject are printed before it.
func pdfPages(info string) (pages int) {
	for line := range strings.Lines(info) {
		if count, ok := strings.CutPrefix(line, "Pages:"); ok {
			pages, _ = strconv.Atoi(strings.TrimSpace(count))
		}
	}
	return pages
}

func renderScannedPDFPages(ctx context.Context, path, outDir string) ([]string, error) {
	renderCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	prefix := filepath.Join(outDir, "page")
	// #nosec G204 -- pdftoppm receives the operator-selected path as an argument; no shell
	// parses it, output is fenced to the freshly-created private directory, and page count
	// plus wall time are bounded.
	cmd := exec.CommandContext(renderCtx, "pdftoppm", scannedPDFRenderArgs(path, prefix)...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		if renderCtx.Err() != nil {
			return nil, fmt.Errorf("render scanned PDF: %w", renderCtx.Err())
		}
		return nil, fmt.Errorf("render scanned PDF: %w: %s", err, strings.TrimSpace(string(output)))
	}
	pages, err := filepath.Glob(prefix + "-*.png")
	if err != nil {
		return nil, fmt.Errorf("list rendered PDF pages: %w", err)
	}
	sort.Slice(pages, func(i, j int) bool {
		return renderedPDFPageNumber(pages[i]) < renderedPDFPageNumber(pages[j])
	})
	return pages, nil
}

func scannedPDFRenderArgs(path, prefix string) []string {
	// Render one page beyond the accepted boundary. Asking pdftoppm for exactly the
	// limit would make a larger document indistinguishable from a complete 20-page
	// document and silently index a truncated original.
	return []string{
		"-png", "-scale-to", "2048", "-f", "1", "-l", strconv.Itoa(maxScannedPDFPages + 1), path, prefix,
	}
}

func renderedPDFPageNumber(path string) int {
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	_, suffix, ok := strings.Cut(stem, "-")
	if !ok {
		return 0
	}
	page, _ := strconv.Atoi(suffix)
	return page
}

func mediaType(path, fileName string, raw []byte) string {
	ext := filepath.Ext(fileName)
	if ext == "" {
		ext = filepath.Ext(path)
	}
	if detected := mime.TypeByExtension(ext); detected != "" {
		if base, _, found := strings.Cut(detected, ";"); found {
			return base
		}
		return detected
	}
	return http.DetectContentType(raw)
}

// loadEffectiveConfig is the configuration the daemon runs, aura.settings overlaid, and the
// credentials read from the same store; close releases its pool once the file is processed.
// The services key never reaches the environment or the chat profile: the speech and vision
// calls read it through the credentials when they send.
func loadEffectiveConfig(ctx context.Context) (cfg *config.Config, creds settings.Credentials, closeStore func(), err error) {
	creds = settings.Credentials{LookupEnv: os.LookupEnv}
	dbURL := strings.TrimSpace(os.Getenv("AURA_DB_URL"))
	if dbURL == "" {
		cfg, err = config.LoadServe()
		return cfg, creds, func() {}, err
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		return nil, creds, nil, fmt.Errorf("settings database: %w", err)
	}
	store, err := settings.NewStore(pool, os.Getenv("AURA_AUTHULA_SECRET"))
	if err != nil {
		pool.Close()
		return nil, creds, nil, fmt.Errorf("settings store: %w", err)
	}
	if err = settings.OverlayEnv(ctx, store); err != nil {
		pool.Close()
		return nil, creds, nil, fmt.Errorf("settings overlay: %w", err)
	}
	if cfg, err = config.LoadServe(); err != nil {
		pool.Close()
		return nil, creds, nil, err
	}
	creds.Store = store
	return cfg, creds, pool.Close, nil
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("aura-media-index", flag.ContinueOnError)
	fs.SetOutput(stderr)
	kind := fs.String("kind", "", "media kind: image, audio, or pdf")
	name := fs.String("name", "", "original file name")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprintln(stderr, "usage: aura-media-index -kind image|audio|pdf [-name NAME] PATH")
		return 2
	}
	// Before anything is asked of the settings or the network: a file nobody can open, or a scan
	// too long to be read, is a fact about the file, whatever the services are doing.
	if mediaKind(*kind) == mediaKindPDF {
		if err := checkScan(ctx, fs.Arg(0)); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			switch {
			case errors.Is(err, errCannotOpen):
				return exitCannotOpen
			case errors.Is(err, errTooLong):
				return exitTooLong
			}
			return 1
		}
	}
	cfg, creds, closeStore, err := loadEffectiveConfig(ctx)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	defer closeStore()
	// Only images and scans are read by the chosen model: an audio file must not wait on the
	// ChatGPT store, which a new ingest image under an old compose file does not have.
	var reader multimodal.ImageReader
	if mediaKind(*kind) == mediaKindImage || mediaKind(*kind) == mediaKindPDF {
		if ctx, reader, err = chatGPTRoute(ctx, cfg, os.Getenv); err == nil && reader == nil {
			reader, err = anthropicRoute(cfg, creds)
		}
		if err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 1
		}
	}
	acceptsImages := multimodal.PrimaryAcceptsImages(
		ctx, llm.NewContentCapabilitySource(cfg.LLM, visionCapabilityTTL),
	)
	fileName := *name
	if fileName == "" {
		fileName = filepath.Base(fs.Arg(0))
	}
	text, err := newMediaRuntime(cfg, creds, nil, acceptsImages, reader).derive(ctx, mediaKind(*kind), fs.Arg(0), fileName)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		if errors.Is(err, multimodal.ErrNoVisionRoute) {
			return exitNoVisionRoute
		}
		return 1
	}
	if _, err = fmt.Fprint(stdout, text); err != nil {
		return 1
	}
	return 0
}

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}
