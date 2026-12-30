//go:build crm_oracle && db_integration

package crmserver_test

import (
	"bytes"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm/crmtest"
	"github.com/chetto1983/aura/internal/objectstore"
	"github.com/chetto1983/aura/internal/testenv"
)

// filesBothWays is the two servers on one database and one bucket, one of them up at a time.
type filesBothWays struct {
	s      *service
	pool   *pgxpool.Pool
	bucket objectstore.Store
	person string
}

func (f filesBothWays) call(t *testing.T, tool string, arguments map[string]any) answer {
	t.Helper()
	got, err := f.s.ask(question{Person: f.person, Role: "admin", Call: tool, Arguments: jsonOf(t, arguments)})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	got.Value = readTexts(got.Value)
	return got
}

// said is the object a tool that must answer put in its text.
func (f filesBothWays) said(t *testing.T, tool string, arguments map[string]any) map[string]any {
	t.Helper()
	got := f.call(t, tool, arguments)
	object, _ := got.Value.(map[string]any)
	content, _ := object["content"].([]any)
	if got.IsError || len(content) == 0 {
		t.Fatalf("%s %v: %.600v", tool, arguments, got.Value)
	}
	first, _ := content[0].(map[string]any)
	text, isObject := first["text"].(map[string]any)
	if !isObject {
		t.Fatalf("%s answers %.600v", tool, got.Value)
	}
	return text
}

func (f filesBothWays) link(t *testing.T, method, address string, body []byte) (int, []byte) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), method, address, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if method == http.MethodPut {
		request.Header.Set("Content-Type", "application/octet-stream")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	read, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, read
}

type attachedFile struct{ id, markdown, sample string }

func (f filesBothWays) announce(t *testing.T, name string) (uploadID, address string) {
	t.Helper()
	announced := f.said(t, "create-upload-url", map[string]any{"filename": name})
	uploadID, _ = announced["upload_id"].(string)
	address, _ = announced["url"].(string)
	return uploadID, address
}

// inThreeSteps sends a file as the cockpit does.
func (f filesBothWays) inThreeSteps(t *testing.T, name, sample string) attachedFile {
	t.Helper()
	uploadID, address := f.announce(t, name)
	if status, said := f.link(t, http.MethodPut, address, crmtest.Sample(t, sample)); status != http.StatusNoContent {
		t.Fatalf("PUT %s: %d %s", name, status, said)
	}
	return finished(f.said(t, "upload-file", map[string]any{"filename": name, "upload_id": uploadID}), sample)
}

func finished(said map[string]any, sample string) attachedFile {
	id, _ := said["file_id"].(string)
	markdown, _ := said["suggested_markdown"].(string)
	return attachedFile{id, markdown, sample}
}

func (f filesBothWays) note(t *testing.T, title string, files ...attachedFile) string {
	t.Helper()
	var body []string
	for _, file := range files {
		body = append(body, file.markdown)
	}
	said := f.said(t, "create-note-tool", map[string]any{"title": title, "custom_fields": map[string]any{"body": strings.Join(body, "\n\n")}})
	data, _ := said["data"].(map[string]any)
	id, _ := data["id"].(string)
	return id
}

// opens reads a note, and each of its files on the link the server that is up signed in it.
func (f filesBothWays) opens(t *testing.T, note string, files ...attachedFile) {
	t.Helper()
	said := f.said(t, "get-note-tool", map[string]any{"id": note})
	written, err := json.Marshal(said)
	if err != nil {
		t.Fatal(err)
	}
	var read struct {
		Data struct {
			Attributes struct {
				Custom struct{ Body string } `json:"custom_fields"`
			}
		}
	}
	if err := json.Unmarshal(written, &read); err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		signed := regexp.MustCompile(`https?://[^"\s]+/media/` + file.id + `\?expires=\d+(?:&amp;|&)signature=[0-9a-f]+`)
		address := signed.FindString(read.Data.Attributes.Custom.Body)
		if address == "" {
			t.Errorf("the note shows no link to the %s: %.600s", file.sample, read.Data.Attributes.Custom.Body)
			continue
		}
		status, content := f.link(t, http.MethodGet, html.UnescapeString(address), nil)
		if status != http.StatusOK || !bytes.Equal(content, crmtest.Sample(t, file.sample)) {
			t.Errorf("the %s opens with %d and %d bytes: %.200s", file.sample, status, len(content), content)
		}
	}
}

