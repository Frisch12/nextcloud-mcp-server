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

	configPath := defaultConfigPath()
	cfg, err := LoadConfig(configPath)
	if err != nil {
		log.Fatalf("Failed to load config from %s: %v", configPath, err)
	}

	reg := NewRegistry(configPath, cfg)

	srv := server.NewMCPServer("nextcloud", "1.0.0")
	registerConfigTools(srv, reg)
	registerNotesTools(srv, reg)
	registerDeckTools(srv, reg)
	registerTalkTools(srv, reg)
	registerSearchTools(srv, reg)
	registerCalendarTools(srv, reg)
	registerTasksTools(srv, reg)
	registerFilesTools(srv, reg)
	registerContactsTools(srv, reg)

	mcpHTTP := server.NewStreamableHTTPServer(srv,
		server.WithEndpointPath("/mcp"),
		server.WithStateful(false),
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

func registerConfigTools(srv *server.MCPServer, reg *Registry) {
	srv.AddTool(
		mcp.NewTool("nc_config_add_instance",
			mcp.WithDescription("Add or update a Nextcloud instance configuration"),
			mcp.WithString("name", mcp.Description("Instance name (e.g., 'home', 'work')"), mcp.Required()),
			mcp.WithString("host", mcp.Description("Nextcloud URL (e.g., 'https://cloud.example.com')"), mcp.Required()),
			mcp.WithString("username", mcp.Description("Username"), mcp.Required()),
			mcp.WithString("password", mcp.Description("App password"), mcp.Required()),
			mcp.WithBoolean("insecure", mcp.Description("Skip TLS certificate verification (for self-signed certs)")),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			name := req.GetString("name", "")
			inst := InstanceConfig{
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
			mcp.WithDescription("Remove a Nextcloud instance configuration"),
			mcp.WithString("name", mcp.Description("Instance name to remove"), mcp.Required()),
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
			mcp.WithDescription("List all configured Nextcloud instances. Default instance is marked with *"),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return mcp.NewToolResultText(reg.ListInstances()), nil
		},
	)

	srv.AddTool(
		mcp.NewTool("nc_config_set_default",
			mcp.WithDescription("Set the default Nextcloud instance"),
			mcp.WithString("name", mcp.Description("Instance name to set as default"), mcp.Required()),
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
