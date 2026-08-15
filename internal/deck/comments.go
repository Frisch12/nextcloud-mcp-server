package deck

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/mark3labs/mcp-go/mcp"

	"nextcloud-mcp-go/internal/nextcloud"
)

// Card comments are the one part of Deck that lives on OCS routes rather than
// the /api/v1.0 REST tree, so they go through DoOCS and its envelope.
const deckCommentsAPI = "/ocs/v2.php/apps/deck/api/v1.0/cards"

func commentPath(cardID string, commentID string) string {
	if commentID == "" {
		return fmt.Sprintf("%s/%s/comments", deckCommentsAPI, cardID)
	}
	return fmt.Sprintf("%s/%s/comments/%s", deckCommentsAPI, cardID, commentID)
}

func (s *service) cardComments(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	cardID := req.GetString("card_id", "")
	if cardID == "" {
		return mcp.NewToolResultError("card_id is required"), nil
	}
	commentID := req.GetString("comment_id", "")
	message := req.GetString("message", "")

	switch req.GetString("action", "") {
	case "list":
		path := commentPath(cardID, "")
		q := url.Values{}
		if v := req.GetString("limit", ""); v != "" {
			q.Set("limit", v)
		}
		if v := req.GetString("offset", ""); v != "" {
			q.Set("offset", v)
		}
		if len(q) > 0 {
			path += "?" + q.Encode()
		}
		return ocsResult(nc, "GET", path, nil)

	case "create":
		if message == "" {
			return mcp.NewToolResultError("message is required for action 'create'"), nil
		}
		body := map[string]any{"message": message}
		if v := req.GetString("parent_id", ""); v != "" {
			parent, err := atoiArg(v)
			if err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("parent_id must be numeric: %v", err)), nil
			}
			body["parentId"] = parent
		}
		return ocsResult(nc, "POST", commentPath(cardID, ""), body)

	case "update":
		if commentID == "" || message == "" {
			return mcp.NewToolResultError("comment_id and message are required for action 'update'"), nil
		}
		return ocsResult(nc, "PUT", commentPath(cardID, commentID), map[string]any{"message": message})

	case "delete":
		if commentID == "" {
			return mcp.NewToolResultError("comment_id is required for action 'delete'"), nil
		}
		if _, _, err := nc.DoOCS("DELETE", commentPath(cardID, commentID), nil); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultText(fmt.Sprintf("Comment %s deleted", commentID)), nil

	default:
		return mcp.NewToolResultError("action must be 'list', 'create', 'update', or 'delete'"), nil
	}
}

func ocsResult(nc *nextcloud.Client, method, path string, body any) (*mcp.CallToolResult, error) {
	data, _, err := nc.DoOCS(method, path, body)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	var payload any
	json.Unmarshal(data, &payload)
	out, _ := json.MarshalIndent(payload, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}
