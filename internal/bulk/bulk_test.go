package bulk

import (
	"slices"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
)

func request(args map[string]any) mcp.CallToolRequest {
	req := mcp.CallToolRequest{}
	req.Params.Arguments = args
	return req
}

func TestListAcceptsBothForms(t *testing.T) {
	tests := []struct {
		name string
		args map[string]any
		want []string
	}{
		{"comma string", map[string]any{"ids": "12,15,88"}, []string{"12", "15", "88"}},
		{"whitespace is trimmed", map[string]any{"ids": " 12 , 15 "}, []string{"12", "15"}},
		{"trailing comma is ignored", map[string]any{"ids": "12,"}, []string{"12"}},
		{"json array", map[string]any{"ids": []any{"12", "15"}}, []string{"12", "15"}},
		{"json numbers", map[string]any{"ids": []any{float64(12), float64(15)}}, []string{"12", "15"}},
		{"paths keep their spaces", map[string]any{"ids": []any{"Documents/my report.md"}}, []string{"Documents/my report.md"}},
		// The array form is what makes a value with a comma in it passable.
		{"array entries are not split", map[string]any{"ids": []any{"Documents/report, final.md"}}, []string{"Documents/report, final.md"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := List(request(tc.args), "ids")
			if err != nil {
				t.Fatalf("List: %v", err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("List = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestListRejectsBadInput(t *testing.T) {
	tests := []struct {
		name string
		args map[string]any
	}{
		{"missing", map[string]any{}},
		{"empty string", map[string]any{"ids": ""}},
		{"only separators", map[string]any{"ids": " , "}},
		{"empty array", map[string]any{"ids": []any{}}},
		{"wrong type", map[string]any{"ids": 12}},
		{"nested array", map[string]any{"ids": []any{[]any{"12"}}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := List(request(tc.args), "ids"); err == nil {
				t.Error("expected an error, got nil")
			}
		})
	}
}

func TestListEnforcesTheLimit(t *testing.T) {
	ids := make([]any, MaxItems+1)
	for i := range ids {
		ids[i] = float64(i + 1)
	}
	if _, err := List(request(map[string]any{"ids": ids}), "ids"); err == nil {
		t.Fatal("expected an error for more than MaxItems entries, got nil")
	}
	if _, err := List(request(map[string]any{"ids": ids[:MaxItems]}), "ids"); err != nil {
		t.Errorf("MaxItems entries were rejected: %v", err)
	}
}

// IDs are pasted into the path of an authenticated request, so a value carrying
// a slash or ".." has to be rejected before anything goes out.
func TestIntListRejectsNonNumericIDs(t *testing.T) {
	hostile := []string{
		"1/../../../../ocs/v2.php/cloud/users",
		"label",
		"12abc",
	}
	for _, id := range hostile {
		if _, err := IntList(request(map[string]any{"ids": []any{"7", id}}), "ids"); err == nil {
			t.Errorf("IntList accepted %q", id)
		}
	}
}

func TestIntListNormalisesIDs(t *testing.T) {
	got, err := IntList(request(map[string]any{"ids": " 007 , 15 "}), "ids")
	if err != nil {
		t.Fatalf("IntList: %v", err)
	}
	if want := []string{"7", "15"}; !slices.Equal(got, want) {
		t.Errorf("IntList = %v, want %v", got, want)
	}
}

func TestResultTextIsOneLineWhenNothingFailed(t *testing.T) {
	r := &Result{}
	r.OK("12")
	r.OK("15")

	text := resultText(t, r.Text("done", "cards"))
	if want := "done: 2 of 2 cards"; text != want {
		t.Errorf("Text = %q, want %q", text, want)
	}
}

func TestResultTextListsFailures(t *testing.T) {
	r := &Result{}
	r.OK("12")
	r.Fail("42", "HTTP 403")

	text := resultText(t, r.Text("done", "cards"))
	for _, want := range []string{"done: 1 of 2 cards", "1 failed:", "42: HTTP 403"} {
		if !strings.Contains(text, want) {
			t.Errorf("Text = %q, missing %q", text, want)
		}
	}
}

func resultText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) == 0 {
		t.Fatal("result carries no content")
	}
	tc, ok := res.Content[0].(mcp.TextContent)
	if !ok {
		t.Fatalf("result content is %T, want mcp.TextContent", res.Content[0])
	}
	return tc.Text
}
