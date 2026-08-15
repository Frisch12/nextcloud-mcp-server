package files

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
)

const sharesAPI = "/ocs/v2.php/apps/files_sharing/api/v1/shares"

// atoiArg converts a numeric tool argument. The share API takes these as JSON
// numbers and ignores them when they arrive as strings.
func atoiArg(v string) (int, error) {
	return strconv.Atoi(strings.TrimSpace(v))
}

// shareSummary are the fields worth returning. A share object carries around
// thirty, most of them internal bookkeeping that would only crowd the context.
var shareSummary = []string{
	"id", "share_type", "share_with", "share_with_displayname", "path",
	"permissions", "url", "token", "expiration", "note", "stime",
}

func compactShare(share map[string]any) map[string]any {
	out := map[string]any{}
	for _, k := range shareSummary {
		if v, ok := share[k]; ok && v != nil && v != "" {
			out[k] = v
		}
	}
	return out
}

func (s *service) shares(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	// share_id lands in the path of an authenticated request, so it is parsed as
	// a number instead of being pasted in: a value carrying "/" or ".." would
	// otherwise point the call at a different endpoint.
	shareID := ""
	if v := req.GetString("share_id", ""); v != "" {
		id, err := atoiArg(v)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("share_id must be numeric: %v", err)), nil
		}
		shareID = strconv.Itoa(id)
	}

	switch req.GetString("action", "") {
	case "list":
		q := url.Values{}
		if v := req.GetString("path", ""); v != "" {
			q.Set("path", v)
		}
		for _, flag := range []string{"reshares", "subfiles"} {
			if v, ok := req.GetArguments()[flag].(bool); ok && v {
				q.Set(flag, "true")
			}
		}
		path := sharesAPI
		if shareID != "" {
			path += "/" + shareID
		}
		if len(q) > 0 {
			path += "?" + q.Encode()
		}
		data, _, err := nc.DoOCS("GET", path, nil)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		var list []map[string]any
		if err := json.Unmarshal(data, &list); err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("parse shares: %v", err)), nil
		}
		compact := make([]map[string]any, len(list))
		for i, share := range list {
			compact[i] = compactShare(share)
		}
		out, _ := json.MarshalIndent(compact, "", "  ")
		return mcp.NewToolResultText(string(out)), nil

	case "create":
		path := req.GetString("path", "")
		shareType := req.GetString("share_type", "")
		if path == "" || shareType == "" {
			return mcp.NewToolResultError("path and share_type are required for action 'create'"), nil
		}
		st, err := atoiArg(shareType)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("share_type must be numeric (0=user, 1=group, 3=public link, 4=email): %v", err)), nil
		}
		body := map[string]any{"path": path, "shareType": st}
		if v := req.GetString("share_with", ""); v != "" {
			body["shareWith"] = v
		}
		if v := req.GetString("permissions", ""); v != "" {
			perms, err := atoiArg(v)
			if err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("permissions must be numeric: %v", err)), nil
			}
			body["permissions"] = perms
		}
		if v := req.GetString("password", ""); v != "" {
			body["password"] = v
		}
		if v := req.GetString("expire_date", ""); v != "" {
			body["expireDate"] = v
		}
		if v := req.GetString("note", ""); v != "" {
			body["note"] = v
		}
		if v, ok := req.GetArguments()["public_upload"].(bool); ok {
			body["publicUpload"] = fmt.Sprintf("%t", v)
		}
		return s.shareResult(nc, "POST", sharesAPI, body)

	case "update":
		if shareID == "" {
			return mcp.NewToolResultError("share_id is required for action 'update'"), nil
		}
		body := map[string]any{}
		if v := req.GetString("permissions", ""); v != "" {
			perms, err := atoiArg(v)
			if err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("permissions must be numeric: %v", err)), nil
			}
			body["permissions"] = perms
		}
		// On update an empty string is meaningful: it is how a password, an
		// expiry date or a note is removed again. Only arguments the caller
		// actually passed are forwarded.
		args := req.GetArguments()
		for arg, field := range map[string]string{
			"password": "password", "expire_date": "expireDate", "note": "note",
		} {
			if raw, present := args[arg]; present {
				if v, ok := raw.(string); ok {
					body[field] = v
				}
			}
		}
		if v, ok := args["public_upload"].(bool); ok {
			body["publicUpload"] = fmt.Sprintf("%t", v)
		}
		if len(body) == 0 {
			return mcp.NewToolResultError("action 'update' needs at least one of permissions, password, expire_date, note, public_upload"), nil
		}
		return s.shareResult(nc, "PUT", sharesAPI+"/"+shareID, body)

	case "delete":
		if shareID == "" {
			return mcp.NewToolResultError("share_id is required for action 'delete'"), nil
		}
		if _, _, err := nc.DoOCS("DELETE", sharesAPI+"/"+shareID, nil); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultText(fmt.Sprintf("Share %s deleted", shareID)), nil

	default:
		return mcp.NewToolResultError("action must be 'list', 'create', 'update', or 'delete'"), nil
	}
}

func (s *service) shareResult(nc shareClient, method, path string, body any) (*mcp.CallToolResult, error) {
	data, _, err := nc.DoOCS(method, path, body)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	var share map[string]any
	if err := json.Unmarshal(data, &share); err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("parse share: %v", err)), nil
	}
	out, _ := json.MarshalIndent(compactShare(share), "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

// shareClient is the slice of the Nextcloud client this file needs, which keeps
// shareResult unit-testable without a live server.
type shareClient interface {
	DoOCS(method, path string, body any) (json.RawMessage, int, error)
}

func shareTool(ip mcp.ToolOption) mcp.Tool {
	return mcp.NewTool("nc_files_shares",
		mcp.WithDescription("List or manage file shares. action 'list' (optional path/share_id), 'create' (path, share_type, share_with), 'update' (share_id + fields), 'delete' (share_id)"),
		mcp.WithReadOnlyHintAnnotation(false),
		// Annotations cannot vary per action, and one of them revokes a share.
		mcp.WithDestructiveHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(true),
		mcp.WithString("action", mcp.Description("'list', 'create', 'update', or 'delete'"), mcp.Required()),
		mcp.WithString("path", mcp.Description("File or folder path relative to the user's files root (required for create, filters the listing)")),
		mcp.WithString("share_type", mcp.Description("0=user, 1=group, 3=public link, 4=email, 7=circle, 10=Talk conversation (for create)")),
		mcp.WithString("share_with", mcp.Description("User ID, group ID or email address (for create; omit for a public link)")),
		mcp.WithString("permissions", mcp.Description("Permission bits: 1=read, 2=update, 4=create, 8=delete, 16=share, 31=all")),
		mcp.WithString("password", mcp.Description("Password protection for a public link")),
		mcp.WithString("expire_date", mcp.Description("Expiry date (YYYY-MM-DD)")),
		mcp.WithString("note", mcp.Description("Note shown to the recipient")),
		mcp.WithString("share_id", mcp.Description("Share ID (for update and delete, or to read a single share with 'list')")),
		mcp.WithBoolean("reshares", mcp.Description("For list: include shares created by other users")),
		mcp.WithBoolean("subfiles", mcp.Description("For list: include shares inside the given folder")),
		mcp.WithBoolean("public_upload", mcp.Description("Allow uploads into a public link share of a folder")),
		ip,
	)
}
