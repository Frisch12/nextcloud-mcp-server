package main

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
)

const webdavPath = "/remote.php/webdav"

func registerFilesTools(srv *server.MCPServer, reg *Registry) {
	ip := mcp.WithString("instance", mcp.Description("Nextcloud instance name (optional, uses default if omitted)"))

	// ── nc_files_list ──
	srv.AddTool(
		mcp.NewTool("nc_files_list",
			mcp.WithDescription("List files and directories in a path. Returns name, type, size, and modification time"),
			mcp.WithString("path", mcp.Description("Directory path (empty for root)")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			dirPath := req.GetString("path", "")
			fullPath := webdavPath + "/" + strings.TrimPrefix(dirPath, "/")
			body := buildPropfindBody("d:displayname", "d:getcontenttype", "d:getcontentlength", "d:getlastmodified", "d:resourcetype", "oc:fileid", "oc:favorite")
			data, status, err := nc.doXML("PROPFIND", fullPath, body, map[string]string{"Depth": "1"})
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusMultiStatus && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
			}
			ms, err := parseMultistatus(data)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			var items []map[string]any
			for i, r := range ms.Responses {
				if i == 0 {
					continue // Skip the directory itself
				}
				prop := extractPropOK(r)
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
		},
	)

	// ── nc_files_read ──
	srv.AddTool(
		mcp.NewTool("nc_files_read",
			mcp.WithDescription("Read file content. Text files return UTF-8 text, binary files return base64"),
			mcp.WithString("path", mcp.Description("File path"), mcp.Required()),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			filePath := webdavPath + "/" + strings.TrimPrefix(req.GetString("path", ""), "/")
			data, status, err := nc.doRaw("GET", filePath, nil, nil)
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
		},
	)

	// ── nc_files_write ──
	srv.AddTool(
		mcp.NewTool("nc_files_write",
			mcp.WithDescription("Write content to a file. Creates or overwrites"),
			mcp.WithString("path", mcp.Description("File path"), mcp.Required()),
			mcp.WithString("content", mcp.Description("File content (text, or base64 with content_type ending in ';base64')"), mcp.Required()),
			mcp.WithString("content_type", mcp.Description("MIME type (e.g., 'text/plain'). Add ';base64' suffix for binary")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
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
			_, status, err := nc.doRaw("PUT", filePath, body, headers)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusCreated && status != http.StatusNoContent && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d writing file", status)), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf("File written: %s (%d bytes)", req.GetString("path", ""), len(body))), nil
		},
	)

	// ── nc_files_mkdir ──
	srv.AddTool(
		mcp.NewTool("nc_files_mkdir",
			mcp.WithDescription("Create a directory"),
			mcp.WithString("path", mcp.Description("Directory path"), mcp.Required()),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			dirPath := webdavPath + "/" + strings.TrimPrefix(req.GetString("path", ""), "/")
			_, status, err := nc.doRaw("MKCOL", dirPath, nil, nil)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusCreated && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d creating directory", status)), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf("Directory created: %s", req.GetString("path", ""))), nil
		},
	)

	// ── nc_files_delete ──
	srv.AddTool(
		mcp.NewTool("nc_files_delete",
			mcp.WithDescription("Delete a file or directory"),
			mcp.WithString("path", mcp.Description("Path to delete"), mcp.Required()),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			fullPath := webdavPath + "/" + strings.TrimPrefix(req.GetString("path", ""), "/")
			_, status, err := nc.doRaw("DELETE", fullPath, nil, nil)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusNoContent && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d deleting", status)), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf("Deleted: %s", req.GetString("path", ""))), nil
		},
	)

	// ── nc_files_move ──
	srv.AddTool(
		mcp.NewTool("nc_files_move",
			mcp.WithDescription("Move or rename a file/directory"),
			mcp.WithString("source_path", mcp.Description("Source path"), mcp.Required()),
			mcp.WithString("destination_path", mcp.Description("Destination path"), mcp.Required()),
			mcp.WithBoolean("overwrite", mcp.Description("Overwrite if destination exists")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			src := webdavPath + "/" + strings.TrimPrefix(req.GetString("source_path", ""), "/")
			dst := nc.baseURL + webdavPath + "/" + strings.TrimPrefix(req.GetString("destination_path", ""), "/")
			overwrite := "F"
			if v, ok := req.GetArguments()["overwrite"].(bool); ok && v {
				overwrite = "T"
			}
			headers := map[string]string{"Destination": dst, "Overwrite": overwrite}
			_, status, err := nc.doRaw("MOVE", src, nil, headers)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusCreated && status != http.StatusNoContent && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d moving", status)), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf("Moved: %s -> %s", req.GetString("source_path", ""), req.GetString("destination_path", ""))), nil
		},
	)

	// ── nc_files_copy ──
	srv.AddTool(
		mcp.NewTool("nc_files_copy",
			mcp.WithDescription("Copy a file/directory"),
			mcp.WithString("source_path", mcp.Description("Source path"), mcp.Required()),
			mcp.WithString("destination_path", mcp.Description("Destination path"), mcp.Required()),
			mcp.WithBoolean("overwrite", mcp.Description("Overwrite if destination exists")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			src := webdavPath + "/" + strings.TrimPrefix(req.GetString("source_path", ""), "/")
			dst := nc.baseURL + webdavPath + "/" + strings.TrimPrefix(req.GetString("destination_path", ""), "/")
			overwrite := "F"
			if v, ok := req.GetArguments()["overwrite"].(bool); ok && v {
				overwrite = "T"
			}
			headers := map[string]string{"Destination": dst, "Overwrite": overwrite}
			_, status, err := nc.doRaw("COPY", src, nil, headers)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusCreated && status != http.StatusNoContent && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d copying", status)), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf("Copied: %s -> %s", req.GetString("source_path", ""), req.GetString("destination_path", ""))), nil
		},
	)

	// ── nc_files_search ──
	srv.AddTool(
		mcp.NewTool("nc_files_search",
			mcp.WithDescription("Search for files by name pattern, MIME type, or favorites"),
			mcp.WithString("name_pattern", mcp.Description("File name pattern with %% wildcard (e.g., '%%report%%')")),
			mcp.WithString("mime_type", mcp.Description("MIME type with %% wildcard (e.g., 'image/%%')")),
			mcp.WithBoolean("only_favorites", mcp.Description("Only return favorited files")),
			mcp.WithString("scope", mcp.Description("Directory to search in (empty for all files)")),
			mcp.WithString("limit", mcp.Description("Max results")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			scope := webdavPath + "/" + strings.TrimPrefix(req.GetString("scope", ""), "/")
			var conditions []string
			if v := req.GetString("name_pattern", ""); v != "" {
				conditions = append(conditions, buildSearchNameCondition(v))
			}
			if v := req.GetString("mime_type", ""); v != "" {
				conditions = append(conditions, buildSearchMimeCondition(v))
			}
			if v, ok := req.GetArguments()["only_favorites"].(bool); ok && v {
				conditions = append(conditions, buildSearchFavoriteCondition())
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

			body := buildSearchBody(scope, where, limit)
			data, status, err := nc.doXML("SEARCH", webdavPath, body, nil)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusMultiStatus && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
			}

			ms, err := parseMultistatus(data)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			var results []map[string]any
			for _, r := range ms.Responses {
				prop := extractPropOK(r)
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
		},
	)

	// ── nc_files_find_by_name ──
	srv.AddTool(
		mcp.NewTool("nc_files_find_by_name",
			mcp.WithDescription("Find files by name pattern"),
			mcp.WithString("pattern", mcp.Description("Name pattern with %% wildcard (e.g., '%%report%%')"), mcp.Required()),
			mcp.WithString("scope", mcp.Description("Directory to search in (empty for all)")),
			mcp.WithString("limit", mcp.Description("Max results")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			scope := webdavPath + "/" + strings.TrimPrefix(req.GetString("scope", ""), "/")
			limit := 50
			if l := req.GetString("limit", ""); l != "" {
				fmt.Sscanf(l, "%d", &limit)
			}
			body := buildSearchBody(scope, buildSearchNameCondition(req.GetString("pattern", "")), limit)
			data, status, err := nc.doXML("SEARCH", webdavPath, body, nil)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusMultiStatus && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d", status)), nil
			}
			ms, _ := parseMultistatus(data)
			var results []map[string]string
			if ms != nil {
				for _, r := range ms.Responses {
					prop := extractPropOK(r)
					if prop != nil {
						results = append(results, map[string]string{"name": prop.DisplayName, "href": r.Href, "size": prop.ContentLength})
					}
				}
			}
			out, _ := json.MarshalIndent(results, "", "  ")
			return mcp.NewToolResultText(string(out)), nil
		},
	)

	// ── nc_files_find_by_type ──
	srv.AddTool(
		mcp.NewTool("nc_files_find_by_type",
			mcp.WithDescription("Find files by MIME type"),
			mcp.WithString("mime_type", mcp.Description("MIME type with %% wildcard (e.g., 'image/%%')"), mcp.Required()),
			mcp.WithString("scope", mcp.Description("Directory to search in (empty for all)")),
			mcp.WithString("limit", mcp.Description("Max results")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			scope := webdavPath + "/" + strings.TrimPrefix(req.GetString("scope", ""), "/")
			limit := 50
			if l := req.GetString("limit", ""); l != "" {
				fmt.Sscanf(l, "%d", &limit)
			}
			body := buildSearchBody(scope, buildSearchMimeCondition(req.GetString("mime_type", "")), limit)
			data, status, err := nc.doXML("SEARCH", webdavPath, body, nil)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusMultiStatus && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d", status)), nil
			}
			ms, _ := parseMultistatus(data)
			var results []map[string]string
			if ms != nil {
				for _, r := range ms.Responses {
					prop := extractPropOK(r)
					if prop != nil {
						results = append(results, map[string]string{"name": prop.DisplayName, "href": r.Href, "type": prop.ContentType, "size": prop.ContentLength})
					}
				}
			}
			out, _ := json.MarshalIndent(results, "", "  ")
			return mcp.NewToolResultText(string(out)), nil
		},
	)

	// ── nc_files_favorites ──
	srv.AddTool(
		mcp.NewTool("nc_files_favorites",
			mcp.WithDescription("List all favorite files"),
			mcp.WithString("scope", mcp.Description("Directory to search in (empty for all)")),
			mcp.WithString("limit", mcp.Description("Max results")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			scope := webdavPath + "/" + strings.TrimPrefix(req.GetString("scope", ""), "/")
			limit := 50
			if l := req.GetString("limit", ""); l != "" {
				fmt.Sscanf(l, "%d", &limit)
			}
			body := buildSearchBody(scope, buildSearchFavoriteCondition(), limit)
			data, status, err := nc.doXML("SEARCH", webdavPath, body, nil)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusMultiStatus && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d", status)), nil
			}
			ms, _ := parseMultistatus(data)
			var results []map[string]string
			if ms != nil {
				for _, r := range ms.Responses {
					prop := extractPropOK(r)
					if prop != nil {
						results = append(results, map[string]string{"name": prop.DisplayName, "href": r.Href, "type": prop.ContentType, "size": prop.ContentLength})
					}
				}
			}
			out, _ := json.MarshalIndent(results, "", "  ")
			return mcp.NewToolResultText(string(out)), nil
		},
	)
}
