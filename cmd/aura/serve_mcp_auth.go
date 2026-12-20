package main

import "log/slog"

// mcpAuth is the process's one MCP authorization service, built on first use by the AG-UI wiring
// and closed with the chat. Nil is not a failure (newMCPAuthService).
func (c *chatEnv) mcpAuth() *mcpAuthService {
	if c.mcpAuthBuilt {
		return c.mcpAuthSvc
	}
	c.mcpAuthBuilt = true
	service, err := newMCPAuthService(c.cfg, c.pool, slog.Default())
	if err != nil {
		slog.Warn("mcp authorization unavailable", "error", err)
		return nil
	}
	c.mcpAuthSvc = service
	return service
}
