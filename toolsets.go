package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// Domain tools are registered globally but hidden from tools/list until their
// loader has been called, which keeps the advertised tool list short without
// tying the tools to a session.
//
// The obvious alternative — mcp-go's per-session tools — cannot survive a
// restart of this server: session state lives in memory, and its HTTP transport
// only accepts its own unexported session type, so a session cannot be restored
// from the outside. Clients such as mcp-remote never re-initialize on their own,
// so every request after a restart landed in a session without tools and the
// connection stayed broken until the client process was killed.
//
// Registering globally removes that failure mode entirely: a tool call works
// whether or not this process has seen the loader before, and calling a hidden
// tool simply reveals its group.

// shortSession trims a session ID for log output; the tail is enough to tell
// two clients apart.
func shortSession(id string) string {
	if len(id) > 8 {
		return "…" + id[len(id)-8:]
	}
	return id
}

// tolerantSessionIdManager issues real session IDs but never rejects one.
//
// mcp-go's stateless-generating manager still validates the ID *format*, which
// rejects the empty header mcp-remote sends with its proxy handshake: the
// client's own initialize creates a second session, and the notification that
// follows carries no ID at all. The resulting 404s are harmless — the call
// itself succeeds — but they are logged as "Invalid session ID", the exact
// signature of a genuinely broken connection. Accepting them keeps that signal
// meaningful.
type tolerantSessionIdManager struct {
	inner server.StatelessGeneratingSessionIdManager
}

func (m *tolerantSessionIdManager) Generate() string { return m.inner.Generate() }

func (m *tolerantSessionIdManager) Validate(string) (isTerminated bool, err error) {
	return false, nil
}

func (m *tolerantSessionIdManager) Terminate(sessionID string) (isNotAllowed bool, err error) {
	return m.inner.Terminate(sessionID)
}

type toolsets struct {
	// group name (the loader's tool name) -> tools it unlocks
	groups map[string][]server.ServerTool
	// domain tool name -> group it belongs to
	owner map[string]string
	// session ID -> set of revealed group names
	revealed sync.Map
}

type ctxKey int

const (
	ctxKeyMethod ctxKey = iota
	ctxKeySessionID
)

func newToolsets() *toolsets {
	return &toolsets{
		groups: map[string][]server.ServerTool{},
		owner:  map[string]string{},
	}
}

func (t *toolsets) register(group string, tools []server.ServerTool) {
	t.groups[group] = tools
	for _, tool := range tools {
		t.owner[tool.Tool.Name] = group
	}
}

// reveal marks a group as visible for a session and reports whether that
// changed anything.
func (t *toolsets) reveal(sessionID, group string) bool {
	if sessionID == "" {
		return false
	}
	value, _ := t.revealed.LoadOrStore(sessionID, &sync.Map{})
	set := value.(*sync.Map)
	_, existed := set.LoadOrStore(group, true)
	return !existed
}

func (t *toolsets) isRevealed(sessionID, group string) bool {
	value, ok := t.revealed.Load(sessionID)
	if !ok {
		return false
	}
	_, ok = value.(*sync.Map).Load(group)
	return ok
}

// filter hides domain tools whose group has not been loaded in this session.
// On a tool call the group is revealed instead of the call being rejected, so a
// client that kept its tool list across a restart of this server just works.
func (t *toolsets) filter(ctx context.Context, tools []mcp.Tool) []mcp.Tool {
	sessionID, _ := ctx.Value(ctxKeySessionID).(string)
	method, _ := ctx.Value(ctxKeyMethod).(string)

	if method == string(mcp.MethodToolsCall) {
		for _, tool := range tools {
			if group, ok := t.owner[tool.Name]; ok {
				t.reveal(sessionID, group)
			}
		}
		return tools
	}

	out := make([]mcp.Tool, 0, len(tools))
	for _, tool := range tools {
		group, isDomainTool := t.owner[tool.Name]
		if !isDomainTool || t.isRevealed(sessionID, group) {
			out = append(out, tool)
		}
	}
	if method == string(mcp.MethodToolsList) {
		log.Printf("tools/list: session=%q %d -> %d tools", shortSession(sessionID), len(tools), len(out))
	}
	return out
}

// withRPCContext records the JSON-RPC method and session ID before the MCP
// transport consumes the request body, so the tool filter can tell a listing
// from a call without guessing. Reading the body inside the transport's own
// context hook is too late — by then it has already been drained.
func withRPCContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), ctxKeySessionID, r.Header.Get("Mcp-Session-Id"))
		if r.Method == http.MethodPost && r.Body != nil {
			body, err := io.ReadAll(r.Body)
			r.Body = io.NopCloser(strings.NewReader(string(body)))
			if err == nil {
				var probe struct {
					Method string `json:"method"`
				}
				if json.Unmarshal(body, &probe) == nil {
					ctx = context.WithValue(ctx, ctxKeyMethod, probe.Method)
				}
			}
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// httpContext carries the values recorded by withRPCContext into the context
// the MCP server builds for the request.
func httpContext(ctx context.Context, r *http.Request) context.Context {
	if v := r.Context().Value(ctxKeySessionID); v != nil {
		ctx = context.WithValue(ctx, ctxKeySessionID, v)
	}
	if v := r.Context().Value(ctxKeyMethod); v != nil {
		ctx = context.WithValue(ctx, ctxKeyMethod, v)
	}
	return ctx
}