// row is what is kept of a file, "gone" when there is no row.
func (f filesBothWays) row(t *testing.T, id string) string {
	t.Helper()
	var said string
	if err := f.pool.QueryRow(t.Context(), `SELECT coalesce((SELECT concat_ws(' ', model_type, collection_name, coalesce(mime_type, 'no type'),
		custom_properties::text) FROM media WHERE uuid = $1), 'gone')`, id).Scan(&said); err != nil {
		t.Fatal(err)
	}
	return said
}

// objects is how many objects the bucket holds for a file.
func (f filesBothWays) objects(t *testing.T, id string) int {
	t.Helper()
	count := 0
	for key := range crmtest.TakeBucket(t, f.bucket, crmtest.Bucket) {
		if strings.Contains(key, id) {
			count++
		}
	}
	return count
}

// aged makes the pending rows of these files that old. Go is not up: its own cleaning would take them.
func (f filesBothWays) aged(t *testing.T, age time.Duration, ids ...string) {
	t.Helper()
	at := time.Now().UTC().Add(-age).Format("2006-01-02 15:04:05")
	if _, err := f.pool.Exec(t.Context(), `UPDATE media SET created_at = $2::timestamp, updated_at = $2::timestamp
		WHERE uuid = ANY ($1::uuid[]) AND collection_name = 'pending-uploads'`, ids, at); err != nil {
		t.Fatal(err)
	}
}

