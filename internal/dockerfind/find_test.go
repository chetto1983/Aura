package dockerfind

import (
	"context"
	"errors"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

type fakeLister struct {
	items []container.Summary
	err   error
	got   client.ContainerListOptions
}

func (f *fakeLister) ContainerList(_ context.Context, options client.ContainerListOptions) (client.ContainerListResult, error) {
	f.got = options
	return client.ContainerListResult{Items: f.items}, f.err
}

func TestFindByNameExactMatch(t *testing.T) {
	boom := errors.New("Cannot connect to the Docker daemon")
	for _, tc := range []struct {
		name    string
		items   []container.Summary
		err     error
		wantID  string
		wantErr error
	}{
		{name: "exact name", items: []container.Summary{{ID: "abc", Names: []string{"/aura-stt"}}}, wantID: "abc"},
		{name: "a prefix-only match is ignored", items: []container.Summary{{ID: "def", Names: []string{"/aura-stt-old"}}}},
		{name: "none", items: nil},
		{name: "a lister error is returned", err: boom, wantErr: boom},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lister := &fakeLister{items: tc.items, err: tc.err}
			id, err := FindByName(context.Background(), lister, "aura-stt")
			if id != tc.wantID || !errors.Is(err, tc.wantErr) {
				t.Fatalf("FindByName = %q, %v; want %q, %v", id, err, tc.wantID, tc.wantErr)
			}
			if !lister.got.All {
				t.Fatal("the list must include stopped containers")
			}
			if _, ok := lister.got.Filters["name"]["^/aura-stt$"]; !ok {
				t.Fatalf("filters = %v, want the anchored name filter", lister.got.Filters)
			}
		})
	}
}
