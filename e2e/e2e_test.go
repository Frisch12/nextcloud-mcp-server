//go:build e2e

// Package e2e drives the real tool handlers against a real Nextcloud instance.
// It is excluded from the normal build; run it with:
//
//	go test -tags e2e ./e2e/ -v
//
// The instance comes from the regular config file, so the credentials never
// appear in the test, its output, or the shell history. Everything the test
// creates is named "MCP E2E" and removed again — except where Nextcloud only
// soft-deletes: a test Deck board stays in Deck's trash, and a test calendar in
// the calendar trash.
package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"nextcloud-mcp-go/internal/calendar"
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

// TestDeckBulkCards drives the bulk tool over several cards at once and checks
// both halves of its contract: every listed card is acted on, and a card that
// fails is reported without stopping the others.
func TestDeckBulkCards(t *testing.T) {
	reg := registry(t)
	h := tools(t, deck.Tools(reg))
	boardID, stackID, firstCard := deckCard(t, h, "bulk 1")

	titles := []string{"bulk 1", "bulk 2", "bulk 3"}
	cardIDs := []any{firstCard}
	for _, title := range titles[1:] {
		cardIDs = append(cardIDs, idOf(t, call(t, h, "nc_deck_create_card", map[string]any{
			"board_id": boardID, "stack_id": stackID, "title": title,
		})))
	}

	report := call(t, h, "nc_deck_bulk_cards", map[string]any{
		"action": "done", "card_ids": cardIDs,
	})
	if !strings.Contains(report, "done: 3 of 3 cards") {
		t.Fatalf("bulk done did not report a clean run:\n%s", report)
	}
	for _, id := range cardIDs {
		card := decodeMap(t, call(t, h, "nc_deck_get_card", map[string]any{
			"board_id": boardID, "stack_id": stackID, "card_id": id,
		}))
		if card["done"] == nil {
			t.Errorf("card %v has no done timestamp after the bulk call:\n%v", id, card)
		}
	}

	// One good ID and one that does not exist: the good one still goes through
	// and the report names the other.
	report = call(t, h, "nc_deck_bulk_cards", map[string]any{
		"action": "undone", "card_ids": []any{cardIDs[0], "999999999"},
	})
	if !strings.Contains(report, "undone: 1 of 2 cards") || !strings.Contains(report, "999999999") {
		t.Fatalf("partial failure was not reported as expected:\n%s", report)
	}
	card := decodeMap(t, call(t, h, "nc_deck_get_card", map[string]any{
		"board_id": boardID, "stack_id": stackID, "card_id": cardIDs[0],
	}))
	if card["done"] != nil {
		t.Errorf("the valid card was not cleared while another entry failed:\n%v", card)
	}

	report = call(t, h, "nc_deck_bulk_cards", map[string]any{
		"action": "delete", "card_ids": cardIDs, "board_id": boardID, "stack_id": stackID,
	})
	if !strings.Contains(report, "delete: 3 of 3 cards") {
		t.Fatalf("bulk delete did not report a clean run:\n%s", report)
	}
	// Match on the titles: an ID is a bare number and would also match as a
	// prefix of an unrelated one.
	listing := call(t, h, "nc_deck_list_cards", map[string]any{"board_id": boardID, "stack_id": stackID})
	for _, title := range titles {
		if strings.Contains(listing, title) {
			t.Errorf("card %q survived the bulk delete:\n%s", title, listing)
		}
	}
}

func TestFilesBulk(t *testing.T) {
	reg := registry(t)
	h := tools(t, files.Tools(reg))

	const dir = "MCP-E2E-bulk"
	const archive = dir + "/archive"
	call(t, h, "nc_files_mkdir", map[string]any{"path": dir})
	t.Cleanup(func() { call(t, h, "nc_files_delete", map[string]any{"path": dir}) })
	call(t, h, "nc_files_mkdir", map[string]any{"path": archive})

	paths := []any{}
	for _, name := range []string{"one.md", "two.md", "three.md"} {
		p := dir + "/" + name
		call(t, h, "nc_files_write", map[string]any{"path": p, "content": "# " + name})
		paths = append(paths, p)
	}

	report := call(t, h, "nc_files_bulk", map[string]any{
		"action": "move", "paths": paths, "destination_dir": archive,
	})
	if !strings.Contains(report, "move: 3 of 3 files") {
		t.Fatalf("bulk move did not report a clean run:\n%s", report)
	}
	listing := call(t, h, "nc_files_list", map[string]any{"path": archive})
	for _, name := range []string{"one.md", "two.md", "three.md"} {
		if !strings.Contains(listing, name) {
			t.Errorf("%s did not arrive in %s:\n%s", name, archive, listing)
		}
	}

	moved := []any{archive + "/one.md", archive + "/two.md", archive + "/three.md"}
	report = call(t, h, "nc_files_bulk", map[string]any{"action": "delete", "paths": moved})
	if !strings.Contains(report, "delete: 3 of 3 files") {
		t.Fatalf("bulk delete did not report a clean run:\n%s", report)
	}
	listing = call(t, h, "nc_files_list", map[string]any{"path": archive})
	for _, name := range []string{"one.md", "two.md", "three.md"} {
		if strings.Contains(listing, name) {
			t.Errorf("%s survived the bulk delete:\n%s", name, listing)
		}
	}
}

