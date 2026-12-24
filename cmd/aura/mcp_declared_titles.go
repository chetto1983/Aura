package main

import (
	"sync"

	"github.com/chetto1983/aura/internal/agent/mcptools"
)

// mountedMCPServers holds every server mounted in this process, by name, past its unmount: a
// switched-off connector is still shown under the name it declared. A nil one holds nothing.
type mountedMCPServers struct{ hosts sync.Map }

func (m *mountedMCPServers) keep(name string, host *mcptools.MountedServer) {
	if m != nil && host != nil {
		m.hosts.Store(name, host)
	}
}

func (m *mountedMCPServers) forget(name string) {
	if m != nil {
		m.hosts.Delete(name)
	}
}

func (m *mountedMCPServers) declaredTitle(name string) string {
	if m == nil {
		return ""
	}
	host, ok := m.hosts.Load(name)
	if !ok {
		return ""
	}
	return host.(*mcptools.MountedServer).DeclaredTitle()
}
