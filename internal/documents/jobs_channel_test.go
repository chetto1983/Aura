package documents

import (
	"os"
	"strings"
	"testing"
)

// The triggers of migration 0198 name the channel in SQL; the listener names it here.
func TestTheTriggersNotifyTheChannelTheWorkersListenOn(t *testing.T) {
	raw, err := os.ReadFile("../db/migrations/0198_ingestion_jobs_notify.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if want := "pg_notify('" + IngestionJobsChannel + "'"; !strings.Contains(string(raw), want) {
		t.Fatalf("migration 0198 does not send %s", want)
	}
}
