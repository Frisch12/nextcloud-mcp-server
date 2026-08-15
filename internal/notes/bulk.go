package notes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/mark3labs/mcp-go/mcp"

	"nextcloud-mcp-go/internal/bulk"
	"nextcloud-mcp-go/internal/nextcloud"
)

// deleteNote removes a single note.
func deleteNote(nc *nextcloud.Client, noteID string) error {
	_, status, err := nc.DoJSON("DELETE", notesAPI+"/"+noteID, nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK && status != http.StatusNoContent {
		return fmt.Errorf("HTTP %d deleting note", status)
	}
	return nil
}

// patchNote writes body to a note. The Notes API expects an If-Match header, so
// the note's current etag is fetched first — the same protection the single-note
// tool gets from the caller-supplied etag, at the cost of one extra request.
func patchNote(nc *nextcloud.Client, noteID string, body map[string]any) error {
	data, status, err := nc.DoJSON("GET", notesAPI+"/"+noteID, nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("HTTP %d fetching note", status)
	}
	var current struct {
		Etag string `json:"etag"`
	}
	if err := json.Unmarshal(data, &current); err != nil {
		return fmt.Errorf("parse note: %v", err)
	}

	bodyData, _ := json.Marshal(body)
	headers := map[string]string{
		"Content-Type": "application/json",
		"Accept":       "application/json",
		"If-Match":     fmt.Sprintf("%q", current.Etag),
	}
	data, status, err = nc.DoRaw("PUT", notesAPI+"/"+noteID, bodyData, headers)
	if err != nil {
		return err
	}
	if status == http.StatusPreconditionFailed {
		return fmt.Errorf("etag mismatch — the note was modified in the meantime")
	}
	if status != http.StatusOK {
		return fmt.Errorf("HTTP %d: %s", status, string(data))
	}
	return nil
}

// bulkNotes runs one action over a list of notes. Content and title are not
// offered: writing the same body into every note is not a bulk edit, it is a
// data loss waiting to happen.
func (s *service) bulkNotes(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	action := req.GetString("action", "")
	if action != "update" && action != "delete" {
		return mcp.NewToolResultError(fmt.Sprintf("unknown action %q, want update or delete", action)), nil
	}
	noteIDs, err := bulk.IntList(req, "note_ids")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	body := map[string]any{}
	if action == "update" {
		// Read the key rather than the value: an empty category is a valid
		// request ("move these notes back to uncategorised").
		if v, ok := req.GetArguments()["category"].(string); ok {
			body["category"] = v
		}
		setFavorite(req, body)
		if len(body) == 0 {
			return mcp.NewToolResultError("update needs at least one of category, favorite"), nil
		}
	}

	res := &bulk.Result{}
	for _, noteID := range noteIDs {
		var err error
		if action == "delete" {
			err = deleteNote(nc, noteID)
		} else {
			err = patchNote(nc, noteID, body)
		}
		if err != nil {
			res.Fail(noteID, err.Error())
			continue
		}
		res.OK(noteID)
	}
	return res.Text(action, "notes"), nil
}