func TestNotesBulk(t *testing.T) {
	reg := registry(t)
	h := tools(t, notes.Tools(reg))

	noteIDs := []any{}
	for _, title := range []string{"MCP E2E bulk 1", "MCP E2E bulk 2"} {
		note := decodeMap(t, call(t, h, "nc_notes_create", map[string]any{
			"title": title, "content": "created by the e2e test",
		}))
		noteIDs = append(noteIDs, jsonNumber(note["id"].(float64)))
	}
	t.Cleanup(func() {
		call(t, h, "nc_notes_bulk", map[string]any{"action": "delete", "note_ids": noteIDs})
	})

	// The bulk tool fetches each note's etag itself — the caller has none.
	report := call(t, h, "nc_notes_bulk", map[string]any{
		"action": "update", "note_ids": noteIDs, "category": "MCP-E2E", "favorite": true,
	})
	if !strings.Contains(report, "update: 2 of 2 notes") {
		t.Fatalf("bulk update did not report a clean run:\n%s", report)
	}
	for _, id := range noteIDs {
		note := decodeMap(t, call(t, h, "nc_notes_get", map[string]any{"note_id": id}))
		if note["category"] != "MCP-E2E" || note["favorite"] != true {
			t.Errorf("note %v did not take the bulk update:\n%v", id, note)
		}
	}
}

func TestTasksBulk(t *testing.T) {
	reg := registry(t)
	h := tools(t, calendar.Tools(reg))

	// Deleting a calendar is a soft delete: it leaves the listing but stays in
	// Nextcloud's calendar trash, and its URI stays taken — MKCALENDAR on the
	// same name answers HTTP 405. So each run gets its own name, and the leftover
	// ages out of the trash on its own.
	calName := fmt.Sprintf("mcp-e2e-tasks-%d", time.Now().UnixNano())
	call(t, h, "nc_calendar_manage", map[string]any{
		"action": "create", "calendar_name": calName, "display_name": "MCP E2E tasks",
	})
	t.Cleanup(func() {
		call(t, h, "nc_calendar_manage", map[string]any{"action": "delete", "calendar_name": calName})
	})

	uids := []any{}
	for _, summary := range []string{"MCP E2E bulk task 1", "MCP E2E bulk task 2"} {
		uids = append(uids, taskUID(t, call(t, h, "nc_tasks_create", map[string]any{
			"calendar_name": calName, "summary": summary,
		})))
	}

	report := call(t, h, "nc_tasks_bulk", map[string]any{
		"action": "update", "calendar_name": calName, "task_uids": uids, "status": "COMPLETED",
	})
	if !strings.Contains(report, "update: 2 of 2 tasks") {
		t.Fatalf("bulk update did not report a clean run:\n%s", report)
	}
	listing := call(t, h, "nc_tasks_list", map[string]any{
		"calendar_name": calName, "status_filter": "COMPLETED",
	})
	for _, uid := range uids {
		if !strings.Contains(listing, uid.(string)) {
			t.Errorf("task %v is not COMPLETED after the bulk update:\n%s", uid, listing)
		}
	}

	report = call(t, h, "nc_tasks_bulk", map[string]any{
		"action": "delete", "calendar_name": calName, "task_uids": uids,
	})
	if !strings.Contains(report, "delete: 2 of 2 tasks") {
		t.Fatalf("bulk delete did not report a clean run:\n%s", report)
	}
	if listing := call(t, h, "nc_tasks_list", map[string]any{"calendar_name": calName}); strings.Contains(listing, "MCP E2E bulk task") {
		t.Errorf("tasks survived the bulk delete:\n%s", listing)
	}
}

// taskUID pulls the UID out of nc_tasks_create's confirmation line, which reads
// "Task created: <summary> (UID: <uid>)".
func taskUID(t *testing.T, payload string) string {
	t.Helper()
	_, rest, ok := strings.Cut(payload, "(UID: ")
	if !ok {
		t.Fatalf("no UID in response: %s", payload)
	}
	uid, _, ok := strings.Cut(rest, ")")
	if !ok {
		t.Fatalf("malformed UID in response: %s", payload)
	}
	return uid
}

// withArgs merges per-call arguments onto a base set, so the attachment test
// does not repeat the board/stack/card triple on every call.
func withArgs(base, extra map[string]any) map[string]any {
	merged := map[string]any{}
	maps.Copy(merged, base)
	maps.Copy(merged, extra)
	return merged
}
