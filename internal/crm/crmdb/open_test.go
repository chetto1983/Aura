package crmdb_test

import (
	"testing"

	"github.com/chetto1983/aura/internal/crm/crmdb"
)

// Nothing is dialled: a pool connects when it is first asked for something.
func TestOpenKeepsTenConnectionsAtLeast(t *testing.T) {
	for address, want := range map[string]struct {
		least, most int32
		timeout     string
	}{
		"postgres://u@127.0.0.1:1/crm":                                        {10, 1 << 16, "10s"},
		"postgres://u@127.0.0.1:1/crm?pool_max_conns=3":                       {3, 3, "10s"},
		"postgres://u@127.0.0.1:1/crm?pool_max_conns=64&statement_timeout=2s": {64, 64, "2s"},
		"host=127.0.0.1 port=1 user=u dbname=crm pool_max_conns=4":            {4, 4, "10s"},
		"host=127.0.0.1 port=1 user=u dbname=crm statement_timeout=0":         {10, 1 << 16, "0"},
	} {
		pool, err := crmdb.Open(t.Context(), address)
		if err != nil {
			t.Fatalf("%s: %v", address, err)
		}
		config := pool.Config()
		pool.Close()
		if config.MaxConns < want.least || config.MaxConns > want.most {
			t.Errorf("%s: %d connections", address, config.MaxConns)
		}
		if got := config.ConnConfig.RuntimeParams["statement_timeout"]; got != want.timeout {
			t.Errorf("%s: statement_timeout %q", address, got)
		}
	}
}
