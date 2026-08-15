//go:build e2e

// Package e2e drives the real tool handlers against a real Nextcloud instance.
// It is excluded from the normal build; run it with:
//
//	go test -tags e2e ./e2e/ -v
//
// The instance comes from the regular config file, so the credentials never
// appear in the test, its output, or the shell history. Everything the test
// creates is named "MCP E2E" and removed again — except that deleting a Deck
// board is a soft delete, so the test board stays in Deck's trash.
package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"nextcloud-mcp-go/internal/contacts"
	"nextcloud-mcp-go/internal/deck"
	"nextcloud-mcp-go/internal/files"
	"nextcloud-mcp-go/internal/nextcloud"
	"nextcloud-mcp-go/internal/notes"
)

func registry(t *testing.T) *nextcloud.Registry {
	t.Helper()
	path := nextcloud.DefaultConfigPath()
	cfg, err := nextcloud.LoadConfig(path)
	if err != nil {
		t.Fatalf("load config %s: %v", path, err)
	}
	if len(cfg.Instances) == 0 {
		t.Skipf("no Nextcloud instance configured in %s", path)
	}
	return nextcloud.NewRegistry(path, cfg)
}

// tools indexes the handlers the MCP server exposes, so the test exercises the
// exact code path a client would.
func tools(t *testing.T, sets ...[]server.ServerTool) map[string]server.ToolHandlerFunc {
	t.Helper()
	m := map[string]server.ToolHandlerFunc{}
	for _, set := range sets {
		for _, st := range set {
			m[st.Tool.Name] = st.Handler
		}
	}
	return m
}

func call(t *testing.T, handlers map[string]server.ToolHandlerFunc, name string, args map[string]any) string {
	t.Helper()
	h, ok := handlers[name]
	if !ok {
		t.Fatalf("tool %s is not registered", name)
	}
	req := mcp.CallToolRequest{}
	req.Params.Name = name
	req.Params.Arguments = args

	res, err := h(context.Background(), req)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	text := resultText(res)
	if res.IsError {
		t.Fatalf("%s returned an error: %s", name, text)
	}
	return text
}

func resultText(res *mcp.CallToolResult) string {
	out := ""
	for _, c := range res.Content {
		if tc, ok := c.(mcp.TextContent); ok {
			out += tc.Text
		}
	}
	return out
}

func decodeMap(t *testing.T, payload string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(payload), &m); err != nil {
		t.Fatalf("parse response: %v\n%s", err, payload)
	}
	return m
}

func idOf(t *testing.T, payload string) string {
	t.Helper()
	m := decodeMap(t, payload)
	id, ok := m["id"].(float64)
	if !ok {
		t.Fatalf("no numeric id in response:\n%s", payload)
	}
	return jsonNumber(id)
}

func jsonNumber(f float64) string {
	b, _ := json.Marshal(int64(f))
	return string(b)
}

// deckCard creates a throwaway board, stack and card, and registers the
// cleanup. Deleting the board is a soft delete, so it stays in Deck's trash.
func deckCard(t *testing.T, h map[string]server.ToolHandlerFunc, title string) (board, stack, card string) {
	t.Helper()
	board = idOf(t, call(t, h, "nc_deck_create_board", map[string]any{
		"title": "MCP E2E", "color": "1B9E9E",
	}))
	t.Cleanup(func() {
		call(t, h, "nc_deck_delete_board", map[string]any{"board_id": board})
		t.Logf("board %s deleted (soft delete — it remains in Deck's trash)", board)
	})
	stack = idOf(t, call(t, h, "nc_deck_create_stack", map[string]any{
		"board_id": board, "title": "E2E",
	}))
	card = idOf(t, call(t, h, "nc_deck_create_card", map[string]any{
		"board_id": board, "stack_id": stack, "title": title,
	}))
	return board, stack, card
}

