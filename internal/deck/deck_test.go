package deck

import (
	"context"
	"slices"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"

	"nextcloud-mcp-go/internal/nextcloud"
)

func TestParseStringList(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"single value", "alice", []string{"alice"}},
		{"several values", "alice,bob", []string{"alice", "bob"}},
		{"whitespace is trimmed", " alice , bob ", []string{"alice", "bob"}},
		{"trailing comma is ignored", "alice,", []string{"alice"}},
		{"empty input", "", []string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseStringList(tc.in); !slices.Equal(got, tc.want) {
				t.Errorf("parseStringList(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestParseIntList(t *testing.T) {
	got, err := parseIntList(" 3, 12 ,7")
	if err != nil {
		t.Fatalf("parseIntList: %v", err)
	}
	if want := []int{3, 12, 7}; !slices.Equal(got, want) {
		t.Errorf("parseIntList = %v, want %v", got, want)
	}
}

func TestParseIntListRejectsNonNumeric(t *testing.T) {
	if _, err := parseIntList("3,label"); err == nil {
		t.Error("expected an error for a non-numeric label ID, got nil")
	}
}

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

// IDs are pasted into the path of an authenticated request. A value carrying a
// slash or ".." would otherwise aim the call at a different endpoint.
func TestCardIDsMustBeNumeric(t *testing.T) {
	s := testService(t)
	hostile := "1/../../../../ocs/v2.php/cloud/users"

	cases := []struct {
		name    string
		handler func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error)
		args    map[string]any
	}{
		{"set done", s.setCardDone, map[string]any{"card_id": hostile, "done": true}},
		{"comments", s.cardComments, map[string]any{"action": "list", "card_id": hostile}},
		{"comment id", s.cardComments, map[string]any{"action": "delete", "card_id": "1", "comment_id": hostile}},
		{"attachments", s.cardAttachments, map[string]any{
			"action": "list", "board_id": "1", "stack_id": "1", "card_id": hostile,
		}},
		{"attachment type", s.cardAttachments, map[string]any{
			"action": "list", "board_id": "1", "stack_id": "1", "card_id": "1",
			"attachment_type": "../../etc",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if res := callTool(t, tc.handler, tc.args); !res.IsError {
				t.Errorf("hostile id was accepted instead of rejected")
			}
		})
	}
}
