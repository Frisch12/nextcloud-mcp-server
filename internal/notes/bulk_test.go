package notes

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

func TestBulkNotesRejectsBadArguments(t *testing.T) {
	s := testService(t)

	cases := []struct {
		name string
		args map[string]any
	}{
		{"unknown action", map[string]any{"action": "shred", "note_ids": "12"}},
		{"no note ids", map[string]any{"action": "delete"}},
		{"hostile note id", map[string]any{"action": "delete", "note_ids": "12/../../../ocs/v2.php/cloud/users"}},
		{"update without fields", map[string]any{"action": "update", "note_ids": "12"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if res := callTool(t, s.bulkNotes, tc.args); !res.IsError {
				t.Error("bad arguments were accepted instead of rejected")
			}
		})
	}
}

// An empty category is a real request — it moves notes back to uncategorised —
// so it has to count as a field rather than as "nothing to do".
func TestBulkNotesAcceptsAnEmptyCategory(t *testing.T) {
	res := callTool(t, testService(t).bulkNotes, map[string]any{
		"action": "update", "note_ids": "12", "category": "",
	})

	if res.IsError {
		t.Errorf("clearing the category was rejected: %s", errorText(t, res))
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
