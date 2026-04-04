package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

const searchAPI = "/ocs/v2.php/search/providers"

func registerSearchTools(srv *server.MCPServer, reg *Registry) {
	ip := mcp.WithString("instance", mcp.Description("Nextcloud instance name (optional, uses default if omitted)"))

	srv.AddTool(
		mcp.NewTool("nc_search_providers",
			mcp.WithDescription("List available search providers on the Nextcloud instance. Useful to discover what can be searched (files, notes, calendar, deck, fulltextsearch, etc.)"),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			data, _, err := nc.doOCS("GET", searchAPI, nil)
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
		},
	)

	srv.AddTool(
		mcp.NewTool("nc_search",
			mcp.WithDescription("Search a specific provider (e.g., 'files', 'fulltextsearch', 'notes', 'deck', 'calendar_event', 'contacts'). Search runs server-side — no documents are downloaded. If Fulltextsearch is installed, file content is searched too."),
			mcp.WithString("provider", mcp.Description("Search provider ID (use nc_search_providers to list available ones)"), mcp.Required()),
			mcp.WithString("query", mcp.Description("Search query"), mcp.Required()),
			mcp.WithString("cursor", mcp.Description("Pagination cursor from previous results")),
			mcp.WithString("limit", mcp.Description("Max results (default 20)")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			provider := req.GetString("provider", "")
			query := req.GetString("query", "")
			limit := req.GetString("limit", "20")
			path := fmt.Sprintf("%s/%s/search?term=%s&limit=%s", searchAPI, provider, query, limit)
			if cursor := req.GetString("cursor", ""); cursor != "" {
				path += "&cursor=" + cursor
			}
			data, _, err := nc.doOCS("GET", path, nil)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			var result map[string]any
			json.Unmarshal(data, &result)
			out, _ := json.MarshalIndent(result, "", "  ")
			return mcp.NewToolResultText(string(out)), nil
		},
	)

	srv.AddTool(
		mcp.NewTool("nc_search_all",
			mcp.WithDescription("Search across all available providers at once. Results are grouped by provider. Runs entirely server-side."),
			mcp.WithString("query", mcp.Description("Search query"), mcp.Required()),
			mcp.WithString("limit", mcp.Description("Max results per provider (default 5)")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			query := req.GetString("query", "")
			limit := req.GetString("limit", "5")

			// First get available providers
			provData, _, err := nc.doOCS("GET", searchAPI, nil)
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
				path := fmt.Sprintf("%s/%s/search?term=%s&limit=%s", searchAPI, pid, query, limit)
				data, _, err := nc.doOCS("GET", path, nil)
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
		},
	)
}
