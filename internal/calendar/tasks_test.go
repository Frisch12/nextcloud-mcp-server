package calendar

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

// The calendar name and the task UID both land in the path of an authenticated
// CalDAV request, so neither may carry a separator.
func TestBulkTasksRejectsBadArguments(t *testing.T) {
	s := testService(t)

	cases := []struct {
		name string
		args map[string]any
	}{
		{"unknown action", map[string]any{"action": "archive", "calendar_name": "personal", "task_uids": "abc"}},
		{"no calendar", map[string]any{"action": "delete", "task_uids": "abc"}},
		{"hostile calendar", map[string]any{"action": "delete", "calendar_name": "../../addressbooks", "task_uids": "abc"}},
		{"no uids", map[string]any{"action": "delete", "calendar_name": "personal"}},
		{"hostile uid", map[string]any{"action": "delete", "calendar_name": "personal", "task_uids": []any{"abc", "../../../secret"}}},
		{"update without fields", map[string]any{"action": "update", "calendar_name": "personal", "task_uids": "abc"}},
		{"summary alone is not a bulk update", map[string]any{"action": "update", "calendar_name": "personal", "task_uids": "abc", "summary": "same title for all"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if res := callTool(t, s.bulkTasks, tc.args); !res.IsError {
				t.Error("bad arguments were accepted instead of rejected")
			}
		})
	}
}

// Completing a task carries more than the status: Nextcloud's task list reads
// PERCENT-COMPLETE and COMPLETED as well.
func TestTaskUpdatesExpandsCompleted(t *testing.T) {
	nc, err := testService(t).reg.GetClient("")
	if err != nil {
		t.Fatalf("GetClient: %v", err)
	}
	req := mcp.CallToolRequest{}
	req.Params.Arguments = map[string]any{"status": "COMPLETED"}

	updates, _ := taskUpdates(nc, req)

	for _, key := range []string{"STATUS", "COMPLETED", "PERCENT-COMPLETE"} {
		if _, ok := updates[key]; !ok {
			t.Errorf("%s is missing from a COMPLETED update", key)
		}
	}
	if updates["PERCENT-COMPLETE"] != "100" {
		t.Errorf("PERCENT-COMPLETE = %q, want %q", updates["PERCENT-COMPLETE"], "100")
	}
}