// TestDeckCardDone is the load-bearing check: the done flag is only reachable
// through Deck's internal routes, which are not CSRF-exempt. If the
// OCS-APIRequest header did not satisfy the check, this fails with HTTP 412.
func TestDeckCardDone(t *testing.T) {
	reg := registry(t)
	h := tools(t, deck.Tools(reg))
	boardID, stackID, cardID := deckCard(t, h, "done flag")

	card := decodeMap(t, call(t, h, "nc_deck_set_card_done", map[string]any{
		"card_id": cardID, "done": true,
	}))
	if card["done"] == nil {
		t.Fatalf("card still has no done timestamp after marking it done:\n%v", card)
	}
	t.Logf("done set to %v", card["done"])

	// Read the card back through the ordinary API — the flag has to be visible
	// there, otherwise clients cannot see what they just set.
	reread := decodeMap(t, call(t, h, "nc_deck_get_card", map[string]any{
		"board_id": boardID, "stack_id": stackID, "card_id": cardID,
	}))
	if reread["done"] == nil {
		t.Fatalf("done is not visible when reading the card back:\n%v", reread)
	}

	card = decodeMap(t, call(t, h, "nc_deck_set_card_done", map[string]any{
		"card_id": cardID, "done": false,
	}))
	if card["done"] != nil {
		t.Fatalf("done should be cleared, got %v", card["done"])
	}
}

func TestDeckCardComments(t *testing.T) {
	reg := registry(t)
	h := tools(t, deck.Tools(reg))
	_, _, cardID := deckCard(t, h, "comments")

	created := decodeMap(t, call(t, h, "nc_deck_card_comments", map[string]any{
		"action": "create", "card_id": cardID, "message": "first comment",
	}))
	commentID, ok := created["id"].(float64)
	if !ok {
		t.Fatalf("no comment id in response:\n%v", created)
	}
	id := jsonNumber(commentID)

	call(t, h, "nc_deck_card_comments", map[string]any{
		"action": "update", "card_id": cardID, "comment_id": id, "message": "edited comment",
	})

	listing := call(t, h, "nc_deck_card_comments", map[string]any{"action": "list", "card_id": cardID})
	if !strings.Contains(listing, "edited comment") {
		t.Fatalf("edited comment missing from listing:\n%s", listing)
	}

	call(t, h, "nc_deck_card_comments", map[string]any{
		"action": "delete", "card_id": cardID, "comment_id": id,
	})
	listing = call(t, h, "nc_deck_card_comments", map[string]any{"action": "list", "card_id": cardID})
	if strings.Contains(listing, "edited comment") {
		t.Fatalf("comment still present after delete:\n%s", listing)
	}
}

func TestDeckCardAttachments(t *testing.T) {
	reg := registry(t)
	h := tools(t, deck.Tools(reg))
	boardID, stackID, cardID := deckCard(t, h, "attachments")

	const tool = "nc_deck_card_attachments"
	base := map[string]any{"board_id": boardID, "stack_id": stackID, "card_id": cardID}

	uploaded := decodeMap(t, call(t, h, tool, withArgs(base, map[string]any{
		"action": "upload", "filename": "e2e-note.md", "content": "# attached by the e2e test",
	})))
	attachmentID, ok := uploaded["id"].(float64)
	if !ok {
		t.Fatalf("no attachment id in response:\n%v", uploaded)
	}
	id := jsonNumber(attachmentID)

	listing := call(t, h, tool, withArgs(base, map[string]any{"action": "list"}))
	if !strings.Contains(listing, "e2e-note.md") {
		t.Fatalf("uploaded attachment missing from listing:\n%s", listing)
	}

	content := call(t, h, tool, withArgs(base, map[string]any{"action": "download", "attachment_id": id}))
	if !strings.Contains(content, "attached by the e2e test") {
		t.Fatalf("downloaded content does not match what was uploaded:\n%s", content)
	}

	call(t, h, tool, withArgs(base, map[string]any{"action": "delete", "attachment_id": id}))
}

