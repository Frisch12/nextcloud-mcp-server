package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"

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

TOOL LOADING: To keep the initial tool list small, each app's tools are hidden behind a loader tool (nc_notes, nc_deck, nc_talk, nc_calendar, nc_files, nc_contacts, nc_search). Call the loader once per session; its result lists the tools it unlocked, and they become callable immediately (announced via tools/list_changed). Do not guess tool names — read them from the loader description or result.

INSTANCES: Multiple Nextcloud instances can be configured (see nc_config_list_instances). Every domain tool accepts an optional 'instance' parameter; when omitted, the default instance is used — normally you never need to set it.

CONVENTIONS:
- Notes: nc_notes_update requires the current etag — call nc_notes_get first. nc_notes_append needs no etag.
- Calendar/Tasks: 'calendar_name' is the URL slug from nc_calendar_list, not the display name. Task lists are calendars that support VTODO. Dates: 'YYYY-MM-DD' or ISO datetime like '2025-01-15T14:00:00' (server-local time).
- Deck: hierarchy is board > stack > card. Discover IDs via nc_deck_list_boards, then nc_deck_list_stacks, then nc_deck_list_cards.
- Talk: 'token' identifies a conversation; get it from nc_talk_list_conversations.
- Files: paths are relative to the user's files root, e.g. 'Documents/report.md'.
- Contacts: 'addressbook' is the URI slug from nc_contacts_list_addressbooks (usually 'contacts').`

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

	sets := newToolsets()
	srv := server.NewMCPServer("nextcloud", "1.0.0",
		server.WithToolCapabilities(true),
		server.WithInstructions(serverInstructions),
		server.WithToolFilter(sets.filter),
	)

	registerConfigTools(srv, reg)
	registerLoader(srv, sets, reg, "nc_notes", "Nextcloud Notes: create, read, update, append, delete, and search markdown notes.", notes.Tools)
	registerLoader(srv, sets, reg, "nc_deck", "Nextcloud Deck (kanban): boards, stacks, cards, labels, user assignments.", deck.Tools)
	registerLoader(srv, sets, reg, "nc_talk", "Nextcloud Talk (chat): list/create conversations, send/read/delete messages, manage participants.", talk.Tools)
	registerLoader(srv, sets, reg, "nc_search", "Nextcloud unified search: query one or all search providers (files, notes, deck, calendar, contacts, ...).", search.Tools)
	registerLoader(srv, sets, reg, "nc_calendar", "Nextcloud Calendar & Tasks (CalDAV): calendars, events, tasks (VTODO), availability lookup, bulk event ops.", calendar.Tools)
	registerLoader(srv, sets, reg, "nc_files", "Nextcloud Files (WebDAV): list, read, write, mkdir, delete, move, copy, and search files.", files.Tools)
	registerLoader(srv, sets, reg, "nc_contacts", "Nextcloud Contacts (CardDAV): address books and contact CRUD.", contacts.Tools)

	mcpHTTP := server.NewStreamableHTTPServer(srv,
		server.WithEndpointPath("/mcp"),
		server.WithStateful(true),
		// Sessions live in memory, so every restart of this server invalidates
		// the IDs its clients still hold. The default manager answers those with
		// HTTP 404 "Invalid session ID", and neither mcp-remote nor Claude
		// Desktop recovers from that — the connection stays dead until the
		// proxy process itself is restarted.
		server.WithSessionIdManager(&tolerantSessionIdManager{}),
		server.WithHTTPContextFunc(httpContext),
	)

	mux := http.NewServeMux()
	mux.Handle("/mcp", withRPCContext(mcpHTTP))
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})

	addr := fmt.Sprintf("0.0.0.0:%d", port)
	log.Printf("Nextcloud MCP server listening on http://%s", addr)
	log.Printf("  MCP endpoint: POST http://%s/mcp", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func registerLoader(srv *server.MCPServer, sets *toolsets, reg *nextcloud.Registry, name, summary string, tools func(*nextcloud.Registry) []server.ServerTool) {
	// Tool definitions are static; build them once so the loader can enumerate
	// what it unlocks in its description and result.
	toolset := tools(reg)
	names := make([]string, len(toolset))
	lines := make([]string, len(toolset))
	for i, t := range toolset {
		names[i] = t.Tool.Name
		lines[i] = fmt.Sprintf("- %s: %s", t.Tool.Name, t.Tool.Description)
	}
	desc := fmt.Sprintf("%s Call this once per session to load the toolset: %s. The loaded tools appear via tools/list_changed.",
		summary, strings.Join(names, ", "))
	resultText := fmt.Sprintf("%d %s tools loaded:\n%s", len(toolset), name, strings.Join(lines, "\n"))

	sets.register(name, toolset)
	for _, tool := range toolset {
		srv.AddTool(tool.Tool, tool.Handler)
	}

	srv.AddTool(
		mcp.NewTool(name,
			mcp.WithDescription(desc),
			mcp.WithReadOnlyHintAnnotation(false),
			mcp.WithDestructiveHintAnnotation(false),
			mcp.WithOpenWorldHintAnnotation(false),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			sessionID, _ := ctx.Value(ctxKeySessionID).(string)
			revealed := sets.reveal(sessionID, name)
			log.Printf("loader %s: session=%q revealed=%v", name, shortSession(sessionID), revealed)
			if revealed {
				// Only the session that loaded the toolset sees a different
				// listing — telling every client would make other sessions
				// re-fetch a list that did not change for them.
				if err := srv.SendNotificationToSpecificClient(sessionID, "notifications/tools/list_changed", nil); err != nil {
					log.Printf("loader %s: notify session=%q failed: %v", name, shortSession(sessionID), err)
				}
			}
			return mcp.NewToolResultText(resultText), nil
		},
	)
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
