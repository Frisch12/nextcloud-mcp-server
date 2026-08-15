package files

import (
	"context"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"

	"nextcloud-mcp-go/internal/nextcloud"
)

// testService builds a service against a registry whose instance is never
// contacted: argument validation has to reject bad input before any request
// goes out.
func testService(t *testing.T) *service {
	t.Helper()
	cfg := &nextcloud.Config{
		DefaultInstance: "test",
		Instances:       map[string]nextcloud.InstanceConfig{"test": {Host: "http://127.0.0.1:1"}},
	}
	return &service{reg: nextcloud.NewRegistry("", cfg)}
}

func callTool(t *testing.T, h func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error), args map[string]any) *mcp.CallToolResult {
	t.Helper()
	req := mcp.CallToolRequest{}
	req.Params.Arguments = args
	res, err := h(context.Background(), req)
	if err != nil {
		t.Fatalf("handler returned err: %v", err)
	}
	return res
}

// Paths are pasted into the path of an authenticated WebDAV request, so a value
// climbing out of the files root has to be rejected before anything goes out.
func TestBulkFilesRejectsBadArguments(t *testing.T) {
	s := testService(t)

	cases := []struct {
		name string
		args map[string]any
	}{
		{"unknown action", map[string]any{"action": "shred", "paths": []any{"a.md"}}},
		{"no paths", map[string]any{"action": "delete"}},
		{"empty paths", map[string]any{"action": "delete", "paths": []any{}}},
		{"traversal", map[string]any{"action": "delete", "paths": []any{"../../etc/passwd"}}},
		{"traversal in the middle", map[string]any{"action": "delete", "paths": []any{"Documents/../../secret"}}},
		{"move without destination", map[string]any{"action": "move", "paths": []any{"a.md"}}},
		{"destination traversal", map[string]any{"action": "copy", "paths": []any{"a.md"}, "destination_dir": "../elsewhere"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if res := callTool(t, s.bulkFiles, tc.args); !res.IsError {
				t.Error("bad arguments were accepted instead of rejected")
			}
		})
	}
}

// A file name that merely contains dots is not a traversal. Valid arguments get
// past validation and into the loop, whose per-file failures land in the report
// instead of failing the whole call.
func TestBulkFilesAcceptsHarmlessDots(t *testing.T) {
	res := callTool(t, testService(t).bulkFiles, map[string]any{
		"action": "delete", "paths": []any{"Documents/report..md"},
	})

	if res.IsError {
		t.Errorf("a harmless file name was rejected: %s", errorText(t, res))
	}
}

func errorText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) == 0 {
		t.Fatal("error result carries no content")
	}
	tc, ok := res.Content[0].(mcp.TextContent)
	if !ok {
		t.Fatalf("result content is %T, want mcp.TextContent", res.Content[0])
	}
	return tc.Text
}
