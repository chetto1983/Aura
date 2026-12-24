package usersandbox

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/identityctx"
)

// boxDaemon answers the two reads a state question makes and records every request, so a test can
// prove nothing else reached the daemon.
type boxDaemon struct {
	list, inspect         string
	listCode, inspectCode int
	requests              []string
}

func (d *boxDaemon) do(req *http.Request) (*http.Response, error) {
	d.requests = append(d.requests, req.Method+" "+req.URL.Path+"?"+req.URL.RawQuery)
	if strings.HasSuffix(req.URL.Path, "/containers/json") {
		return dockerJSONResponse(d.listCode, d.list), nil
	}
	return dockerJSONResponse(d.inspectCode, d.inspect), nil
}

func (d *boxDaemon) router(t *testing.T) *SandboxRouter {
	if d.listCode == 0 {
		d.listCode = http.StatusOK
	}
	if d.inspectCode == 0 {
		d.inspectCode = http.StatusOK
	}
	return NewSandboxRouter(NewDockerBackend(newFakeDockerClient(t, d.do), "img", Resources{}), config.SandboxConfig{})
}

func TestBoxStateReadsOnly(t *testing.T) {
	const found = `[{"Id":"c1","Names":["/aura-box-ada"]}]`
	for name, tc := range map[string]struct {
		daemon   boxDaemon
		want     BoxState
		wantErr  bool
		requests int
	}{
		"running":    {daemon: boxDaemon{list: found, inspect: `{"State":{"Status":"running","Running":true}}`}, want: BoxRunning, requests: 2},
		"restarting": {daemon: boxDaemon{list: found, inspect: `{"State":{"Status":"restarting","Running":true,"Restarting":true}}`}, want: BoxStarting, requests: 2},
		"exited":     {daemon: boxDaemon{list: found, inspect: `{"State":{"Status":"exited"}}`}, want: BoxStopped, requests: 2},
		"created":    {daemon: boxDaemon{list: found, inspect: `{"State":{"Status":"created"}}`}, want: BoxStopped, requests: 2},
		"paused":     {daemon: boxDaemon{list: found, inspect: `{"State":{"Status":"paused","Running":true,"Paused":true}}`}, want: BoxStopped, requests: 2},
		"no state":   {daemon: boxDaemon{list: found, inspect: `{}`}, want: BoxStopped, requests: 2},
		"absent":     {daemon: boxDaemon{list: `[]`}, want: BoxStopped, requests: 1},
		"gone before inspect": {daemon: boxDaemon{list: found, inspect: `{"message":"no such container"}`, inspectCode: 404},
			want: BoxStopped, requests: 2},
		"docker list error":    {daemon: boxDaemon{list: `{"message":"boom"}`, listCode: 500}, wantErr: true, requests: 1},
		"docker inspect error": {daemon: boxDaemon{list: found, inspect: `{"message":"boom"}`, inspectCode: 500}, wantErr: true, requests: 2},
	} {
		t.Run(name, func(t *testing.T) {
			d := tc.daemon
			got, err := d.router(t).BoxState(identityctx.WithIdentityID(context.Background(), "ada"), Shell)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("BoxState = %q, %v; want %q, error %v", got, err, tc.want, tc.wantErr)
			}
			for _, req := range d.requests {
				if !strings.HasPrefix(req, "GET ") || !strings.Contains(req, "/containers/") {
					t.Errorf("a look at a box sent %q: only list and inspect are allowed", req)
				}
			}
			if len(d.requests) != tc.requests {
				t.Errorf("requests = %v, want %d", d.requests, tc.requests)
			}
		})
	}
}

func TestBoxStateAsksAboutTheCallersBoxOfThatKind(t *testing.T) {
	for kind, box := range map[BoxKind]string{Shell: "aura-box-ada", Browser: "aura-browser-ada"} {
		d := boxDaemon{list: `[{"Id":"c1","Names":["/` + box + `"]}]`, inspect: `{"State":{"Running":true}}`}
		r := d.router(t)
		got, err := r.BoxState(identityctx.WithIdentityID(context.Background(), "ada"), kind)
		if err != nil || got != BoxRunning {
			t.Fatalf("%s: BoxState = %q, %v", box, got, err)
		}
		if !slices.ContainsFunc(d.requests, func(req string) bool { return strings.Contains(req, box) }) {
			t.Errorf("requests = %v, want the list filtered on %s", d.requests, box)
		}
		if len(r.lastUsed) != 0 {
			t.Errorf("a look counted as a use: %v", r.lastUsed)
		}
	}
}

func TestBoxStateRefusesWithoutABackend(t *testing.T) {
	for name, r := range map[string]*SandboxRouter{
		"nil router": nil,
		"no backend": NewSandboxRouter(nil, config.SandboxConfig{}),
	} {
		if got, err := r.BoxState(context.Background(), Shell); err == nil || got != "" {
			t.Errorf("%s: BoxState = %q, %v; want a refusal", name, got, err)
		}
	}
}
