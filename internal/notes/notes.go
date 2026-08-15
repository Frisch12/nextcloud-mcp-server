package notes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"nextcloud-mcp-go/internal/nextcloud"
)

const notesAPI = "/apps/notes/api/v1/notes"

type service struct {
	reg *nextcloud.Registry
}

// setFavorite copies the favorite flag into a request body, but only when the
// caller actually passed it — writing a default false would silently unstar a
// note on every unrelated edit.
func setFavorite(req mcp.CallToolRequest, body map[string]any) {
	if v, ok := req.GetArguments()["favorite"].(bool); ok {
		body["favorite"] = v
	}
}

func (s *service) list(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	data, status, err := nc.DoJSON("GET", notesAPI, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}

	var notes []map[string]any
	if err := json.Unmarshal(data, &notes); err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("parse notes: %v", err)), nil
	}

	compact := make([]map[string]any, len(notes))
	for i, n := range notes {
		compact[i] = map[string]any{
			"id":       n["id"],
			"title":    n["title"],
			"category": n["category"],
			"favorite": n["favorite"],
			"modified": n["modified"],
		}
	}

	b, _ := json.MarshalIndent(compact, "", "  ")
	return mcp.NewToolResultText(string(b)), nil
}

func (s *service) get(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	noteID := req.GetString("note_id", "")
	data, status, err := nc.DoJSON("GET", notesAPI+"/"+noteID, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status == http.StatusNotFound {
		return mcp.NewToolResultError(fmt.Sprintf("Note %s not found", noteID)), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}

	var note map[string]any
	json.Unmarshal(data, &note)
	b, _ := json.MarshalIndent(note, "", "  ")
	return mcp.NewToolResultText(string(b)), nil
}

func (s *service) create(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	body := map[string]any{
		"title":   req.GetString("title", ""),
		"content": req.GetString("content", ""),
	}
	if cat := req.GetString("category", ""); cat != "" {
		body["category"] = cat
	}
	setFavorite(req, body)

	data, status, err := nc.DoJSON("POST", notesAPI, body)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}

	var note map[string]any
	json.Unmarshal(data, &note)
	b, _ := json.MarshalIndent(note, "", "  ")
	return mcp.NewToolResultText(string(b)), nil
}

func (s *service) update(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	noteID := req.GetString("note_id", "")
	etag := req.GetString("etag", "")

	body := map[string]any{}
	if v := req.GetString("title", ""); v != "" {
		body["title"] = v
	}
	if v := req.GetString("content", ""); v != "" {
		body["content"] = v
	}
	if v := req.GetString("category", ""); v != "" {
		body["category"] = v
	}
	setFavorite(req, body)

	bodyData, _ := json.Marshal(body)
	headers := map[string]string{
		"Content-Type": "application/json",
		"Accept":       "application/json",
		"If-Match":     fmt.Sprintf("%q", etag),
	}

	data, status, err := nc.DoRaw("PUT", notesAPI+"/"+noteID, bodyData, headers)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status == http.StatusPreconditionFailed {
		return mcp.NewToolResultError("ETag mismatch — the note was modified by someone else. Fetch the latest version and retry"), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}

	var note map[string]any
	json.Unmarshal(data, &note)
	b, _ := json.MarshalIndent(note, "", "  ")
	return mcp.NewToolResultText(string(b)), nil
}

func (s *service) appendContent(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	noteID := req.GetString("note_id", "")
	appendText := req.GetString("content", "")

	getData, status, err := nc.DoJSON("GET", notesAPI+"/"+noteID, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(getData))), nil
	}

	var note map[string]any
	json.Unmarshal(getData, &note)

	currentContent, _ := note["content"].(string)
	etag, _ := note["etag"].(string)
	newContent := currentContent + "\n---\n" + appendText

	bodyData, _ := json.Marshal(map[string]string{"content": newContent})
	headers := map[string]string{
		"Content-Type": "application/json",
		"Accept":       "application/json",
		"If-Match":     fmt.Sprintf("%q", etag),
	}

	data, status, err := nc.DoRaw("PUT", notesAPI+"/"+noteID, bodyData, headers)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}

	return mcp.NewToolResultText(fmt.Sprintf("Appended content to note %s", noteID)), nil
}

func (s *service) remove(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	noteID := req.GetString("note_id", "")
	if err := deleteNote(nc, noteID); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText(fmt.Sprintf("Note %s deleted", noteID)), nil
}

func (s *service) search(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	query := strings.ToLower(req.GetString("query", ""))

	data, status, err := nc.DoJSON("GET", notesAPI, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}

	var notes []map[string]any
	json.Unmarshal(data, &notes)

	var results []map[string]any
	for _, n := range notes {
		title, _ := n["title"].(string)
		content, _ := n["content"].(string)
		if strings.Contains(strings.ToLower(title), query) || strings.Contains(strings.ToLower(content), query) {
			results = append(results, map[string]any{
				"id":       n["id"],
				"title":    n["title"],
				"category": n["category"],
			})
		}
	}

	if len(results) == 0 {
		return mcp.NewToolResultText("No matching notes found"), nil
	}

	b, _ := json.MarshalIndent(results, "", "  ")
	return mcp.NewToolResultText(string(b)), nil
}

