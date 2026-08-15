package nextcloud

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"os"
	"time"
)

type Client struct {
	baseURL  string
	username string
	password string
	location *time.Location
	http     *http.Client
}

func NewClient(cfg InstanceConfig) *Client {
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: cfg.Insecure,
		},
	}
	return &Client{
		baseURL:  cfg.Host,
		username: cfg.Username,
		password: cfg.Password,
		location: resolveLocation(cfg.Timezone),
		http: &http.Client{
			Transport: transport,
			Timeout:   30 * time.Second,
		},
	}
}

// resolveLocation turns a configured IANA timezone name into a *time.Location,
// falling back to $TZ and finally UTC. An unknown name must not be fatal — the
// server keeps working, times are then treated as UTC.
func resolveLocation(name string) *time.Location {
	for _, candidate := range []string{name, os.Getenv("TZ")} {
		if candidate == "" {
			continue
		}
		if loc, err := time.LoadLocation(candidate); err == nil {
			return loc
		}
	}
	return time.UTC
}

func (c *Client) Username() string { return c.username }
func (c *Client) BaseURL() string  { return c.baseURL }

// Location is the timezone naive datetimes from tool arguments are interpreted
// in, and that DAV responses are rendered back into.
func (c *Client) Location() *time.Location { return c.location }

func (c *Client) do(method, path string, body io.Reader, headers map[string]string) ([]byte, int, error) {
	url := c.baseURL + path
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		return nil, 0, fmt.Errorf("create request: %w", err)
	}
	req.SetBasicAuth(c.username, c.password)
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("request %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("read response: %w", err)
	}

	return data, resp.StatusCode, nil
}

// DoJSON sends a JSON request and returns the raw response bytes.
func (c *Client) DoJSON(method, path string, body any) ([]byte, int, error) {
	headers := map[string]string{
		"Content-Type": "application/json",
		"Accept":       "application/json",
	}

	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, 0, fmt.Errorf("marshal body: %w", err)
		}
		reader = bytes.NewReader(data)
	}

	return c.do(method, path, reader, headers)
}

// DoAppJSON talks to an app's *internal* route — the ones behind
// /index.php/apps/... that back the web UI, as opposed to the /api/ and /ocs/
// routes meant for clients. Some features live only there; Deck's card done flag
// is one of them.
//
// Those routes are not exempt from CSRF, and a request token is something only
// the web UI has. The way through is the OCS-APIRequest header: Nextcloud's
// Request::passesCSRFCheck() returns true as soon as it is present, before it
// ever looks for a token (server, lib/private/AppFramework/Http/Request.php).
// The response is a plain JSON body — no OCS envelope, despite the header.
func (c *Client) DoAppJSON(method, path string, body any) ([]byte, int, error) {
	headers := map[string]string{
		"Content-Type":   "application/json",
		"Accept":         "application/json",
		"OCS-APIRequest": "true",
	}

	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, 0, fmt.Errorf("marshal body: %w", err)
		}
		reader = bytes.NewReader(data)
	}

	return c.do(method, path, reader, headers)
}

// DoMultipart uploads a single file together with form fields as
// multipart/form-data — the shape PHP expects for $_FILES, which is how Deck
// takes card attachments.
func (c *Client) DoMultipart(method, path string, fields map[string]string, fileField, fileName string, content []byte) ([]byte, int, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)

	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			return nil, 0, fmt.Errorf("write field %s: %w", k, err)
		}
	}
	part, err := w.CreateFormFile(fileField, fileName)
	if err != nil {
		return nil, 0, fmt.Errorf("create form file: %w", err)
	}
	if _, err := part.Write(content); err != nil {
		return nil, 0, fmt.Errorf("write file content: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, 0, fmt.Errorf("close multipart writer: %w", err)
	}

	headers := map[string]string{
		"Content-Type":   w.FormDataContentType(),
		"Accept":         "application/json",
		"OCS-APIRequest": "true",
	}
	return c.do(method, path, &buf, headers)
}

// DoXML sends an XML request body and returns the raw XML response.
func (c *Client) DoXML(method, path string, body string, extraHeaders map[string]string) ([]byte, int, error) {
	headers := map[string]string{
		"Content-Type": "application/xml; charset=utf-8",
	}
	maps.Copy(headers, extraHeaders)

	var reader io.Reader
	if body != "" {
		reader = bytes.NewReader([]byte(body))
	}

	return c.do(method, path, reader, headers)
}

// DoRaw sends raw bytes with custom headers.
func (c *Client) DoRaw(method, path string, body []byte, headers map[string]string) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	return c.do(method, path, reader, headers)
}

// OCSResponse wraps the standard OCS API response envelope.
type OCSResponse struct {
	OCS struct {
		Meta struct {
			Status     string `json:"status"`
			StatusCode int    `json:"statuscode"`
			Message    string `json:"message"`
		} `json:"meta"`
		Data json.RawMessage `json:"data"`
	} `json:"ocs"`
}

// DoOCS sends an OCS API request, adds the required OCS header, and unwraps the envelope.
func (c *Client) DoOCS(method, path string, body any) (json.RawMessage, int, error) {
	headers := map[string]string{
		"OCS-APIRequest": "true",
		"Accept":         "application/json",
	}

	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, 0, fmt.Errorf("marshal body: %w", err)
		}
		reader = bytes.NewReader(data)
		headers["Content-Type"] = "application/json"
	}

	respData, status, err := c.do(method, path, reader, headers)
	if err != nil {
		return nil, status, err
	}

	if status < 200 || status >= 300 {
		return nil, status, fmt.Errorf("OCS request %s %s returned %d: %s", method, path, status, string(respData))
	}

	var ocs OCSResponse
	if err := json.Unmarshal(respData, &ocs); err != nil {
		return nil, status, fmt.Errorf("parse OCS response: %w", err)
	}

	if ocs.OCS.Meta.StatusCode != 100 && ocs.OCS.Meta.StatusCode != 200 {
		return nil, ocs.OCS.Meta.StatusCode, fmt.Errorf("OCS error %d: %s", ocs.OCS.Meta.StatusCode, ocs.OCS.Meta.Message)
	}

	return ocs.OCS.Data, status, nil
}
