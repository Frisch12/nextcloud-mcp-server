package files

import "testing"

func TestCompactShareKeepsUsefulFieldsOnly(t *testing.T) {
	share := map[string]any{
		"id":            "42",
		"share_type":    float64(3),
		"url":           "https://cloud.example/s/abc",
		"token":         "abc",
		"path":          "/Documents/report.md",
		"permissions":   float64(17),
		"note":          "",
		"expiration":    nil,
		"uid_owner":     "dfricke",
		"item_source":   "12345",
		"mail_send":     float64(0),
		"storage_id":    "home::dfricke",
		"file_parent":   float64(9),
		"parent":        nil,
		"item_type":     "file",
		"mimetype":      "text/markdown",
		"hide_download": float64(0),
	}

	got := compactShare(share)

	for _, k := range []string{"id", "share_type", "url", "token", "path", "permissions"} {
		if _, ok := got[k]; !ok {
			t.Errorf("field %q was dropped", k)
		}
	}
	// Empty and nil values carry no information and only cost context.
	for _, k := range []string{"note", "expiration"} {
		if _, ok := got[k]; ok {
			t.Errorf("empty field %q should have been dropped", k)
		}
	}
	for _, k := range []string{"uid_owner", "storage_id", "mimetype", "hide_download"} {
		if _, ok := got[k]; ok {
			t.Errorf("bookkeeping field %q should not be returned", k)
		}
	}
}
