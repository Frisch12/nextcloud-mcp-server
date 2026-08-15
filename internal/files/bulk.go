package files

import (
	"context"
	"fmt"
	"net/http"
	"path"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"

	"nextcloud-mcp-go/internal/bulk"
	"nextcloud-mcp-go/internal/nextcloud"
)

// removePath deletes one file or directory.
func removePath(nc *nextcloud.Client, p string) error {
	_, status, err := nc.DoRaw("DELETE", webdavPath+"/"+strings.TrimPrefix(p, "/"), nil, nil)
	if err != nil {
		return err
	}
	if status != http.StatusNoContent && status != http.StatusOK {
		return fmt.Errorf("HTTP %d deleting", status)
	}
	return nil
}

// transferPath runs a WebDAV MOVE or COPY. The destination is an absolute URL,
// which is what the Destination header expects.
func transferPath(nc *nextcloud.Client, method, src, dst string, overwrite bool) error {
	flag := "F"
	if overwrite {
		flag = "T"
	}
	headers := map[string]string{
		"Destination": nc.BaseURL() + webdavPath + "/" + strings.TrimPrefix(dst, "/"),
		"Overwrite":   flag,
	}
	_, status, err := nc.DoRaw(method, webdavPath+"/"+strings.TrimPrefix(src, "/"), nil, headers)
	if err != nil {
		return err
	}
	if status != http.StatusCreated && status != http.StatusNoContent && status != http.StatusOK {
		return fmt.Errorf("HTTP %d (%s)", status, strings.ToLower(method))
	}
	return nil
}

// bulkFiles runs one action over a list of paths. move and copy keep each
// file's name and only change the directory — a bulk call cannot give twenty
// files one target name.
func (s *service) bulkFiles(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	action := req.GetString("action", "")
	if action != "delete" && action != "move" && action != "copy" {
		return mcp.NewToolResultError(fmt.Sprintf("unknown action %q, want delete, move or copy", action)), nil
	}
	paths, err := bulk.List(req, "paths")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	for _, p := range paths {
		if err := bulk.SafePath("paths", p); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
	}

	destDir := ""
	if action != "delete" {
		destDir = strings.Trim(req.GetString("destination_dir", ""), "/")
		if err := bulk.SafePath("destination_dir", destDir); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
	}
	overwrite, _ := req.GetArguments()["overwrite"].(bool)

	method := "MOVE"
	if action == "copy" {
		method = "COPY"
	}

	res := &bulk.Result{}
	for _, p := range paths {
		var err error
		if action == "delete" {
			err = removePath(nc, p)
		} else {
			err = transferPath(nc, method, p, destDir+"/"+path.Base(strings.TrimSuffix(p, "/")), overwrite)
		}
		if err != nil {
			res.Fail(p, err.Error())
			continue
		}
		res.OK(p)
	}
	return res.Text(action, "files"), nil
}
