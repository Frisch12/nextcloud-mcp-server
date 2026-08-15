package deck

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mark3labs/mcp-go/mcp"
)

// Attachments use API v1.1, not the v1.0 the rest of this package talks to:
// v1.0 filters the listing down to type "deck_file" and drops attachments that
// reference a file in the user's Files app, and its display/delete routes carry
// no type segment.
const deckAttachmentAPI = "/apps/deck/api/v1.1"

// attachmentType selects the storage backend. "deck_file" is Deck's own upload
// folder and the only type this tool creates; "file" belongs to attachments
// pointing at the Files app, which can still be listed, downloaded and removed.
const defaultAttachmentType = "deck_file"

func (s *service) cardAttachments(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	// These IDs are pasted into the path of an authenticated request, so each
	// one is parsed as a number: a value carrying "/" or ".." would otherwise
	// redirect the call to a different endpoint.
	ids := map[string]int{}
	for _, name := range []string{"board_id", "stack_id", "card_id"} {
		v, err := atoiArg(req.GetString(name, ""))
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("%s must be numeric: %v", name, err)), nil
		}
		ids[name] = v
	}
	base := fmt.Sprintf("%s/boards/%d/stacks/%d/cards/%d/attachments",
		deckAttachmentAPI, ids["board_id"], ids["stack_id"], ids["card_id"])

	attachmentType := req.GetString("attachment_type", defaultAttachmentType)
	if attachmentType != "deck_file" && attachmentType != "file" {
		return mcp.NewToolResultError("attachment_type must be 'deck_file' or 'file'"), nil
	}
	attachmentID := ""
	if v := req.GetString("attachment_id", ""); v != "" {
		id, err := atoiArg(v)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("attachment_id must be numeric: %v", err)), nil
		}
		attachmentID = strconv.Itoa(id)
	}

	switch req.GetString("action", "") {
	case "list":
		data, status, err := nc.DoJSON("GET", base, nil)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		if status != http.StatusOK {
			return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
		}
		var list any
		if err := json.Unmarshal(data, &list); err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("parse attachments: %v", err)), nil
		}
		out, _ := json.MarshalIndent(list, "", "  ")
		return mcp.NewToolResultText(string(out)), nil

	case "upload":
		filename := req.GetString("filename", "")
		if filename == "" {
			return mcp.NewToolResultError("filename is required for action 'upload'"), nil
		}
		content, errResult := decodeContent(req)
		if errResult != nil {
			return errResult, nil
		}
		// "data" looks redundant next to the uploaded file, but the controller
		// signature is create(int $cardId, string $type, ?string $data): the
		// nullable type carries no default, so PHP treats it as required and
		// Nextcloud's dispatcher answers a missing one with an empty HTTP 400.
		fields := map[string]string{"type": defaultAttachmentType, "data": filename}
		data, status, err := nc.DoMultipart("POST", base, fields, "file", filename, content)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		if status != http.StatusOK && status != http.StatusCreated {
			return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
		}
		var attachment any
		if err := json.Unmarshal(data, &attachment); err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("parse attachment: %v", err)), nil
		}
		out, _ := json.MarshalIndent(attachment, "", "  ")
		return mcp.NewToolResultText(string(out)), nil

	case "download":
		if attachmentID == "" {
			return mcp.NewToolResultError("attachment_id is required for action 'download'"), nil
		}
		path := fmt.Sprintf("%s/%s/%s", base, attachmentType, attachmentID)
		data, status, err := nc.DoRaw("GET", path, nil, nil)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		if status != http.StatusOK {
			return mcp.NewToolResultError(fmt.Sprintf("HTTP %d fetching attachment", status)), nil
		}
		if utf8.Valid(data) {
			return mcp.NewToolResultText(string(data)), nil
		}
		return mcp.NewToolResultText(fmt.Sprintf("[binary, %d bytes, base64]\n%s", len(data), base64.StdEncoding.EncodeToString(data))), nil

	case "delete":
		if attachmentID == "" {
			return mcp.NewToolResultError("attachment_id is required for action 'delete'"), nil
		}
		path := fmt.Sprintf("%s/%s/%s", base, attachmentType, attachmentID)
		data, status, err := nc.DoJSON("DELETE", path, nil)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		if status != http.StatusOK && status != http.StatusNoContent {
			return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
		}
		return mcp.NewToolResultText(fmt.Sprintf("Attachment %s deleted", attachmentID)), nil

	default:
		return mcp.NewToolResultError("action must be 'list', 'upload', 'download', or 'delete'"), nil
	}
}

// decodeContent reads the upload payload, honouring the same ";base64" marker
// on content_type that nc_files_write uses.
func decodeContent(req mcp.CallToolRequest) ([]byte, *mcp.CallToolResult) {
	content := req.GetString("content", "")
	if strings.HasSuffix(req.GetString("content_type", ""), ";base64") {
		decoded, err := base64.StdEncoding.DecodeString(content)
		if err != nil {
			return nil, mcp.NewToolResultError(fmt.Sprintf("base64 decode: %v", err))
		}
		return decoded, nil
	}
	return []byte(content), nil
}
