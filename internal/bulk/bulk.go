// Package bulk holds the pieces the bulk tools share: reading a list argument
// and reporting per-item outcomes. A bulk call is a server-side for-loop over
// that list — one tool call instead of one per item.
package bulk

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
)

// MaxItems caps a single bulk call. Beyond this the call stops being a
// convenience and turns into a long-running job whose partial failures are hard
// to read back.
const MaxItems = 100

// List reads a list argument. Clients fill array parameters inconsistently, so
// both a JSON array (["12", 15]) and a comma-separated string ("12,15") are
// accepted. Empty entries are dropped so that trailing commas and stray
// whitespace are harmless.
//
// Only the plain-string form is split on commas. An array entry is taken as one
// value, which is what makes the array form safe for values that may contain a
// comma themselves — a file name, say.
func List(req mcp.CallToolRequest, name string) ([]string, error) {
	var out []string
	switch v := req.GetArguments()[name].(type) {
	case nil:
		out = nil
	case string:
		out = splitList(v)
	case []any:
		for _, item := range v {
			switch e := item.(type) {
			case string:
				if e = strings.TrimSpace(e); e != "" {
					out = append(out, e)
				}
			case float64:
				// JSON numbers arrive as float64; IDs are whole numbers.
				out = append(out, strconv.FormatFloat(e, 'f', -1, 64))
			default:
				return nil, fmt.Errorf("%s must contain strings or numbers, got %T", name, item)
			}
		}
	default:
		return nil, fmt.Errorf("%s must be an array or a comma-separated string, got %T", name, v)
	}

	if len(out) == 0 {
		return nil, fmt.Errorf("%s is required and must not be empty", name)
	}
	if len(out) > MaxItems {
		return nil, fmt.Errorf("%s holds %d entries, at most %d per call", name, len(out), MaxItems)
	}
	return out, nil
}

// IntList is List for numeric IDs. These end up in the path of an authenticated
// request, so a value carrying "/" or ".." would aim the call at a different
// endpoint — the numeric check is what rules that out. The IDs are returned as
// strings because that is what the request paths need.
func IntList(req mcp.CallToolRequest, name string) ([]string, error) {
	items, err := List(req, name)
	if err != nil {
		return nil, err
	}
	for i, item := range items {
		n, err := strconv.Atoi(item)
		if err != nil {
			return nil, fmt.Errorf("%s must contain numeric IDs, got %q", name, item)
		}
		items[i] = strconv.Itoa(n)
	}
	return items, nil
}

// SafeSegment rejects a value that is pasted into a single path segment of an
// authenticated request. A value carrying a slash or ".." would aim the call at
// a different endpoint.
func SafeSegment(name, value string) error {
	if value == "" {
		return fmt.Errorf("%s must not be empty", name)
	}
	if strings.ContainsAny(value, "/\\?#") || strings.Contains(value, "..") {
		return fmt.Errorf("%s contains a path separator or %q: %q", name, "..", value)
	}
	return nil
}

// SafePath rejects a path that leaves the user's files root. Slashes are part of
// a path, so only the traversal is ruled out.
func SafePath(name, value string) error {
	if value == "" {
		return fmt.Errorf("%s must not be empty", name)
	}
	for part := range strings.SplitSeq(value, "/") {
		if part == ".." {
			return fmt.Errorf("%s must not traverse upwards: %q", name, value)
		}
	}
	return nil
}

func splitList(v string) []string {
	out := []string{}
	for part := range strings.SplitSeq(v, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// Result collects the outcome per item. A bulk run is best effort: one failing
// item does not stop the rest, so the report has to say which ones did not make
// it and why.
type Result struct {
	done   []string
	failed []failure
}

type failure struct {
	id     string
	reason string
}

func (r *Result) OK(id string) { r.done = append(r.done, id) }

func (r *Result) Fail(id, reason string) {
	r.failed = append(r.failed, failure{id: id, reason: reason})
}

// Text renders the report. verb names the action ("done", "deleted"), noun the
// items ("cards", "files"). A clean run is a single line; failures are listed
// with their reason so the caller can retry just those.
func (r *Result) Text(verb, noun string) *mcp.CallToolResult {
	total := len(r.done) + len(r.failed)
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %d of %d %s", verb, len(r.done), total, noun)
	if len(r.failed) > 0 {
		fmt.Fprintf(&b, "\n%d failed:", len(r.failed))
		for _, f := range r.failed {
			fmt.Fprintf(&b, "\n  %s: %s", f.id, f.reason)
		}
	}
	return mcp.NewToolResultText(b.String())
}
