package mock

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	BaseURL string
	HTTP    *http.Client
}

func NewClient(baseURL string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		HTTP: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

func (c *Client) Recognize(ctx context.Context, req FormatRequest) (FormatResponse, error) {
	var response FormatResponse
	if err := c.post(ctx, "/v1/format", req, &response); err != nil {
		return FormatResponse{}, err
	}
	return response, nil
}

func (c *Client) RecommendCompatibility(ctx context.Context, req CompatibilityRequest) (CompatibilityResponse, error) {
	var response CompatibilityResponse
	if err := c.post(ctx, "/v1/compatibility", req, &response); err != nil {
		return CompatibilityResponse{}, err
	}
	return response, nil
}

func (c *Client) post(ctx context.Context, path string, body, target any) error {
	if c.BaseURL == "" {
		return fmt.Errorf("local mock URL is empty")
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("encode mock request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("create mock request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("call local mock %s: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		message, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return fmt.Errorf("local mock %s returned %s: %s", path, resp.Status, strings.TrimSpace(string(message)))
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(target); err != nil {
		return fmt.Errorf("decode mock response %s: %w", path, err)
	}
	return nil
}
