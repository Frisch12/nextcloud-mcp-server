package files

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"nextcloud-mcp-go/internal/dav"
	"nextcloud-mcp-go/internal/nextcloud"
)

const (
	webdavPath = "/remote.php/webdav"
	// Nextcloud registers the SEARCH plugin on the /remote.php/dav/ endpoint
	// only; issuing SEARCH against /remote.php/webdav answers HTTP 501
	// ("no plugin willing to handle this SEARCH method"). Scope hrefs are then
	// relative to the dav root, i.e. /files/{username}/....
	davPath = "/remote.php/dav/"
)

type service struct {
	reg *nextcloud.Registry
}

func (s *service) list(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	dirPath := req.GetString("path", "")
	fullPath := webdavPath + "/" + strings.TrimPrefix(dirPath, "/")
	body := dav.BuildPropfindBody("d:displayname", "d:getcontenttype", "d:getcontentlength", "d:getlastmodified", "d:resourcetype", "oc:fileid", "oc:favorite")
	data, status, err := nc.DoXML("PROPFIND", fullPath, body, map[string]string{"Depth": "1"})
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusMultiStatus && status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}
	ms, err := dav.ParseMultistatus(data)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	items := []map[string]any{}
	for i, r := range ms.Responses {
		if i == 0 {
			continue // Skip the directory itself
		}
		prop := dav.ExtractPropOK(r)
		if prop == nil {
			continue
		}
		itemType := "file"
		if prop.ResourceType.Collection != nil {
			itemType = "directory"
		}
		items = append(items, map[string]any{
			"name":          prop.DisplayName,
			"href":          r.Href,
			"type":          itemType,
			"content_type":  prop.ContentType,
			"size":          prop.ContentLength,
			"last_modified": prop.LastModified,
			"favorite":      prop.Favorite == "1",
		})
	}
	out, _ := json.MarshalIndent(items, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) read(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	filePath := webdavPath + "/" + strings.TrimPrefix(req.GetString("path", ""), "/")
	data, status, err := nc.DoRaw("GET", filePath, nil, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status == http.StatusNotFound {
		return mcp.NewToolResultError("File not found"), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d", status)), nil
	}
	if utf8.Valid(data) {
		return mcp.NewToolResultText(string(data)), nil
	}
	return mcp.NewToolResultText(fmt.Sprintf("[binary, %d bytes, base64]\n%s", len(data), base64.StdEncoding.EncodeToString(data))), nil
}

func (s *service) write(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	filePath := webdavPath + "/" + strings.TrimPrefix(req.GetString("path", ""), "/")
	content := req.GetString("content", "")
	contentType := req.GetString("content_type", "text/plain")

	var body []byte
	if strings.HasSuffix(contentType, ";base64") {
		decoded, err := base64.StdEncoding.DecodeString(content)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("base64 decode: %v", err)), nil
		}
		body = decoded
		contentType = strings.TrimSuffix(contentType, ";base64")
	} else {
		body = []byte(content)
	}

	headers := map[string]string{"Content-Type": contentType}
	_, status, err := nc.DoRaw("PUT", filePath, body, headers)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusCreated && status != http.StatusNoContent && status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d writing file", status)), nil
	}
	return mcp.NewToolResultText(fmt.Sprintf("File written: %s (%d bytes)", req.GetString("path", ""), len(body))), nil
}

func (s *service) mkdir(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	dirPath := webdavPath + "/" + strings.TrimPrefix(req.GetString("path", ""), "/")
	_, status, err := nc.DoRaw("MKCOL", dirPath, nil, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusCreated && status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d creating directory", status)), nil
	}
	return mcp.NewToolResultText(fmt.Sprintf("Directory created: %s", req.GetString("path", ""))), nil
}

func (s *service) remove(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if err := removePath(nc, req.GetString("path", "")); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText(fmt.Sprintf("Deleted: %s", req.GetString("path", ""))), nil
}

func (s *service) move(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	overwrite, _ := req.GetArguments()["overwrite"].(bool)
	if err := transferPath(nc, "MOVE", req.GetString("source_path", ""), req.GetString("destination_path", ""), overwrite); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText(fmt.Sprintf("Moved: %s -> %s", req.GetString("source_path", ""), req.GetString("destination_path", ""))), nil
}

func (s *service) copyFile(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	overwrite, _ := req.GetArguments()["overwrite"].(bool)
	if err := transferPath(nc, "COPY", req.GetString("source_path", ""), req.GetString("destination_path", ""), overwrite); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText(fmt.Sprintf("Copied: %s -> %s", req.GetString("source_path", ""), req.GetString("destination_path", ""))), nil
}

