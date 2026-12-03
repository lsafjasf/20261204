package main

import (
	"errors"
	"fmt"
	"hash/fnv"
	"strings"
)

// MockClient answers compatibility checks and request executions with
// deterministic local responses. No network calls are made.
type MockClient struct {
	// FailOn marks substrings that make a request fail, used to
	// exercise the rollback path.
	FailOn []string
}

func NewMockClient() *MockClient {
	return &MockClient{FailOn: []string{"deprecated-feature", "removed-param"}}
}

// CheckCompatibility simulates running a dependency against the target
// version and reports whether the mock response is usable.
func (m *MockClient) CheckCompatibility(dep Dependency, to VersionConfig) (bool, string) {
	resp := m.Complete(to.ID, "compat-check:"+dep.Type+":"+dep.Name)
	for _, bad := range m.FailOn {
		if strings.Contains(dep.Detail, bad) || strings.Contains(dep.Name, bad) {
			return false, "mock: " + dep.Name + " uses removed capability on " + to.ID
		}
	}
	// Schemas and tools referencing removed params are incompatible.
	if (dep.Type == "schema" || dep.Type == "tool") && strings.Contains(dep.Detail, "removed") {
		return false, "mock: incompatible " + dep.Type + " " + dep.Name
	}
	return true, resp
}

// Complete returns a deterministic mock completion for a version.
func (m *MockClient) Complete(versionID, prompt string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(versionID + "\x00" + prompt))
	return fmt.Sprintf("mock-response[v=%s h=%08x]: ok", versionID, h.Sum32())
}

// Execute simulates a live request against a version config.
func (m *MockClient) Execute(versionID, prompt string) (string, error) {
	for _, bad := range m.FailOn {
		if strings.Contains(prompt, bad) {
			return "", errors.New("mock: version " + versionID + " rejected request: contains " + bad)
		}
	}
	return m.Complete(versionID, prompt), nil
}
