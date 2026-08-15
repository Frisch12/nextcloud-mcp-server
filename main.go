package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"

	// The runtime image is built FROM scratch and carries no zoneinfo database,
	// so the timezone data has to be embedded for time.LoadLocation to work.
	_ "time/tzdata"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"nextcloud-mcp-go/internal/calendar"
	"nextcloud-mcp-go/internal/contacts"
	"nextcloud-mcp-go/internal/deck"
	"nextcloud-mcp-go/internal/files"
	"nextcloud-mcp-go/internal/nextcloud"
	"nextcloud-mcp-go/internal/notes"
	"nextcloud-mcp-go/internal/search"
	"nextcloud-mcp-go/internal/talk"
)

const serverInstructions = `Nextcloud MCP server: exposes Nextcloud apps (Notes, Deck, Talk, Calendar+Tasks, Files, Contacts, unified Search) as MCP tools.

INSTANCES: Multiple Nextcloud instances can be configured (see nc_config_list_instances). Every domain tool accepts an optional 'instance' parameter; when omitted, the default instance is used — normally you never need to set it.

CONVENTIONS:
- Notes: nc_notes_update requires the current etag — call nc_notes_get first. nc_notes_append needs no etag.
- Calendar/Tasks: 'calendar_name' is the URL slug from nc_calendar_list, not the display name. Task lists are calendars that support VTODO. Dates: 'YYYY-MM-DD' or ISO datetime like '2025-01-15T14:00:00' (server-local time).
- Deck: hierarchy is board > stack > card. Discover IDs via nc_deck_list_boards, then nc_deck_list_stacks, then nc_deck_list_cards. Marking a card done is a separate tool (nc_deck_set_card_done), not a field of nc_deck_update_card.
- Talk: 'token' identifies a conversation; get it from nc_talk_list_conversations.
- Files: paths are relative to the user's files root, e.g. 'Documents/report.md'.
- Contacts: 'addressbook' is the URI slug from nc_contacts_list_addressbooks (usually 'contacts').
- Search: the unified search tool is nc_search_query.`

func main() {
	port := 8080
	for i := 1; i < len(os.Args); i++ {
		switch os.Args[i] {
		case "--port":
			if i+1 < len(os.Args) {
				if p, err := strconv.Atoi(os.Args[i+1]); err == nil {
					port = p
				}
				i++
			}
		}
	}

	configPath := nextcloud.DefaultConfigPath()
	cfg, err := nextcloud.LoadConfig(configPath)
	if err != nil {
		log.Fatalf("Failed to load config from %s: %v", configPath, err)
	}

	reg := nextcloud.NewRegistry(configPath, cfg)

	// Every tool is registered and listed unconditionally. The previous design
	// hid domain tools behind per-session loader stubs, but Claude's clients do
	// not keep a stable MCP session: each poll or turn may initialize a fresh
	// session, whose listing then reverted to the short list — the client
	// concluded the loaded tools had vanished. Clients that need a small tool
	// surface defer tools themselves these days (e.g. via tool search).
	srv := server.NewMCPServer("nextcloud", "1.0.0",
		server.WithToolCapabilities(false),
		server.WithInstructions(serverInstructions),
	)

	registerConfigTools(srv, reg)
	srv.AddTools(domainTools(reg)...)

	mcpHTTP := server.NewStreamableHTTPServer(srv,
		server.WithEndpointPath("/mcp"),
		server.WithStateful(true),
		// Sessions live in memory, so every restart of this server invalidates
		// the IDs its clients still hold. The default manager answers those with
		// HTTP 404 "Invalid session ID", and neither mcp-remote nor Claude
		// Desktop recovers from that — the connection stays dead until the
		// proxy process itself is restarted.
		server.WithSessionIdManager(&tolerantSessionIdManager{}),
	)

	mux := http.NewServeMux()
	mux.Handle("/mcp", mcpHTTP)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})

	addr := fmt.Sprintf("0.0.0.0:%d", port)
	log.Printf("Nextcloud MCP server listening on http://%s", addr)
	log.Printf("  MCP endpoint: POST http://%s/mcp", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

// domainTools is the single list of everything the server exposes besides the
// config tools. Tests assert against this same function, so a domain that is
// added here cannot be missing from the server, and one that is forgotten here
// cannot pass the tests.
func domainTools(reg *nextcloud.Registry) []server.ServerTool {
	var tools []server.ServerTool
	for _, set := range [][]server.ServerTool{
		notes.Tools(reg),
		deck.Tools(reg),
		talk.Tools(reg),
		search.Tools(reg),
		calendar.Tools(reg),
		files.Tools(reg),
		contacts.Tools(reg),
	} {
		tools = append(tools, set...)
	}
	return tools
}

func registerConfigTools(srv *server.MCPServer, reg *nextcloud.Registry) {
	srv.AddTool(
		mcp.NewTool("nc_config_add_instance",
			mcp.WithDescription("Add or update a Nextcloud instance"),
			mcp.WithReadOnlyHintAnnotation(false),
			mcp.WithDestructiveHintAnnotation(false),
			mcp.WithOpenWorldHintAnnotation(false),
			mcp.WithString("name", mcp.Description("Instance name"), mcp.Required()),
			mcp.WithString("host", mcp.Description("Nextcloud URL"), mcp.Required()),
			mcp.WithString("username", mcp.Description("Username"), mcp.Required()),
			mcp.WithString("password", mcp.Description("App password"), mcp.Required()),
			mcp.WithBoolean("insecure", mcp.Description("Skip TLS verification")),
			mcp.WithString("timezone", mcp.Description("IANA timezone for calendar times, e.g. 'Europe/Berlin' (default: $TZ, else UTC)")),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			name := req.GetString("name", "")
			inst := nextcloud.InstanceConfig{
				Host:     req.GetString("host", ""),
				Username: req.GetString("username", ""),
				Password: req.GetString("password", ""),
				Timezone: req.GetString("timezone", ""),
			}
			if v, ok := req.GetArguments()["insecure"].(bool); ok {
				inst.Insecure = v
			}
			if err := reg.AddInstance(name, inst); err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf("Instance %q added (host: %s, user: %s)", name, inst.Host, inst.Username)), nil
		},
	)

	srv.AddTool(
		mcp.NewTool("nc_config_remove_instance",
			mcp.WithDescription("Remove a Nextcloud instance"),
			mcp.WithReadOnlyHintAnnotation(false),
			mcp.WithDestructiveHintAnnotation(true),
			mcp.WithOpenWorldHintAnnotation(false),
			mcp.WithString("name", mcp.Description("Instance name"), mcp.Required()),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			name := req.GetString("name", "")
			if err := reg.RemoveInstance(name); err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf("Instance %q removed", name)), nil
		},
	)

	srv.AddTool(
		mcp.NewTool("nc_config_list_instances",
			mcp.WithDescription("List configured instances (* = default)"),
			mcp.WithReadOnlyHintAnnotation(true),
			mcp.WithDestructiveHintAnnotation(false),
			mcp.WithOpenWorldHintAnnotation(false),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return mcp.NewToolResultText(reg.ListInstances()), nil
		},
	)

	srv.AddTool(
		mcp.NewTool("nc_config_set_default",
			mcp.WithDescription("Set the default instance"),
			mcp.WithReadOnlyHintAnnotation(false),
			mcp.WithDestructiveHintAnnotation(false),
			mcp.WithOpenWorldHintAnnotation(false),
			mcp.WithString("name", mcp.Description("Instance name"), mcp.Required()),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			name := req.GetString("name", "")
			if err := reg.SetDefault(name); err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf("Default instance set to %q", name)), nil
		},
	)
}
