package main

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
)

func TestBindMailFollowNeedsADatabase(t *testing.T) {
	tool := &tools.MailFollowTool{}
	bindMailFollowTool(tool, &chatEnv{})
	if tool.Store != nil || tool.Mail != nil || tool.Zone != nil {
		t.Fatalf("bound without a database: %+v", tool)
	}
	bindMailFollowTool(tool, &chatEnv{pool: &pgxpool.Pool{}, cfg: &config.Config{}})
	if tool.Store == nil || tool.Mail == nil || tool.Zone == nil {
		t.Fatalf("not bound: %+v", tool)
	}
}

func TestMailFollowIsRegisteredWithoutADatabase(t *testing.T) {
	reg, handles := buildBaseRegistryWithHandles(config.LoadDB(), nil, nil)
	if _, ok := reg.Get("mail_follow"); !ok || handles.MailFollow == nil {
		t.Fatal("mail_follow must be listed, and its handle kept for serve boot")
	}
}
