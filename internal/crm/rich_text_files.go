package crm

// The files a formatted text links. In the database a link is `<our address>/media/<uuid>` and a picture is
// `<img data-id="<uuid>">`, as Relaticle keeps them; an answer adds the signature that opens them.

import (
	"context"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strings"

	"github.com/chetto1983/aura/internal/crm/crmdb/sqlc"
)

// mediaPath is where a file is read, before its uuid.
const mediaPath = "/media/"

const uuidForm = `[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`

var (
	isUUID = regexp.MustCompile(`^` + uuidForm + `$`)
	// fileTag is a tag that may name a file. The texts it is looked for in are ours, whose attributes are all
	// between double quotes that nothing inside them can end.
	fileTag = regexp.MustCompile(`<(?:a|img)(?: [a-z-]+="[^"]*")+>`)
	oneAttr = regexp.MustCompile(` ([a-z-]+)="([^"]*)"`)
	// fileAddress is any address with the path of a file in it.
	fileAddress = regexp.MustCompile(`(?i)/media/(` + uuidForm + `)(?:[/?#]|$)`)
	// signedQuery is what an answer adds to the address of a file.
	signedQuery = regexp.MustCompile(`(?i)(/media/` + uuidForm + `)\?expires=\d+(?:&amp;|&)signature=[0-9a-f]{64}`)
)

// unsigned is a text without the signatures an answer put in it: they are over in half an hour, and count
// for nothing in how long the text is.
func unsigned(text string) string {
	if !strings.Contains(text, "signature=") {
		return text
	}
	return signedQuery.ReplaceAllString(text, "$1")
}

// fileAt is the uuid of the file that an address opens, empty when it opens none. The address may be of any
// host: the cockpit sends back `<itself>/api/crm/media/<uuid>`, and a daemon outside Compose has another
// name for this service. What makes a file ours is its row, never the address.
func fileAt(address string) string {
	if found := fileAddress.FindStringSubmatch(address); found != nil {
		return strings.ToLower(found[1])
	}
	return ""
}

// placeInFile is the end of a link that says where in the file to go, as `#page=3`, written as it was.
func placeInFile(tag string) string {
	for _, found := range oneAttr.FindAllStringSubmatch(tag, -1) {
		if _, place, is := strings.Cut(html.UnescapeString(found[2]), "#"); is && found[1] == "href" {
			return html.EscapeString("#" + place)
		}
	}
	return ""
}

// eachFileTag gives to rewrite every tag of a text that may name a file, with the names it has, in the order
// in which they are to be believed: a picture has its data-id, and then its address.
func eachFileTag(text string, rewrite func(tag string, isPicture bool, named []string) string) string {
	if !strings.Contains(strings.ToLower(text), mediaPath) && !strings.Contains(text, "data-id=") {
		return text
	}
	return fileTag.ReplaceAllStringFunc(text, func(tag string) string {
		isPicture := strings.HasPrefix(tag, "<img")
		attributes := map[string]string{}
		for _, found := range oneAttr.FindAllStringSubmatch(tag, -1) {
			attributes[found[1]] = html.UnescapeString(found[2])
		}
		named := []string{fileAt(attributes["href"])}
		if isPicture {
			named = []string{attributes["data-id"], fileAt(attributes["src"])}
		}
		named = slices.DeleteFunc(named, func(id string) bool { return !isUUID.MatchString(id) })
		if len(named) == 0 {
			return tag
		}
		return rewrite(tag, isPicture, named)
	})
}

// filesNamed are the uuids that a text names, each once: whether they are files is for the database to say.
func filesNamed(texts ...string) []string {
	var all []string
	for _, text := range texts {
		eachFileTag(text, func(tag string, _ bool, named []string) string {
			for _, id := range named {
				if !slices.Contains(all, id) {
					all = append(all, id)
				}
			}
			return tag
		})
	}
	return all
}

// firstOf is the first of the names that is a file.
func firstOf(named, files []string) string {
	if i := slices.IndexFunc(named, func(id string) bool { return slices.Contains(files, id) }); i >= 0 {
		return named[i]
	}
	return ""
}

// keptLinks writes the links to these files as they are kept, and touches no other.
func keptLinks(text, base string, files []string) string {
	return eachFileTag(text, func(tag string, isPicture bool, named []string) string {
		id := firstOf(named, files)
		switch {
		case id == "":
			return tag
		case isPicture:
			return withAttribute(withAttribute(tag, "src", ""), "data-id", id)
		}
		return withAttribute(tag, "href", base+mediaPath+id+placeInFile(tag))
	})
}

