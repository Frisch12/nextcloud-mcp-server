package main

import (
	"strings"
	"testing"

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

func allTools() []server.ServerTool {
	reg := nextcloud.NewRegistry("", &nextcloud.Config{Instances: map[string]nextcloud.InstanceConfig{}})
	var tools []server.ServerTool
	for _, set := range [][]server.ServerTool{
		notes.Tools(reg), deck.Tools(reg), talk.Tools(reg), search.Tools(reg),
		calendar.Tools(reg), files.Tools(reg), contacts.Tools(reg),
	} {
		tools = append(tools, set...)
	}
	return tools
}

// Every domain tool has to accept an instance argument, otherwise it silently
// pins itself to the default instance and the server stops being multi-tenant.
// The nc_config_* tools are exempt: they manage the instances themselves.
func TestEveryDomainToolAcceptsAnInstance(t *testing.T) {
	for _, st := range allTools() {
		if strings.HasPrefix(st.Tool.Name, "nc_config_") {
			continue
		}
		if _, ok := st.Tool.InputSchema.Properties["instance"]; !ok {
			t.Errorf("%s has no 'instance' parameter", st.Tool.Name)
		}
	}
}

func TestToolNamesAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, st := range allTools() {
		if seen[st.Tool.Name] {
			t.Errorf("duplicate tool name %s", st.Tool.Name)
		}
		seen[st.Tool.Name] = true
	}
}

// Handlers must be wired up — a nil handler only surfaces when a client calls
// the tool.
func TestEveryToolHasAHandler(t *testing.T) {
	for _, st := range allTools() {
		if st.Handler == nil {
			t.Errorf("%s has no handler", st.Tool.Name)
		}
	}
}
