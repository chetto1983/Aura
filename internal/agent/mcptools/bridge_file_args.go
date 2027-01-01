package mcptools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent/panicobs"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/mcp"
)

// bridge_file_args.go gives a tool the bytes of a file the model only names. A server marks such an
// argument with JSON Schema's contentEncoding "base64"; the model is shown a path in its place, and the
// file's content goes in when the call runs.

const (
	filePathDescription = "Path of a file in /workspace; Aura sends its content."
	maxFilePlaceDepth   = 16
)

// filePlaces is the part of a tool's schema that leads to the files it takes: a file, an object's
// properties, or a list's items. nil leads to none.
type filePlaces struct {
	file       bool
	properties map[string]*filePlaces
	items      *filePlaces
}

// shownSchema is the schema of t the model reads, and where in it the files are. A schema too large to
// be shown has none: the model was told of no path.
func shownSchema(t *sdkmcp.Tool) (json.RawMessage, *filePlaces) {
	return fileSchema(capSchemaDescriptions(schemaJSON(t)))
}

// fileSchema shows each marked text of a schema as a path, and returns raw itself when none is. The
// places it returns are the ones it showed, so a call can never be read by another rule. Only
// properties and items are followed: behind a $ref or an anyOf the schema stays as the server wrote it.
func fileSchema(raw json.RawMessage) (json.RawMessage, *filePlaces) {
	var schema any
	if json.Unmarshal(raw, &schema) != nil {
		return raw, nil
	}
	places := showPaths(schema, 0)
	if places == nil {
		return raw, nil
	}
	shown, err := json.Marshal(schema)
	if err != nil {
		return raw, nil
	}
	return shown, places
}

func showPaths(node any, depth int) *filePlaces {
	schema, ok := node.(map[string]any)
	if !ok || depth > maxFilePlaceDepth {
		return nil
	}
	switch {
	case takesOnly(schema, "string"):
		if schema["contentEncoding"] != "base64" {
			return nil
		}
		// What these say of the text holds for the content, not for the path.
		for _, key := range []string{"contentEncoding", "minLength", "maxLength", "pattern"} {
			delete(schema, key)
		}
		schema["description"] = filePathDescription
		return &filePlaces{file: true}
	case takesOnly(schema, "array"):
		if items := showPaths(schema["items"], depth+1); items != nil {
			return &filePlaces{items: items}
		}
	case takesOnly(schema, "object"):
		properties, _ := schema["properties"].(map[string]any)
		places := map[string]*filePlaces{}
		for name, property := range properties {
			if place := showPaths(property, depth+1); place != nil {
				places[name] = place
			}
		}
		if len(places) > 0 {
			return &filePlaces{properties: places}
		}
	}
	return nil
}

// takesOnly reports a schema that declares kind, alone or with null: ["null","array"] is how an
// optional list is written.
func takesOnly(schema map[string]any, kind string) bool {
	kinds, list := schema["type"].([]any)
	if !list {
		return schema["type"] == kind
	}
	return slices.Contains(kinds, any(kind)) &&
		!slices.ContainsFunc(kinds, func(k any) bool { return k != kind && k != "null" })
}

// callFile is one file a call names.
type callFile struct {
	// Place is where its path stands in the arguments: attachments[1].content_base64.
	Place string
	Path  string
	Part  mcp.FilePart
	// steps is Place as the keys and indexes that lead to it.
	steps []any
	// start is how the content begins in base64, which hideContent looks for once Part has gone.
	start string
}

// maxCallFiles caps the files one call names: each is a command in the box while the others wait.
const maxCallFiles = 20

// fileSlot lets one call with files run at a time in the whole process: a file of 25 MB is held several
// times over while it is sent, and the container has 768 MB for everybody.
var fileSlot = make(chan struct{}, 1)

// fileSlotHold is the longest a call keeps the slot. The slot is there for the memory, which the send
// takes at its start: a server that is slow to answer, or a form that waits for a person, must not stop
// everybody's files for the half hour a call may last.
var fileSlotHold = 3 * time.Minute

