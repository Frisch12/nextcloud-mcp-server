package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func testSets() *toolsets {
	sets := newToolsets()
	sets.register("nc_deck", []server.ServerTool{
		{Tool: mcp.NewTool("nc_deck_list_boards")},
		{Tool: mcp.NewTool("nc_deck_get_card")},
	})
	return sets
}

func listCtx(sessionID string) context.Context {
	ctx := context.WithValue(context.Background(), ctxKeySessionID, sessionID)
	return context.WithValue(ctx, ctxKeyMethod, string(mcp.MethodToolsList))
}

func callCtx(sessionID string) context.Context {
	ctx := context.WithValue(context.Background(), ctxKeySessionID, sessionID)
	return context.WithValue(ctx, ctxKeyMethod, string(mcp.MethodToolsCall))
}

func names(tools []mcp.Tool) []string {
	out := make([]string, len(tools))
	for i, t := range tools {
		out[i] = t.Name
	}
	return out
}

func TestFilter_HidesDomainToolsUntilLoaderRan(t *testing.T) {
	// Arrange
	sets := testSets()
	all := []mcp.Tool{mcp.NewTool("nc_deck"), mcp.NewTool("nc_deck_list_boards")}

	// Act
	before := sets.filter(listCtx("s1"), all)
	sets.reveal("s1", "nc_deck")
	after := sets.filter(listCtx("s1"), all)

	// Assert
	if got := names(before); len(got) != 1 || got[0] != "nc_deck" {
		t.Errorf("expected only the loader before revealing, got %v", got)
	}
	if len(after) != 2 {
		t.Errorf("expected the domain tool to appear after revealing, got %v", names(after))
	}
}

func TestFilter_IsPerSession(t *testing.T) {
	// Arrange
	sets := testSets()
	all := []mcp.Tool{mcp.NewTool("nc_deck"), mcp.NewTool("nc_deck_list_boards")}
	sets.reveal("s1", "nc_deck")

	// Act
	other := sets.filter(listCtx("s2"), all)

	// Assert — revealing in one session must not leak into another
	if got := names(other); len(got) != 1 || got[0] != "nc_deck" {
		t.Errorf("expected the other session to still see only the loader, got %v", got)
	}
}

func TestFilter_CallOfHiddenToolIsAllowedAndReveals(t *testing.T) {
	// Arrange — this is what a client does after the server restarted: it calls
	// a tool it loaded before, in a server that has forgotten the session.
	sets := testSets()
	hidden := []mcp.Tool{mcp.NewTool("nc_deck_list_boards")}

	// Act
	passed := sets.filter(callCtx("s1"), hidden)

	// Assert
	if len(passed) != 1 {
		t.Fatalf("expected the call to pass through, got %v", names(passed))
	}
	if !sets.isRevealed("s1", "nc_deck") {
		t.Error("expected the call to reveal its group for subsequent listings")
	}
}

func TestFilter_LeavesNonDomainToolsAlone(t *testing.T) {
	// Arrange
	sets := testSets()
	tools := []mcp.Tool{mcp.NewTool("nc_config_list_instances")}

	// Act
	got := sets.filter(listCtx("s1"), tools)

	// Assert
	if len(got) != 1 {
		t.Errorf("expected config tools to always be listed, got %v", names(got))
	}
}

func TestWithRPCContext_RecordsMethodAndSessionBeforeBodyIsConsumed(t *testing.T) {
	// Arrange
	var gotMethod, gotSession string
	var gotBody string
	handler := withRPCContext(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, _ = r.Context().Value(ctxKeyMethod).(string)
		gotSession, _ = r.Context().Value(ctxKeySessionID).(string)
		body := make([]byte, 512)
		n, _ := r.Body.Read(body)
		gotBody = string(body[:n])
	}))

	req := httptest.NewRequest(http.MethodPost, "/mcp",
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"nc_deck_list_boards"}}`))
	req.Header.Set("Mcp-Session-Id", "sess-42")

	// Act
	handler.ServeHTTP(httptest.NewRecorder(), req)

	// Assert
	if gotMethod != "tools/call" {
		t.Errorf("expected the JSON-RPC method to be recorded, got %q", gotMethod)
	}
	if gotSession != "sess-42" {
		t.Errorf("expected the session ID to be recorded, got %q", gotSession)
	}
	// The downstream transport must still be able to read the body.
	if !strings.Contains(gotBody, "nc_deck_list_boards") {
		t.Errorf("expected the body to remain readable downstream, got %q", gotBody)
	}
}

func TestTolerantSessionIdManager_AcceptsAnythingIncludingEmpty(t *testing.T) {
	// Arrange
	m := &tolerantSessionIdManager{}

	// Act / Assert — an unknown, malformed or missing ID must not be rejected;
	// rejecting it is what left clients permanently disconnected.
	for _, id := range []string{"", "garbage", "mcp-session-not-a-uuid", m.Generate()} {
		if terminated, err := m.Validate(id); err != nil || terminated {
			t.Errorf("Validate(%q) = (%v, %v), want (false, nil)", id, terminated, err)
		}
	}

	// And it still issues usable IDs.
	if m.Generate() == "" {
		t.Error("expected Generate to return a session ID")
	}
}