// signedLinks writes the links to these files so that they open. open gives the address of one.
func signedLinks(text string, files []string, open func(id string) string) string {
	return eachFileTag(text, func(tag string, isPicture bool, named []string) string {
		id := firstOf(named, files)
		switch {
		case id == "":
			return tag
		case isPicture:
			return withAttribute(withAttribute(tag, "src", ""), "src", html.EscapeString(open(id)))
		}
		return withAttribute(tag, "href", html.EscapeString(open(id))+placeInFile(tag))
	})
}

// withAttribute gives an attribute of a tag another value where it stands, or after the others when the tag
// lacks it. An empty value takes it away.
func withAttribute(tag, name, value string) string {
	written := ""
	if value != "" {
		written = " " + name + `="` + value + `"`
	}
	for _, at := range oneAttr.FindAllStringSubmatchIndex(tag, -1) {
		if tag[at[2]:at[3]] == name {
			return tag[:at[0]] + written + tag[at[1]:]
		}
	}
	return strings.TrimSuffix(tag, ">") + written + ">"
}

// home gives the texts of a write, already converted, the addresses their files are kept under.
func (s *Store) home(ctx context.Context, c Caller, texts map[string]formatted) error {
	var all []string
	for _, text := range texts {
		all = append(all, text.kept, text.again)
	}
	files, err := s.filesAmong(ctx, c, filesNamed(all...))
	if err != nil || len(files) == 0 {
		return err
	}
	for code, text := range texts {
		text.kept, text.again = keptLinks(text.kept, s.options.BaseURL, files), keptLinks(text.again, s.options.BaseURL, files)
		if text.err == nil && len(text.kept) > mostText {
			text.kept, text.err = "", errTooLong
		}
		texts[code] = text
	}
	return nil
}

// filesAmong are those of the named uuids that are files of the workspace.
func (s *Store) filesAmong(ctx context.Context, c Caller, named []string) ([]string, error) {
	if len(named) == 0 {
		return nil, nil
	}
	read, err := s.query(ctx, `SELECT uuid::text AS id FROM media WHERE workspace_id = $1 AND uuid = ANY ($2::uuid[])`, []any{c.WorkspaceID, named})
	if err != nil {
		return nil, fmt.Errorf("read the files a text names: %w", err)
	}
	files := make([]string, len(read))
	for i, row := range read {
		files[i], _ = row["id"].(string)
	}
	return files, nil
}

// fileMoves are the files that a save gives to its record, and those that its texts no longer link.
type fileMoves struct{ claimed, released []string }

// moves reads what the texts of a record will link once the write is saved, and refuses a file that is not
// for this record. The rows of the files stay locked until the end: of two records that claim one file at
// one moment, the second finds it taken, and the hourly cleaning passes by a file a save holds.
func (s *Store) moves(ctx context.Context, c Caller, e Entity, w Write, held holding, values []value, wrong *refusals) (fileMoves, error) {
	// What a hidden field holds stays, and so do its files.
	after := map[string]string{}
	var all []string
	for id, row := range held.values {
		// An address in a plain text is no link.
		if slices.ContainsFunc(w.fields, func(f field) bool { return f.ID == id && f.Type != richType }) {
			continue
		}
		after[id] = row.TextValue.String
		all = append(all, row.TextValue.String)
	}
	by := map[string]field{}
	for _, v := range values {
		if _, brought := w.Custom[v.field.Code]; !brought || v.field.Type != richType {
			continue
		}
		after[v.field.ID] = v.kept.TextValue.String
		all = append(all, v.kept.TextValue.String)
		for _, id := range filesNamed(v.kept.TextValue.String) {
			by[id] = v.field
		}
	}
	named := filesNamed(all...)
	if len(named) == 0 {
		return fileMoves{}, nil
	}
	linked := []string{}
	for _, text := range after {
		linked = append(linked, filesNamed(text)...)
	}
	read, err := s.query(ctx, `SELECT uuid::text AS id, coalesce(mime_type, '') = ANY ($5) AS good,
		 model_type = $3 AND model_id = $4 AND collection_name = '`+attached+`' AS own,
		 collection_name = '`+pending+`' AND (custom_properties ->> 'uploaded_by' = $6 OR custom_properties ->> '`+releasedBy+`' = $3 || ' ' || $4) AS free
		FROM media WHERE workspace_id = $1 AND uuid = ANY ($2::uuid[]) ORDER BY id FOR NO KEY UPDATE`,
		[]any{c.WorkspaceID, named, e.Type, held.id, fileMimes, c.UserID})
	if err != nil {
		return fileMoves{}, fmt.Errorf("read the files of the %s: %w", e.Type, err)
	}
	var moves fileMoves
	for _, row := range read {
		id, _ := row["id"].(string)
		isLinked := slices.Contains(linked, id)
		switch {
		case row["own"] == true && !isLinked:
			moves.released = append(moves.released, id)
		case row["own"] == true || !isLinked:
		case row["free"] == true && row["good"] == true:
			moves.claimed = append(moves.claimed, id)
		case by[id].ID == "":
		case row["free"] == true:
			wrong.add(customFieldsArgument+"."+by[id].Code, by[id].Name,
				"uno dei file collegati non è arrivato o è stato rifiutato: caricalo di nuovo.")
		default:
			wrong.add(customFieldsArgument+"."+by[id].Code, by[id].Name,
				"uno dei file collegati non si può usare qui, perché è di un altro record o di un'altra persona: caricalo di nuovo.")
		}
	}
	return moves, nil
}