// takeFileSlot waits for the slot. It comes back once: with release, or by itself after fileSlotHold.
func takeFileSlot(ctx context.Context) (release func(), err error) {
	select {
	case fileSlot <- struct{}{}:
	case <-ctx.Done():
		return nil, fmt.Errorf("another call with files was still being sent, so this one was not: try again shortly (%w)", ctx.Err())
	}
	giveBack := sync.OnceFunc(func() { <-fileSlot })
	timer := time.AfterFunc(fileSlotHold, giveBack)
	return func() {
		timer.Stop()
		giveBack()
	}, nil
}

// send makes the call, with the content of the files args names in place of their paths. An accepted
// call was checked before its operation was claimed (agent.execTool); these are the bytes that leave, so
// the approval is checked on them again.
func (b *bridgedTool) send(ctx context.Context, args map[string]any) (mcp.ToolPayload, error) {
	files, release, err := b.callFiles(ctx, args)
	defer release()
	if err := tools.CheckApprovedFiles(ctx, bindingOf(files), err); err != nil {
		return mcp.ToolPayload{}, mcp.NotSent(err)
	}
	if len(files) == 0 {
		return b.srv.CallTool(ctx, b.name, args)
	}
	filled := fillFiles(args, files)
	// A stdio server that stops reading blocks the SDK's write, which no context ends. A call given up
	// that way may have gone out, so its error is the context's and says nothing else.
	payload, err := mcp.BoundedCall(ctx, func(ctx context.Context) (payload mcp.ToolPayload, err error) {
		defer func() {
			// Here nobody further up would catch it, and the process would end.
			if value := recover(); value != nil {
				panicobs.Record(panicobs.SiteMCPFileSend)
				err = fmt.Errorf("panic: %v", value)
			}
		}()
		return b.srv.CallTool(ctx, b.name, filled)
	}, nil)
	payload.Text = hideContent(payload.Text, files)
	if structured := string(payload.Structured); hideContent(structured, files) != structured {
		payload.Structured = nil // it would reach a view and stay with the message
	}
	return payload, hideErrorContent(err, files)
}

// callFiles reads the files args names out of the caller's box, in the order of the arguments' names
// and lists, without running the call. Any of them that cannot be read refuses them all. It first waits
// for the file slot, which the caller gives back with release once it is done with the files. release
// is never nil, and after an error there is nothing left for it to do.
func (b *bridgedTool) callFiles(ctx context.Context, args map[string]any) ([]callFile, func(), error) {
	nothing := func() {}
	files, err := namedFiles(nil, b.files.Load(), args, nil)
	if err != nil || len(files) == 0 {
		return nil, nothing, err
	}
	if len(files) > maxCallFiles {
		return nil, nothing, fmt.Errorf("a call takes %d files at most: send them in more than one call, or pack them into an archive", maxCallFiles)
	}
	if b.srv.files == nil {
		return nil, nothing, errors.New(noFileSink + ", so a tool that takes a file cannot run here")
	}
	release, err := takeFileSlot(ctx)
	if err != nil {
		return nil, nothing, err
	}
	read := false
	defer func() {
		if !read { // refused, or a panic that somebody further up catches
			release()
		}
	}()
	if err := b.readFiles(ctx, files); err != nil {
		return nil, nothing, err
	}
	read = true
	return files, release, nil
}

func (b *bridgedTool) readFiles(ctx context.Context, files []callFile) error {
	total := 0
	for i := range files {
		part, err := b.srv.files.ReadFile(ctx, files[i].Path)
		if err != nil {
			return fmt.Errorf("%s: %w", files[i].Place, err)
		}
		if total += len(part.Data); total > mcp.MaxFileBytes {
			return tools.WrongFileError(fmt.Sprintf("the files of this call are over %d MB together: send them in more than one call", mcp.MaxFileBytes>>20))
		}
		files[i].Part = part
	}
	return nil
}

