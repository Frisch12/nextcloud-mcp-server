package deck

import (
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
)

func request(args map[string]any) mcp.CallToolRequest {
	req := mcp.CallToolRequest{}
	req.Params.Arguments = args
	return req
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

// Every argument a bulk call needs beyond the card IDs is checked before the
// first request goes out — otherwise a missing board_id would fail once per
// card instead of once per call. The service points at an unreachable host, so
// anything that reaches the network shows up as a test failure here.
func TestBulkCardsRejectsBadArguments(t *testing.T) {
	s := testService(t)

	cases := []struct {
		name string
		args map[string]any
	}{
		{"unknown action", map[string]any{"action": "burn", "card_ids": "12"}},
		{"no card ids", map[string]any{"action": "done"}},
		{"empty card ids", map[string]any{"action": "done", "card_ids": []any{}}},
		{"hostile card id", map[string]any{"action": "done", "card_ids": "1/../../../../ocs/v2.php/cloud/users"}},
		{"delete without board", map[string]any{"action": "delete", "card_ids": "12", "stack_id": "7"}},
		{"delete without stack", map[string]any{"action": "delete", "card_ids": "12", "board_id": "3"}},
		{"hostile board id", map[string]any{"action": "delete", "card_ids": "12", "board_id": "3/..", "stack_id": "7"}},
		{"move without target", map[string]any{"action": "move", "card_ids": "12", "board_id": "3", "stack_id": "7"}},
		{"update without fields", map[string]any{"action": "update", "card_ids": "12", "board_id": "3", "stack_id": "7"}},
		{"assign_label without label", map[string]any{"action": "assign_label", "card_ids": "12", "board_id": "3", "stack_id": "7"}},
		{"assign_user without user", map[string]any{"action": "assign_user", "card_ids": "12", "board_id": "3", "stack_id": "7"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if res := callTool(t, s.bulkCards, tc.args); !res.IsError {
				t.Error("bad arguments were accepted instead of rejected")
			}
		})
	}
}

// done and undone use Deck's internal routes, which take the card ID alone —
// demanding a board there would be a needless round trip for the caller. Valid
// arguments get past validation and into the loop, whose per-card failures land
// in the report instead of failing the whole call.
func TestBulkCardsDoneNeedsNoBoard(t *testing.T) {
	s := testService(t)

	res := callTool(t, s.bulkCards, map[string]any{"action": "done", "card_ids": "12"})

	if res.IsError {
		t.Errorf("done was rejected without a board: %s", errorText(t, res))
	}
}

func TestCardChangesParsesOrder(t *testing.T) {
	req := request(map[string]any{"description": "hi", "order": "3"})

	changes, err := cardChanges(req, "description", "order")
	if err != nil {
		t.Fatalf("cardChanges: %v", err)
	}
	if changes["description"] != "hi" {
		t.Errorf("description = %v, want %q", changes["description"], "hi")
	}
	// Deck rejects numbers sent as JSON strings.
	if changes["order"] != 3 {
		t.Errorf("order = %v (%T), want 3 (int)", changes["order"], changes["order"])
	}
	if _, err := cardChanges(request(map[string]any{"order": "soon"}), "order"); err == nil {
		t.Error("a non-numeric order was accepted")
	}
}