// theFilesComeBack has each server attach files that the other opens, and then clean what was left pending.
// It begins and ends with Relaticle up.
func theFilesComeBack(t *testing.T, s *service, pool *pgxpool.Pool, relaticle, goService, base string) {
	bucket, err := objectstore.NewS3(t.Context(), objectstore.S3Config{
		Endpoint: testenv.Require(t, "AURA_CRM_ORACLE_S3_ENDPOINT"), Region: "garage", PathStyle: true,
		AccessKey: testenv.Require(t, "AURA_CRM_ORACLE_S3_ACCESS_KEY"), SecretKey: testenv.Require(t, "AURA_CRM_ORACLE_S3_SECRET_KEY"),
	})
	if err != nil {
		t.Fatal(err)
	}
	person := crmtest.ReadRecording(t).People[0]
	s.meet(t, person.Email, map[string]any{"sub": person.Subject, "email": person.Email, "name": person.Name})
	waitForAccount(t, s, person.Email, person.Role)
	f := filesBothWays{s, pool, bucket, person.Email}

	swap(t, relaticle, goService, base+"/health")
	ours := []attachedFile{
		f.inThreeSteps(t, "Offerta di Go [aura-misura].pdf", "pdf"),
		finished(f.said(t, "upload-file", map[string]any{"filename": "foto.png",
			"base64": crmtest.WithSamples(t, map[string]any{"base64": "<base64 of png>"}).(map[string]any)["base64"]}), "png"),
	}
	ourNote := f.note(t, "File di Go [aura-misura]", ours...)
	f.opens(t, ourNote, ours...)

	swap(t, goService, relaticle, base+"/up")
	f.opens(t, ourNote, ours...)
	t.Logf("Relaticle opens what Go attached: %d files", len(ours))
	theirs := f.inThreeSteps(t, "Contratto di Relaticle [aura-misura].docx", "docx")
	theirNote := f.note(t, "File di Relaticle [aura-misura]", theirs)
	f.opens(t, theirNote, theirs)
	left := f.inThreeSteps(t, "lasciato da Relaticle.pdf", "pdf")
	t.Logf("left pending by Relaticle: row %q, %d objects", f.row(t, left.id), f.objects(t, left.id))
	f.aged(t, 25*time.Hour, left.id)

	// Go's own cleaning, a minute after its start, takes what Relaticle had left.
	swap(t, relaticle, goService, base+"/health")
	began := time.Now()
	f.opens(t, theirNote, theirs)
	f.opens(t, ourNote, ours...)
	t.Log("Go opens what Relaticle attached")
	for f.row(t, left.id) != "gone" || f.objects(t, left.id) != 0 {
		if time.Since(began) > 2*time.Minute {
			t.Fatalf("Go has not cleaned what Relaticle left: row %q, %d objects", f.row(t, left.id), f.objects(t, left.id))
		}
		time.Sleep(2 * time.Second)
	}
	t.Logf("Go's cleaning took Relaticle's pending file %v after it was first read: %s", time.Since(began).Round(time.Second),
		docker(t, "logs", "--since", "3m", goService))

	kept := map[string]attachedFile{"never linked": f.inThreeSteps(t, "mai collegato.pdf", "pdf")}
	for _, what := range []string{"released", "released, then linked in Relaticle"} {
		file := f.inThreeSteps(t, "tolto.pdf", "pdf")
		note := f.note(t, "Da cui togliere [aura-misura]", file)
		f.said(t, "update-note-tool", map[string]any{"id": note, "custom_fields": map[string]any{"body": "Senza il file."}})
		kept[what] = file
	}
	uploadID, _ := f.announce(t, "annunciato.pdf")
	announced, _, _ := strings.Cut(uploadID, ".")
	kept["announced, never sent"] = attachedFile{id: announced}
	uploadID, address := f.announce(t, "pagina.pdf")
	if status, said := f.link(t, http.MethodPut, address, []byte("<html><body>x</body></html>")); status != http.StatusNoContent {
		t.Fatalf("%d %s", status, said)
	}
	refused, _, _ := strings.Cut(uploadID, ".")
	kept["content refused"] = attachedFile{id: refused}

	swap(t, goService, relaticle, base+"/up")
	linkedBack := kept["released, then linked in Relaticle"]
	got := f.call(t, "create-note-tool", map[string]any{"title": "Ripreso in Relaticle [aura-misura]", "custom_fields": map[string]any{"body": linkedBack.markdown}})
	t.Logf("Relaticle links a file Go released: refused %t, %.600s; its row is then %q", got.IsError, jsonOf(t, got.Value), f.row(t, linkedBack.id))

	var whats []string
	for what, file := range kept {
		whats = append(whats, what)
		t.Logf("before Relaticle's command, %s: row %q, %d objects", what, f.row(t, file.id), f.objects(t, file.id))
		f.aged(t, 30*24*time.Hour, file.id)
	}
	said, err := exec.CommandContext(t.Context(), "docker", "exec", relaticle, "php", "artisan", "app:purge-pending-uploads").CombinedOutput()
	t.Logf("app:purge-pending-uploads says %q", strings.TrimSpace(string(said)))
	if err != nil {
		t.Errorf("Relaticle's command fails on what Go left: %v", err)
	}
	slices.Sort(whats)
	for _, what := range whats {
		id := kept[what].id
		t.Logf("after it, %s: row %q, %d objects", what, f.row(t, id), f.objects(t, id))
	}
	for _, what := range []string{"never linked", "released", "announced, never sent", "content refused"} {
		if id := kept[what].id; f.row(t, id) != "gone" || f.objects(t, id) != 0 {
			t.Errorf("Relaticle's command leaves what Go left pending, %s: row %q, %d objects", what, f.row(t, id), f.objects(t, id))
		}
	}
	if id := linkedBack.id; got.IsError || !strings.HasPrefix(f.row(t, id), "note attachments ") || f.objects(t, id) != 1 {
		t.Errorf("the file Go released and Relaticle linked again: refused %t, row %q, %d objects", got.IsError, f.row(t, id), f.objects(t, id))
	}
	f.opens(t, ourNote, ours...)
	f.opens(t, theirNote, theirs)
}
