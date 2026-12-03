package llm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"sync"
)

// MockResponse is one canned model output. Sensitive samples live here in a
// local file so response-side re-scanning has realistic data to catch.
type MockResponse struct {
	Model   string `json:"model"`
	Purpose string `json:"purpose"`
	Content string `json:"content"`
}

// Client is a fully local stand-in for a remote model API. No network calls.
type Client struct {
	mu        sync.Mutex
	responses map[string]MockResponse
	fallback  string
}

func NewClient(path string) (*Client, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read mock responses: %w", err)
	}
	var doc struct {
		Fallback  string         `json:"fallback"`
		Responses []MockResponse `json:"responses"`
	}
	if err := json.NewDecoder(bytes.NewReader(raw)).Decode(&doc); err != nil {
		return nil, fmt.Errorf("parse mock responses: %w", err)
	}
	c := &Client{responses: map[string]MockResponse{}, fallback: doc.Fallback}
	for _, r := range doc.Responses {
		c.responses[r.Model+"|"+r.Purpose] = r
	}
	return c, nil
}

// Complete returns the canned content for the model/purpose pair. The payload
// is accepted to mirror a real client signature; it is never sent anywhere.
func (c *Client) Complete(modelName, purpose string, _ map[string]any) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if r, ok := c.responses[modelName+"|"+purpose]; ok {
		return r.Content, nil
	}
	if r, ok := c.responses[modelName+"|*"]; ok {
		return r.Content, nil
	}
	if c.fallback != "" {
		return c.fallback, nil
	}
	return "", fmt.Errorf("no mock response configured for model=%q purpose=%q", modelName, purpose)
}
