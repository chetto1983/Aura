package mcptools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
)

// bridge_file_binding.go ties an approval to the files of its call (tools.FileBinder).

// BindFiles implements tools.FileBinder. The file slot is given back before it returns: a card waits
// for hours.
func (b *bridgedTool) BindFiles(ctx context.Context, raw json.RawMessage) (tools.CallFiles, error) {
	args, err := b.decodeArgs(raw)
	if err != nil {
		return tools.CallFiles{}, err
	}
	files, release, err := b.callFiles(ctx, args)
	if err != nil {
		return tools.CallFiles{}, err
	}
	defer release()
	var bound tools.CallFiles
	for _, file := range files {
		// The first step is the argument: a call's arguments are an object.
		bound.Files = append(bound.Files, approvaltext.NewCardFile(fmt.Sprint(file.steps[0]), file.Part.Name, file.Part.Data))
		bound.Places = append(bound.Places, file.steps)
	}
	bound.Binding = bindingOf(files)
	return bound, nil
}

// ReadCallFile implements tools.FileBinder. It takes no file slot, which a slow send can hold for
// minutes: a picture that waited for it would leave every card blank meanwhile.
func (b *bridgedTool) ReadCallFile(ctx context.Context, raw json.RawMessage, n int) ([]byte, error) {
	args, err := b.decodeArgs(raw)
	if err != nil {
		return nil, err
	}
	files, err := namedFiles(nil, b.files.Load(), args, nil)
	if err != nil {
		return nil, err
	}
	if n < 0 || n >= len(files) {
		return nil, tools.WrongFileError("the call names no such file")
	}
	if b.srv.files == nil {
		return nil, errNoFileSink
	}
	if err := b.readFiles(ctx, files[n:n+1]); err != nil {
		return nil, err
	}
	return files[n].Part.Data, nil
}

// bindingOf is one digest over each file's place, path and content, "" for no file.
func bindingOf(files []callFile) string {
	if len(files) == 0 {
		return ""
	}
	parts := make([][3]string, len(files))
	for i, file := range files {
		parts[i] = [3]string{file.Place, file.Path, approvaltext.FileDigest(file.Part.Data)}
	}
	raw, _ := json.Marshal(parts) // strings always encode
	return approvaltext.FileDigest(raw)
}