func (s *service) search(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	scope := strings.TrimSuffix("/files/"+nc.Username()+"/"+strings.TrimPrefix(req.GetString("scope", ""), "/"), "/")
	var conditions []string
	if v := req.GetString("name_pattern", ""); v != "" {
		conditions = append(conditions, dav.BuildSearchNameCondition(v))
	}
	if v := req.GetString("mime_type", ""); v != "" {
		conditions = append(conditions, dav.BuildSearchMimeCondition(v))
	}
	if v, ok := req.GetArguments()["only_favorites"].(bool); ok && v {
		conditions = append(conditions, dav.BuildSearchFavoriteCondition())
	}
	if len(conditions) == 0 {
		return mcp.NewToolResultError("At least one search condition (name_pattern, mime_type, or only_favorites) is required"), nil
	}

	where := conditions[0]
	if len(conditions) > 1 {
		where = "<d:and>" + strings.Join(conditions, "") + "</d:and>"
	}

	limit := 50
	if l := req.GetString("limit", ""); l != "" {
		fmt.Sscanf(l, "%d", &limit)
	}

	body := dav.BuildSearchBody(scope, where, limit)
	data, status, err := nc.DoXML("SEARCH", davPath, body, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusMultiStatus && status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}

	ms, err := dav.ParseMultistatus(data)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	results := []map[string]any{}
	for _, r := range ms.Responses {
		prop := dav.ExtractPropOK(r)
		if prop == nil {
			continue
		}
		results = append(results, map[string]any{
			"name":          prop.DisplayName,
			"href":          r.Href,
			"content_type":  prop.ContentType,
			"size":          prop.ContentLength,
			"last_modified": prop.LastModified,
			"favorite":      prop.Favorite == "1",
		})
	}
	out, _ := json.MarshalIndent(results, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

// Tools returns all file management tools.
func Tools(reg *nextcloud.Registry) []server.ServerTool {
	s := &service{reg: reg}
	ip := mcp.WithString("instance", mcp.Description("Nextcloud instance name (optional, defaults to the default instance)"))

	return []server.ServerTool{
		// ── nc_files_list ──
		{
			Tool: mcp.NewTool("nc_files_list",
				mcp.WithDescription("List files and directories in a path. Returns name, type, size, and modification time"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("path", mcp.Description("Directory path relative to the user's files root (empty for root)")),
				ip,
			),
			Handler: s.list,
		},

		// ── nc_files_read ──
		{
			Tool: mcp.NewTool("nc_files_read",
				mcp.WithDescription("Read file content. Text files return UTF-8 text, binary files return base64"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("path", mcp.Description("File path relative to the user's files root (e.g. 'Documents/report.md')"), mcp.Required()),
				ip,
			),
			Handler: s.read,
		},

		// ── nc_files_write ──
		{
			Tool: mcp.NewTool("nc_files_write",
				mcp.WithDescription("Write content to a file. Creates or overwrites"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("path", mcp.Description("File path relative to the user's files root (e.g. 'Documents/report.md')"), mcp.Required()),
				mcp.WithString("content", mcp.Description("File content (text, or base64 with content_type ending in ';base64')"), mcp.Required()),
				mcp.WithString("content_type", mcp.Description("MIME type (e.g., 'text/plain'). Add ';base64' suffix for binary")),
				ip,
			),
			Handler: s.write,
		},

		// ── nc_files_mkdir ──
		{
			Tool: mcp.NewTool("nc_files_mkdir",
				mcp.WithDescription("Create a directory"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("path", mcp.Description("Directory path"), mcp.Required()),
				ip,
			),
			Handler: s.mkdir,
		},

		// ── nc_files_delete ──
		{
			Tool: mcp.NewTool("nc_files_delete",
				mcp.WithDescription("Delete a file or directory"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("path", mcp.Description("Path to delete"), mcp.Required()),
				ip,
			),
			Handler: s.remove,
		},

		// ── nc_files_move ──
		{
			Tool: mcp.NewTool("nc_files_move",
				mcp.WithDescription("Move or rename a file/directory"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("source_path", mcp.Description("Source path"), mcp.Required()),
				mcp.WithString("destination_path", mcp.Description("Destination path"), mcp.Required()),
				mcp.WithBoolean("overwrite", mcp.Description("Overwrite if destination exists")),
				ip,
			),
			Handler: s.move,
		},

		// ── nc_files_copy ──
		{
			Tool: mcp.NewTool("nc_files_copy",
				mcp.WithDescription("Copy a file/directory"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("source_path", mcp.Description("Source path"), mcp.Required()),
				mcp.WithString("destination_path", mcp.Description("Destination path"), mcp.Required()),
				mcp.WithBoolean("overwrite", mcp.Description("Overwrite if destination exists")),
				ip,
			),
			Handler: s.copyFile,
		},

		// ── nc_files_search ──
		{
			Tool: mcp.NewTool("nc_files_search",
				mcp.WithDescription("Search for files by name pattern, MIME type, or favorites"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("name_pattern", mcp.Description("File name pattern with % wildcard (e.g., '%report%')")),
				mcp.WithString("mime_type", mcp.Description("MIME type with % wildcard (e.g., 'image/%')")),
				mcp.WithBoolean("only_favorites", mcp.Description("Only return favorited files")),
				mcp.WithString("scope", mcp.Description("Directory to search in (empty for all files)")),
				mcp.WithString("limit", mcp.Description("Max results")),
				ip,
			),
			Handler: s.search,
		},

		// ── nc_files_shares ──
		{
			Tool:    shareTool(ip),
			Handler: s.shares,
		},

		// ── nc_files_bulk ──
		{
			Tool: mcp.NewTool("nc_files_bulk",
				mcp.WithDescription("Delete, move or copy many files in a single call — the server loops over the paths. move and copy keep each file's name and only change its directory. Best effort: a file that fails does not stop the rest, and the result names the ones that failed"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("action", mcp.Description("What to do with every listed path"), mcp.Required(), mcp.Enum("delete", "move", "copy")),
				mcp.WithArray("paths", mcp.WithStringItems(), mcp.Description("Paths relative to the files root, e.g. 'Documents/report.md'. At most 100 per call. Pass an array — a comma-separated string works too, but file names may contain commas"), mcp.Required()),
				mcp.WithString("destination_dir", mcp.Description("Target directory (move, copy); it has to exist already")),
				mcp.WithBoolean("overwrite", mcp.Description("Overwrite existing files at the destination (move, copy; default false)")),
				ip,
			),
			Handler: s.bulkFiles,
		},
	}
}
