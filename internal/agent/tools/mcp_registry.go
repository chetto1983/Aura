package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The official MCP registry (registry.modelcontextprotocol.io, API v0). Its entries are
// third-party server.json documents: everything read from it is data, never instruction.
const (
	officialRegistryURL = "https://registry.modelcontextprotocol.io"
	// registryTimeout is web_fetch's default deadline (AURA_WEB_FETCH_TIMEOUT_SEC).
	registryTimeout  = 10 * time.Second
	registryMaxBytes = 2 << 20
)

// RegistrySearcher looks servers up in an MCP registry.
type RegistrySearcher interface {
	Search(ctx context.Context, query string, limit int) ([]RegistryServer, error)
}

// RegistryServer is one registry entry, as much of server.json as an install needs.
type RegistryServer struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Version     string            `json:"version"`
	WebsiteURL  string            `json:"websiteUrl"`
	Remotes     []RegistryRemote  `json:"remotes"`
	Packages    []RegistryPackage `json:"packages"`
}

// RegistryRemote is a hosted endpoint of a server.
type RegistryRemote struct {
	Type    string          `json:"type"`
	URL     string          `json:"url"`
	Headers []RegistryInput `json:"headers"`
}

// RegistryPackage is a package that runs the server locally.
type RegistryPackage struct {
	RegistryType         string          `json:"registryType"`
	Identifier           string          `json:"identifier"`
	Version              string          `json:"version"`
	RuntimeHint          string          `json:"runtimeHint"`
	EnvironmentVariables []RegistryInput `json:"environmentVariables"`
}

// RegistryInput is a header or an environment variable a server needs.
type RegistryInput struct {
	Name       string `json:"name"`
	IsRequired bool   `json:"isRequired"`
	IsSecret   bool   `json:"isSecret"`
}

type registryClient struct {
	base   string
	client *http.Client
}

// NewRegistryClient searches the registry at baseURL with a copy of httpClient that follows no
// redirect: the registry answers its own URL, so a redirect is an error, not a new destination.
func NewRegistryClient(baseURL string, httpClient *http.Client) RegistrySearcher {
	client := *httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return registryClient{base: strings.TrimRight(baseURL, "/"), client: &client}
}

func (c registryClient) Search(ctx context.Context, query string, limit int) ([]RegistryServer, error) {
	ctx, cancel := context.WithTimeout(ctx, registryTimeout)
	defer cancel()
	q := url.Values{"search": {query}, "limit": {strconv.Itoa(limit)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/v0/servers?"+q.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("MCP registry: %w", err)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("MCP registry: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("MCP registry answered HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, registryMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("MCP registry: read the answer: %w", err)
	}
	if len(body) > registryMaxBytes {
		return nil, fmt.Errorf("MCP registry: the answer is larger than %d bytes", registryMaxBytes)
	}
	var page struct {
		Servers []struct {
			Server RegistryServer `json:"server"`
		} `json:"servers"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, fmt.Errorf("MCP registry: decode the answer: %w", err)
	}
	servers := make([]RegistryServer, 0, len(page.Servers))
	for _, entry := range page.Servers {
		servers = append(servers, entry.Server)
	}
	return servers, nil
}
