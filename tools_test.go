package main

import (
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/server"

	"nextcloud-mcp-go/internal/nextcloud"
)

// allTools goes through the same function main uses to register them, so a
// domain missing from the server cannot pass these tests.
func allTools() []server.ServerTool {
	reg := nextcloud.NewRegistry("", &nextcloud.Config{Instances: map[string]nextcloud.InstanceConfig{}})
	return domainTools(reg)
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
