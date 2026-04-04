package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

const notesAPI = "/apps/notes/api/v1/notes"

func registerNotesTools(srv *server.MCPServer, reg *Registry) {
	instanceParam := mcp.WithString("instance", mcp.Description("Nextcloud instance name (optional, uses default if omitted)"))

	// ── nc_notes_list ──
	srv.AddTool(
		mcp.NewTool("nc_notes_list",
			mcp.WithDescription("List all notes, returning id, title, category, and modified date for each"),
			instanceParam,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			data, status, err := nc.doJSON("GET", notesAPI, nil)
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
					"modified": n["modified"],
				}
			}

			b, _ := json.MarshalIndent(compact, "", "  ")
			return mcp.NewToolResultText(string(b)), nil
		},
	)

	// ── nc_notes_get ──
	srv.AddTool(
		mcp.NewTool("nc_notes_get",
			mcp.WithDescription("Get a specific note by ID. Returns full content including etag for updates"),
			mcp.WithString("note_id", mcp.Description("Note ID"), mcp.Required()),
			instanceParam,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			noteID := req.GetString("note_id", "")
			data, status, err := nc.doJSON("GET", notesAPI+"/"+noteID, nil)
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
		},
	)

	// ── nc_notes_create ──
	srv.AddTool(
		mcp.NewTool("nc_notes_create",
			mcp.WithDescription("Create a new note"),
			mcp.WithString("title", mcp.Description("Note title"), mcp.Required()),
			mcp.WithString("content", mcp.Description("Note content (markdown)"), mcp.Required()),
			mcp.WithString("category", mcp.Description("Note category")),
			instanceParam,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			body := map[string]string{
				"title":   req.GetString("title", ""),
				"content": req.GetString("content", ""),
			}
			if cat := req.GetString("category", ""); cat != "" {
				body["category"] = cat
			}

			data, status, err := nc.doJSON("POST", notesAPI, body)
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
		},
	)

	// ── nc_notes_update ──
	srv.AddTool(
		mcp.NewTool("nc_notes_update",
			mcp.WithDescription("Update an existing note. Requires etag for optimistic locking (get it from nc_notes_get)"),
			mcp.WithString("note_id", mcp.Description("Note ID"), mcp.Required()),
			mcp.WithString("etag", mcp.Description("Current ETag for conflict detection"), mcp.Required()),
			mcp.WithString("title", mcp.Description("New title (omit to keep current)")),
			mcp.WithString("content", mcp.Description("New content (omit to keep current)")),
			mcp.WithString("category", mcp.Description("New category (omit to keep current)")),
			instanceParam,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			noteID := req.GetString("note_id", "")
			etag := req.GetString("etag", "")

			body := map[string]string{}
			if v := req.GetString("title", ""); v != "" {
				body["title"] = v
			}
			if v := req.GetString("content", ""); v != "" {
				body["content"] = v
			}
			if v := req.GetString("category", ""); v != "" {
				body["category"] = v
			}

			bodyData, _ := json.Marshal(body)
			headers := map[string]string{
				"Content-Type": "application/json",
				"Accept":       "application/json",
				"If-Match":     fmt.Sprintf("%q", etag),
			}

			data, status, err := nc.doRaw("PUT", notesAPI+"/"+noteID, bodyData, headers)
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
		},
	)

	// ── nc_notes_append ──
	srv.AddTool(
		mcp.NewTool("nc_notes_append",
			mcp.WithDescription("Append content to an existing note. Adds a separator between existing and new content"),
			mcp.WithString("note_id", mcp.Description("Note ID"), mcp.Required()),
			mcp.WithString("content", mcp.Description("Content to append"), mcp.Required()),
			instanceParam,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			noteID := req.GetString("note_id", "")
			appendContent := req.GetString("content", "")

			// Fetch current note
			getData, status, err := nc.doJSON("GET", notesAPI+"/"+noteID, nil)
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
			newContent := currentContent + "\n---\n" + appendContent

			body := map[string]string{"content": newContent}
			bodyData, _ := json.Marshal(body)
			headers := map[string]string{
				"Content-Type": "application/json",
				"Accept":       "application/json",
				"If-Match":     fmt.Sprintf("%q", etag),
			}

			data, status, err := nc.doRaw("PUT", notesAPI+"/"+noteID, bodyData, headers)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
			}

			return mcp.NewToolResultText(fmt.Sprintf("Appended content to note %s", noteID)), nil
		},
	)

	// ── nc_notes_delete ──
	srv.AddTool(
		mcp.NewTool("nc_notes_delete",
			mcp.WithDescription("Delete a note permanently"),
			mcp.WithString("note_id", mcp.Description("Note ID"), mcp.Required()),
			instanceParam,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			noteID := req.GetString("note_id", "")
			_, status, err := nc.doJSON("DELETE", notesAPI+"/"+noteID, nil)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusOK && status != http.StatusNoContent {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d deleting note %s", status, noteID)), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf("Note %s deleted", noteID)), nil
		},
	)

	// ── nc_notes_search ──
	srv.AddTool(
		mcp.NewTool("nc_notes_search",
			mcp.WithDescription("Search notes by title or content. Returns matching notes with id, title, category, and relevance"),
			mcp.WithString("query", mcp.Description("Search query"), mcp.Required()),
			instanceParam,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			query := strings.ToLower(req.GetString("query", ""))

			data, status, err := nc.doJSON("GET", notesAPI, nil)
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
		},
	)

	// ── nc_notes_get_attachment ──
	srv.AddTool(
		mcp.NewTool("nc_notes_get_attachment",
			mcp.WithDescription("Get a specific attachment from a note via WebDAV"),
			mcp.WithString("note_id", mcp.Description("Note ID"), mcp.Required()),
			mcp.WithString("filename", mcp.Description("Attachment filename"), mcp.Required()),
			instanceParam,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			noteID := req.GetString("note_id", "")
			filename := req.GetString("filename", "")

			// First get the note to find the category (needed for attachment path)
			noteData, status, err := nc.doJSON("GET", notesAPI+"/"+noteID, nil)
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
			data, status, err := nc.doRaw("GET", path, nil, nil)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d fetching attachment", status)), nil
			}

			return mcp.NewToolResultText(fmt.Sprintf("Attachment %s (%d bytes)", filename, len(data))), nil
		},
	)
}
