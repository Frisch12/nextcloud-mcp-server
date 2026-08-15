package nextcloud

import (
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
)

func testClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return NewClient(InstanceConfig{Host: srv.URL, Username: "user", Password: "pw"})
}

// The whole point of DoAppJSON is that header: without it Nextcloud rejects
// internal app routes with a CSRF error.
func TestDoAppJSONSendsOCSHeader(t *testing.T) {
	var got string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("OCS-APIRequest")
		w.Write([]byte(`{"ok":true}`))
	})

	if _, status, err := c.DoAppJSON("PUT", "/index.php/apps/deck/cards/1/done", nil); err != nil || status != http.StatusOK {
		t.Fatalf("DoAppJSON: status %d, err %v", status, err)
	}
	if got != "true" {
		t.Errorf("OCS-APIRequest header = %q, want \"true\"", got)
	}
}

func TestDoMultipartSendsFileAndFields(t *testing.T) {
	var (
		fields   = map[string]string{}
		fileName string
		content  string
	)
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil {
			t.Errorf("parse content type: %v", err)
			return
		}
		mr := multipart.NewReader(r.Body, params["boundary"])
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Errorf("next part: %v", err)
				return
			}
			data, _ := io.ReadAll(part)
			if part.FileName() != "" {
				fileName, content = part.FileName(), string(data)
				continue
			}
			fields[part.FormName()] = string(data)
		}
		w.Write([]byte(`{}`))
	})

	_, status, err := c.DoMultipart("POST", "/upload",
		map[string]string{"type": "deck_file"}, "file", "notes.md", []byte("# hello"))
	if err != nil || status != http.StatusOK {
		t.Fatalf("DoMultipart: status %d, err %v", status, err)
	}

	if fields["type"] != "deck_file" {
		t.Errorf("form field type = %q, want \"deck_file\"", fields["type"])
	}
	if fileName != "notes.md" {
		t.Errorf("file name = %q, want \"notes.md\"", fileName)
	}
	if content != "# hello" {
		t.Errorf("file content = %q, want \"# hello\"", content)
	}
}

func TestDoMultipartPreservesBinaryContent(t *testing.T) {
	binary := []byte{0x00, 0xff, 0x1b, 0x7f, 0x00}
	var got []byte
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		mr := multipart.NewReader(r.Body, params["boundary"])
		for {
			part, err := mr.NextPart()
			if err != nil {
				break
			}
			if part.FileName() != "" {
				got, _ = io.ReadAll(part)
			}
		}
		w.Write([]byte(`{}`))
	})

	if _, _, err := c.DoMultipart("POST", "/upload", nil, "file", "logo.png", binary); err != nil {
		t.Fatalf("DoMultipart: %v", err)
	}
	if string(got) != string(binary) {
		t.Errorf("binary payload was altered: got % x, want % x", got, binary)
	}
}
