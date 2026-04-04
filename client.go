package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type NextcloudClient struct {
	baseURL  string
	username string
	password string
	http     *http.Client
}

func NewNextcloudClient(cfg InstanceConfig) *NextcloudClient {
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: cfg.Insecure,
		},
	}
	return &NextcloudClient{
		baseURL:  cfg.Host,
		username: cfg.Username,
		password: cfg.Password,
		http: &http.Client{
			Transport: transport,
			Timeout:   30 * time.Second,
		},
	}
}

func (c *NextcloudClient) do(method, path string, body io.Reader, headers map[string]string) ([]byte, int, error) {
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

// doJSON sends a JSON request and returns the raw response bytes.
func (c *NextcloudClient) doJSON(method, path string, body any) ([]byte, int, error) {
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

// doXML sends an XML request body and returns the raw XML response.
func (c *NextcloudClient) doXML(method, path string, body string, extraHeaders map[string]string) ([]byte, int, error) {
	headers := map[string]string{
		"Content-Type": "application/xml; charset=utf-8",
	}
	for k, v := range extraHeaders {
		headers[k] = v
	}

	var reader io.Reader
	if body != "" {
		reader = bytes.NewReader([]byte(body))
	}

	return c.do(method, path, reader, headers)
}

// doRaw sends raw bytes with custom headers.
func (c *NextcloudClient) doRaw(method, path string, body []byte, headers map[string]string) ([]byte, int, error) {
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

// doOCS sends an OCS API request, adds the required OCS header, and unwraps the envelope.
func (c *NextcloudClient) doOCS(method, path string, body any) (json.RawMessage, int, error) {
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