// moveFiles makes the moves, in the transaction of the save and in the database alone (W59): nothing is
// written to the bucket. A file released is pending again, and its day begins now (W60).
func (s *Store) moveFiles(ctx context.Context, c Caller, saved save, moves fileMoves) error {
	if len(moves.claimed) > 0 {
		if _, err := s.db.Exec(ctx, `UPDATE media SET model_type = $1, model_id = $2, collection_name = '`+attached+`', updated_at = $3,
			 custom_properties = (custom_properties::jsonb - '`+releasedBy+`')::json WHERE uuid = ANY ($4::uuid[])`,
			saved.entity.Type, saved.id, saved.at, moves.claimed); err != nil {
			return fmt.Errorf("attach the files: %w", err)
		}
	}
	if len(moves.released) > 0 {
		if _, err := s.db.Exec(ctx, `UPDATE media SET model_type = '`+ofWorkspace+`', model_id = $1::text, collection_name = '`+pending+`',
			 created_at = $2, updated_at = $2, order_column = `+nextOrder+`,
			 custom_properties = (CASE json_typeof(custom_properties) WHEN 'object' THEN custom_properties::jsonb ELSE '{}' END ||
			   jsonb_build_object('`+releasedBy+`', $3::text))::json
			WHERE uuid = ANY ($4::uuid[])`, c.WorkspaceID, saved.at, saved.entity.Type+" "+saved.id, moves.released); err != nil {
			return fmt.Errorf("release the files: %w", err)
		}
	}
	return nil
}

// openLinks signs, in the formatted texts of an answer, the links to the files that each record has. A file
// of another record, or that no record has, is not opened by whoever writes its address in a text.
func (s *Store) openLinks(ctx context.Context, c Caller, fields customFields, records []*row, stored map[[2]string]map[string]sqlc.RecordValuesRow) error {
	if s.options.Files == nil {
		return nil
	}
	named := map[*row][]string{}
	var all []string
	for _, record := range records {
		for _, f := range fields[record.entity.Type] {
			if f.Type != richType {
				continue
			}
			ids := filesNamed(stored[[2]string{record.entity.Type, record.id}][f.ID].TextValue.String)
			named[record], all = append(named[record], ids...), append(all, ids...)
		}
	}
	if len(all) == 0 {
		return nil
	}
	read, err := s.query(ctx, `SELECT uuid::text AS id, model_type AS kind, model_id AS record FROM media
		WHERE workspace_id = $1 AND collection_name = '`+attached+`' AND uuid = ANY ($2::uuid[])`, []any{c.WorkspaceID, all})
	if err != nil {
		return fmt.Errorf("read the files of an answer: %w", err)
	}
	owners := map[[2]string][]string{}
	for _, row := range read {
		of := [2]string{row["kind"].(string), row["record"].(string)}
		owners[of] = append(owners[of], row["id"].(string))
	}
	until := s.options.Now().Add(readLife)
	open := func(id string) string {
		return s.options.Files.signer.Sign(PurposeRead, s.base(c), mediaPath+id, until)
	}
	for record := range named {
		own := owners[[2]string{record.entity.Type, record.id}]
		answered, _ := record.attrs["custom_fields"].(map[string]any)
		for _, f := range fields[record.entity.Type] {
			if text, isText := answered[f.Code].(string); isText && f.Type == richType && len(own) > 0 {
				answered[f.Code] = signedLinks(text, own, open)
			}
		}
	}
	return nil
}

// base is the address the person's call arrived at, for the links that must be good there.
func (s *Store) base(c Caller) string {
	if c.Base != "" {
		return c.Base
	}
	return s.options.BaseURL
}