func TestFilesShares(t *testing.T) {
	reg := registry(t)
	h := tools(t, files.Tools(reg))

	const dir = "MCP-E2E"
	path := dir + "/share-me.md"
	call(t, h, "nc_files_mkdir", map[string]any{"path": dir})
	t.Cleanup(func() { call(t, h, "nc_files_delete", map[string]any{"path": dir}) })
	call(t, h, "nc_files_write", map[string]any{"path": path, "content": "# shared by the e2e test"})

	share := decodeMap(t, call(t, h, "nc_files_shares", map[string]any{
		"action": "create", "path": path, "share_type": "3", "permissions": "1",
	}))
	shareID := fmt.Sprintf("%v", share["id"])
	if share["url"] == nil {
		t.Fatalf("public link share has no url:\n%v", share)
	}
	t.Logf("public link created: %v", share["url"])

	call(t, h, "nc_files_shares", map[string]any{
		"action": "update", "share_id": shareID, "note": "e2e",
	})
	listing := call(t, h, "nc_files_shares", map[string]any{"action": "list", "path": path})
	if !strings.Contains(listing, shareID) {
		t.Fatalf("share %s missing from listing:\n%s", shareID, listing)
	}

	// Reading a single share goes to /shares/{id}, whose payload shape differs
	// from the collection endpoint — a decoder written for one breaks the other.
	single := call(t, h, "nc_files_shares", map[string]any{"action": "list", "share_id": shareID})
	if !strings.Contains(single, shareID) {
		t.Fatalf("reading share %s by id did not return it:\n%s", shareID, single)
	}

	call(t, h, "nc_files_shares", map[string]any{"action": "delete", "share_id": shareID})
	listing = call(t, h, "nc_files_shares", map[string]any{"action": "list", "path": path})
	if strings.Contains(listing, shareID) {
		t.Fatalf("share still present after delete:\n%s", listing)
	}
}

func TestNotesFavorite(t *testing.T) {
	reg := registry(t)
	h := tools(t, notes.Tools(reg))

	note := decodeMap(t, call(t, h, "nc_notes_create", map[string]any{
		"title": "MCP E2E favorite", "content": "created by the e2e test", "favorite": true,
	}))
	noteID := jsonNumber(note["id"].(float64))
	t.Cleanup(func() { call(t, h, "nc_notes_delete", map[string]any{"note_id": noteID}) })

	if note["favorite"] != true {
		t.Fatalf("note was not created as a favorite:\n%v", note)
	}

	current := decodeMap(t, call(t, h, "nc_notes_get", map[string]any{"note_id": noteID}))
	updated := decodeMap(t, call(t, h, "nc_notes_update", map[string]any{
		"note_id": noteID, "etag": current["etag"], "favorite": false,
	}))
	if updated["favorite"] != false {
		t.Fatalf("favorite was not cleared:\n%v", updated)
	}

	// An update that does not mention favorite must leave it alone.
	current = decodeMap(t, call(t, h, "nc_notes_get", map[string]any{"note_id": noteID}))
	call(t, h, "nc_notes_update", map[string]any{
		"note_id": noteID, "etag": current["etag"], "favorite": true,
	})
	current = decodeMap(t, call(t, h, "nc_notes_get", map[string]any{"note_id": noteID}))
	after := decodeMap(t, call(t, h, "nc_notes_update", map[string]any{
		"note_id": noteID, "etag": current["etag"], "content": "touched",
	}))
	if after["favorite"] != true {
		t.Fatalf("an unrelated update cleared the favorite flag:\n%v", after)
	}
}

func TestContactsExtraFields(t *testing.T) {
	reg := registry(t)
	h := tools(t, contacts.Tools(reg))

	const book = "contacts"
	uid := "mcp-e2e-contact"
	call(t, h, "nc_contacts_create", map[string]any{
		"addressbook": book, "uid": uid, "full_name": "MCP E2E",
		"address": "Musterstr. 1, 12345 Berlin", "birthday": "1990-05-17",
		"url": "https://example.org", "nickname": "e2e",
	})
	t.Cleanup(func() {
		call(t, h, "nc_contacts_delete", map[string]any{"addressbook": book, "uid": uid})
	})

	listing := call(t, h, "nc_contacts_list", map[string]any{"addressbook": book, "limit": "0"})
	for _, want := range []string{"Musterstr. 1", "1990-05-17", "https://example.org", "e2e"} {
		if !strings.Contains(listing, want) {
			t.Errorf("contact field %q did not survive the round trip", want)
		}
	}

	call(t, h, "nc_contacts_update", map[string]any{
		"addressbook": book, "uid": uid, "nickname": "e2e-updated",
	})
	listing = call(t, h, "nc_contacts_list", map[string]any{"addressbook": book, "limit": "0"})
	if !strings.Contains(listing, "e2e-updated") {
		t.Error("updated nickname is missing")
	}
	if !strings.Contains(listing, "1990-05-17") {
		t.Error("update dropped a field it was not asked to change")
	}
}

// withArgs merges per-call arguments onto a base set, so the attachment test
// does not repeat the board/stack/card triple on every call.
func withArgs(base, extra map[string]any) map[string]any {
	merged := map[string]any{}
	maps.Copy(merged, base)
	maps.Copy(merged, extra)
	return merged
}
