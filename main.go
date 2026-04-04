package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"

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

	srv := server.NewMCPServer("nextcloud", "1.0.0",
		server.WithToolCapabilities(true),
	)

	registerConfigTools(srv, reg)
	registerLoader(srv, reg, "nc_notes", "Notes: CRUD, search, append. Call to load tools.", notes.Tools)
	registerLoader(srv, reg, "nc_deck", "Deck: boards, stacks, cards, labels. Call to load tools.", deck.Tools)
	registerLoader(srv, reg, "nc_talk", "Talk: conversations, messages. Call to load tools.", talk.Tools)
	registerLoader(srv, reg, "nc_search", "Unified search across providers. Call to load tools.", search.Tools)
	registerLoader(srv, reg, "nc_calendar", "Calendar: events, availability, bulk ops. Call to load tools.", calendar.Tools)
	registerLoader(srv, reg, "nc_files", "Files: WebDAV read/write/search/move/copy. Call to load tools.", files.Tools)
	registerLoader(srv, reg, "nc_contacts", "Contacts: address books, vCard CRUD. Call to load tools.", contacts.Tools)

	mcpHTTP := server.NewStreamableHTTPServer(srv,
		server.WithEndpointPath("/mcp"),
		server.WithStateful(true),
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

func registerLoader(srv *server.MCPServer, reg *nextcloud.Registry, name, desc string, tools func(*nextcloud.Registry) []server.ServerTool) {
	srv.AddTool(
		mcp.NewTool(name,
			mcp.WithDescription(desc),
			mcp.WithReadOnlyHintAnnotation(false),
			mcp.WithDestructiveHintAnnotation(false),
			mcp.WithOpenWorldHintAnnotation(false),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			session := server.ClientSessionFromContext(ctx)
			if session == nil {
				return mcp.NewToolResultError("no active session — use a stateful MCP connection"), nil
			}
			sessionID := session.SessionID()
			if err := srv.AddSessionTools(sessionID, tools(reg)...); err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Failed to load tools: %v", err)), nil
			}
			srv.DeleteSessionTools(sessionID, name)
			return mcp.NewToolResultText(fmt.Sprintf("%s tools loaded.", name)), nil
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
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			name := req.GetString("name", "")
			inst := nextcloud.InstanceConfig{
				Host:     req.GetString("host", ""),
				Username: req.GetString("username", ""),
				Password: req.GetString("password", ""),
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