// namedFiles appends the file each place of value names. null names none. A value of another shape than
// its place is refused here: a server that forgave it would decode a path as if it were the content.
func namedFiles(files []callFile, places *filePlaces, value any, steps []any) ([]callFile, error) {
	if places == nil || value == nil {
		return files, nil
	}
	var err error
	switch {
	case places.file:
		// Text or not, ReadFile says what a path is.
		path, _ := value.(string)
		return append(files, callFile{Place: placeName(steps), Path: path, steps: slices.Clone(steps)}), nil
	case places.items != nil:
		list, ok := value.([]any)
		if !ok {
			return nil, fmt.Errorf("%s must be a list", placeName(steps))
		}
		for i, item := range list {
			if files, err = namedFiles(files, places.items, item, append(steps, i)); err != nil {
				return nil, err
			}
		}
	default:
		object, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s must be an object", placeName(steps))
		}
		for _, name := range slices.Sorted(maps.Keys(places.properties)) {
			if files, err = namedFiles(files, places.properties[name], object[name], append(steps, name)); err != nil {
				return nil, err
			}
		}
	}
	return files, nil
}

func placeName(steps []any) string {
	var name strings.Builder
	for _, step := range steps {
		if index, ok := step.(int); ok {
			fmt.Fprintf(&name, "[%d]", index)
			continue
		}
		if name.Len() > 0 {
			name.WriteByte('.')
		}
		fmt.Fprint(&name, step)
	}
	return name.String()
}

// fillFiles is args with each file's content, in base64, where its path stood. It is a copy for the
// call alone: args goes on to the transcript and the ledger, which keep the path. Each file's own bytes
// are let go as soon as they are encoded.
func fillFiles(args map[string]any, files []callFile) map[string]any {
	filled := copyContainers(args).(map[string]any)
	for i := range files {
		file := &files[i]
		var at any = filled
		last := len(file.steps) - 1
		for _, step := range file.steps[:last] {
			at = child(at, step)
		}
		content := encodeFile(file.Part.Data)
		file.start, file.Part.Data = content[:min(len(content), contentStartBytes)], nil
		switch step := file.steps[last].(type) {
		case int:
			at.([]any)[step] = content
		case string:
			at.(map[string]any)[step] = content
		}
	}
	return filled
}

// encodeFile writes the base64 straight into the string it returns; EncodeToString holds it twice.
func encodeFile(data []byte) string {
	var out strings.Builder
	out.Grow(base64.StdEncoding.EncodedLen(len(data)))
	encoder := base64.NewEncoder(base64.StdEncoding, &out)
	_, _ = encoder.Write(data) // a strings.Builder never fails
	_ = encoder.Close()
	return out.String()
}

func child(at, step any) any {
	if index, ok := step.(int); ok {
		return at.([]any)[index]
	}
	return at.(map[string]any)[step.(string)]
}

func copyContainers(value any) any {
	switch value := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, item := range value {
			out[key] = copyContainers(item)
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = copyContainers(item)
		}
		return out
	default:
		return value
	}
}

// contentStartBytes is how much of a file's base64 tells it from any other text.
const contentStartBytes = 64

const base64Alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/="

// hideContent names each file where text repeats its content: a server may quote the argument it
// refuses. The start of the content finds it, since a quote can be cut short.
func hideContent(text string, files []callFile) string {
	for _, file := range files {
		if len(file.start) < 16 {
			continue // so short a text could be a word of the server's own
		}
		var out strings.Builder
		for {
			before, after, found := strings.Cut(text, file.start)
			out.WriteString(before)
			if !found {
				break
			}
			out.WriteString("(the content of " + file.Path + ")")
			text = strings.TrimLeft(after, base64Alphabet)
		}
		text = out.String()
	}
	return text
}

// hideErrorContent is hideContent for a failed call. What the typed error keeps of the server's text
// goes into the ledger, so it is cleaned too. The cause under the new error is the SDK's own, with the
// server's words as they came: it is there for errors.Is and errors.As, not to be printed.
func hideErrorContent(err error, files []callFile) error {
	if err == nil {
		return err
	}
	if refused, ok := errors.AsType[*mcp.ToolCallError](err); ok {
		refused.Message, refused.Code = hideContent(refused.Message, files), hideContent(refused.Code, files)
	}
	return &boundedBridgeError{cause: err, message: hideContent(err.Error(), files)}
}
