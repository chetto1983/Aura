// Package modules says which of Aura's sellable modules this installation has turned on
// (docs/superpowers/specs/2026-12-27-module-switch-design.md). The answer is computed on every
// read from one row, aura.installation, and never copied into another store: the MCP registry,
// the settings and Compose each have a write path that would turn a module back on.
package modules

import (
	"slices"

	"github.com/chetto1983/aura/internal/mcp"
)

// CRM is the team CRM's module, and the name of its cockpit page.
const CRM = "crm"

// Module is one sellable part of Aura. Everything it names is compiled in: no container name
// comes from a request, a setting or the model.
type Module struct {
	Name string
	// Recipe is the Source of its MCP server (mcp.ManagedServer.Source).
	Recipe string
	// Skill is the built-in skill that teaches the agent its tools.
	Skill string
	// Containers are its Compose containers. The first one serves the module, and the others start
	// once it is healthy.
	Containers []string
}

var all = []Module{
	{
		Name:       CRM,
		Recipe:     mcp.SourceRecipeCRM,
		Skill:      "crm-aura",
		Containers: []string{"aura-crm", "aura-crm-worker", "aura-crm-scheduler"},
	},
}

// All is every module Aura ships.
func All() []Module { return slices.Clone(all) }

// ByName finds a module by its name.
func ByName(name string) (Module, bool) {
	return find(func(m Module) bool { return m.Name == name })
}

func find(match func(Module) bool) (Module, bool) {
	i := slices.IndexFunc(all, match)
	if i < 0 {
		return Module{}, false
	}
	return all[i], true
}
