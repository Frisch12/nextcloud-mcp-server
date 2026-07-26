package search

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"nextcloud-mcp-go/internal/nextcloud"
)

const searchAPI = "/ocs/v2.php/search/providers"

type service struct {
	reg *nextcloud.Registry
}

func (s *service) listProviders(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	data, _, err := nc.DoOCS("GET", searchAPI, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	var providers []map[string]any
	json.Unmarshal(data, &providers)
	compact := make([]map[string]any, len(providers))
	for i, p := range providers {
		compact[i] = map[string]any{"id": p["id"], "name": p["name"]}
	}
	out, _ := json.MarshalIndent(compact, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) search(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	provider := req.GetString("provider", "")
	query := req.GetString("query", "")
	limit := req.GetString("limit", "20")
	path := fmt.Sprintf("%s/%s/search?term=%s&limit=%s", searchAPI, url.PathEscape(provider), url.QueryEscape(query), url.QueryEscape(limit))
	if cursor := req.GetString("cursor", ""); cursor != "" {
		path += "&cursor=" + url.QueryEscape(cursor)
	}
	data, _, err := nc.DoOCS("GET", path, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	var result map[string]any
	json.Unmarshal(data, &result)
	out, _ := json.MarshalIndent(result, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) searchAll(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	query := req.GetString("query", "")
	limit := req.GetString("limit", "5")

	provData, _, err := nc.DoOCS("GET", searchAPI, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	var providers []map[string]any
	json.Unmarshal(provData, &providers)

	results := map[string]any{}
	for _, p := range providers {
		pid, _ := p["id"].(string)
		if pid == "" {
			continue
		}
		path := fmt.Sprintf("%s/%s/search?term=%s&limit=%s", searchAPI, url.PathEscape(pid), url.QueryEscape(query), url.QueryEscape(limit))
		data, _, err := nc.DoOCS("GET", path, nil)
		if err != nil {
			results[pid] = map[string]string{"error": err.Error()}
			continue
		}
		var result map[string]any
		json.Unmarshal(data, &result)
		if entries, ok := result["entries"]; ok {
			results[pid] = entries
		}
	}

	out, _ := json.MarshalIndent(results, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func Tools(reg *nextcloud.Registry) []server.ServerTool {
	s := &service{reg: reg}
	ip := mcp.WithString("instance", mcp.Description("Nextcloud instance name (optional, defaults to the default instance)"))

	return []server.ServerTool{
		{
			Tool: mcp.NewTool("nc_search_providers",
				mcp.WithDescription("List available search providers on the Nextcloud instance"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				ip,
			),
			Handler: s.listProviders,
		},
		{
			// Must not be called "nc_search": that is the loader stub's name,
			// and the loader unregisters its own name after loading — which
			// would delete this tool right after adding it.
			Tool: mcp.NewTool("nc_search_query",
				mcp.WithDescription("Search a specific provider (e.g. files, notes, deck, calendar_event, contacts)"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("provider", mcp.Description("Search provider ID (use nc_search_providers to list)"), mcp.Required()),
				mcp.WithString("query", mcp.Description("Search query"), mcp.Required()),
				mcp.WithString("cursor", mcp.Description("Pagination cursor from previous results")),
				mcp.WithString("limit", mcp.Description("Max results (default 20)")),
				ip,
			),
			Handler: s.search,
		},
		{
			Tool: mcp.NewTool("nc_search_all",
				mcp.WithDescription("Search across all available providers at once, results grouped by provider"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("query", mcp.Description("Search query"), mcp.Required()),
				mcp.WithString("limit", mcp.Description("Max results per provider (default 5)")),
				ip,
			),
			Handler: s.searchAll,
		},
	}
}