func (s *service) getAttachment(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	noteID := req.GetString("note_id", "")
	filename := req.GetString("filename", "")

	noteData, status, err := nc.DoJSON("GET", notesAPI+"/"+noteID, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d fetching note", status)), nil
	}

	var note map[string]any
	json.Unmarshal(noteData, &note)
	category, _ := note["category"].(string)

	path := fmt.Sprintf("/remote.php/webdav/Notes/%s/.attachments.%s/%s", category, noteID, filename)
	data, status, err := nc.DoRaw("GET", path, nil, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d fetching attachment", status)), nil
	}

	return mcp.NewToolResultText(fmt.Sprintf("Attachment %s (%d bytes)", filename, len(data))), nil
}

func Tools(reg *nextcloud.Registry) []server.ServerTool {
	s := &service{reg: reg}
	ip := mcp.WithString("instance", mcp.Description("Nextcloud instance name (optional, defaults to the default instance)"))

	return []server.ServerTool{
		{
			Tool: mcp.NewTool("nc_notes_list",
				mcp.WithDescription("List all notes"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				ip,
			),
			Handler: s.list,
		},
		{
			Tool: mcp.NewTool("nc_notes_get",
				mcp.WithDescription("Get a note by ID, including full content and etag"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("note_id", mcp.Description("Note ID (from nc_notes_list or nc_notes_search)"), mcp.Required()),
				ip,
			),
			Handler: s.get,
		},
		{
			Tool: mcp.NewTool("nc_notes_create",
				mcp.WithDescription("Create a new note"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("title", mcp.Description("Note title"), mcp.Required()),
				mcp.WithString("content", mcp.Description("Note content (markdown)"), mcp.Required()),
				mcp.WithString("category", mcp.Description("Category (folder-like grouping, e.g. 'Work')")),
				mcp.WithBoolean("favorite", mcp.Description("Mark the note as a favorite")),
				ip,
			),
			Handler: s.create,
		},
		{
			Tool: mcp.NewTool("nc_notes_update",
				mcp.WithDescription("Update an existing note (requires etag from nc_notes_get)"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("note_id", mcp.Description("Note ID (from nc_notes_list or nc_notes_search)"), mcp.Required()),
				mcp.WithString("etag", mcp.Description("Current ETag for conflict detection"), mcp.Required()),
				mcp.WithString("title", mcp.Description("New title")),
				mcp.WithString("content", mcp.Description("New content")),
				mcp.WithString("category", mcp.Description("New category")),
				mcp.WithBoolean("favorite", mcp.Description("Mark or unmark the note as a favorite")),
				ip,
			),
			Handler: s.update,
		},
		{
			Tool: mcp.NewTool("nc_notes_append",
				mcp.WithDescription("Append content to the end of an existing note, separated by a markdown rule (---). No etag required"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("note_id", mcp.Description("Note ID (from nc_notes_list or nc_notes_search)"), mcp.Required()),
				mcp.WithString("content", mcp.Description("Content to append"), mcp.Required()),
				ip,
			),
			Handler: s.appendContent,
		},
		{
			Tool: mcp.NewTool("nc_notes_delete",
				mcp.WithDescription("Delete a note permanently"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("note_id", mcp.Description("Note ID (from nc_notes_list or nc_notes_search)"), mcp.Required()),
				ip,
			),
			Handler: s.remove,
		},
		{
			Tool: mcp.NewTool("nc_notes_search",
				mcp.WithDescription("Search notes by title or content"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("query", mcp.Description("Search query"), mcp.Required()),
				ip,
			),
			Handler: s.search,
		},
		{
			Tool: mcp.NewTool("nc_notes_get_attachment",
				mcp.WithDescription("Get an attachment from a note via WebDAV"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("note_id", mcp.Description("Note ID (from nc_notes_list or nc_notes_search)"), mcp.Required()),
				mcp.WithString("filename", mcp.Description("Attachment filename"), mcp.Required()),
				ip,
			),
			Handler: s.getAttachment,
		},
		{
			Tool: mcp.NewTool("nc_notes_bulk",
				mcp.WithDescription("Update or delete many notes in a single call — the server loops over the IDs. Best effort: a note that fails does not stop the rest, and the result names the ones that failed"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("action", mcp.Description("What to do with every listed note"), mcp.Required(), mcp.Enum("update", "delete")),
				mcp.WithArray("note_ids", mcp.WithStringItems(), mcp.Description("Note IDs (from nc_notes_list or nc_notes_search); a comma-separated string is also accepted. At most 100 per call"), mcp.Required()),
				mcp.WithString("category", mcp.Description("New category for every note (update); an empty string moves them back to uncategorised")),
				mcp.WithBoolean("favorite", mcp.Description("Set or clear the favourite flag on every note (update)")),
				ip,
			),
			Handler: s.bulkNotes,
		},
	}
}
