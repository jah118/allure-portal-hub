// Package storage is the HTTP client for the private Allure Report Storage service.
package storage

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

type Client struct {
	URL, Bootstrap, ReportOrigin, ManagementToken string
	HTTP                                          *http.Client
}

func New(base, bootstrap, origin string) *Client {
	return &Client{
		URL:          base,
		Bootstrap:    bootstrap,
		ReportOrigin: origin,
		HTTP: &http.Client{
			Timeout:       3 * time.Minute,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Request sends one authenticated request to Storage; the caller closes the response body.
func (c *Client) Request(ctx context.Context, method, path, token string, body io.Reader, length int64) (*http.Response, error) {
	if length == 0 && body != nil {
		body = http.NoBody
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL+path, body)
	if err != nil {
		return nil, err
	}
	req.ContentLength = length
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return c.HTTP.Do(req)
}

// JSON sends input as JSON and decodes a 2xx response into output; both may be nil.
func (c *Client) JSON(ctx context.Context, method, path, token string, input, output any) (int, error) {
	var data []byte
	if input != nil {
		var err error
		if data, err = json.Marshal(input); err != nil {
			return 0, err
		}
	}
	res, err := c.Request(ctx, method, path, token, bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		return res.StatusCode, fmt.Errorf("storage returned HTTP %d", res.StatusCode)
	}
	if output != nil {
		err = json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(output)
	}
	return res.StatusCode, err
}

// MintToken issues a native Storage access token and checks that it points at the report origin.
func (c *Client) MintToken(ctx context.Context) (string, error) {
	var out struct {
		Token string `json:"access_token"`
	}
	if _, err := c.JSON(ctx, http.MethodPost, "/api/token", c.Bootstrap, nil, &out); err != nil {
		return "", err
	}
	// The client discovers its endpoint from the native token; fail closed on a misconfigured PUBLIC_URL.
	parts := bytes.Split([]byte(out.Token), []byte("."))
	if len(parts) != 3 || string(parts[0]) != "ars1" {
		return "", errors.New("storage returned an invalid token")
	}
	b, err := base64.RawURLEncoding.DecodeString(string(parts[1]))
	if err != nil {
		return "", err
	}
	var payload struct {
		URL string `json:"url"`
	}
	if err = json.Unmarshal(b, &payload); err != nil {
		return "", err
	}
	if payload.URL != c.ReportOrigin {
		return "", errors.New("storage PUBLIC_URL must equal REPORT_BASE_URL")
	}
	return out.Token, nil
}

// MainBranch tells Storage which branch a project's history falls back to.
func (c *Client) MainBranch(ctx context.Context, slug, branch string) error {
	input := map[string]string{"repo": slug, "mainBranch": branch}
	_, err := c.JSON(ctx, http.MethodPost, "/api/projects/main-branch", c.Bootstrap, input, nil)
	return err
}

// Probe reports whether a report's entrypoint exists in Storage.
func (c *Client) Probe(ctx context.Context, id string) (bool, int, error) {
	res, err := c.Request(ctx, http.MethodGet, "/"+url.PathEscape(id), "", nil, 0)
	if err != nil {
		return false, 0, err
	}
	defer res.Body.Close()
	io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	switch res.StatusCode {
	case http.StatusNotFound:
		return false, res.StatusCode, nil
	case http.StatusOK, http.StatusFound:
		return true, res.StatusCode, nil
	default:
		return false, res.StatusCode, fmt.Errorf("storage probe returned HTTP %d", res.StatusCode)
	}
}
