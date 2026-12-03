package catalog

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"toolregistry/internal/registry"
)

func testRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	reg := registry.New()
	err := reg.Register(registry.ToolDescriptor{
		Name:               "weather.query",
		Version:            "2.1.0",
		ParamSchema:        registry.Schema{Type: "object"},
		ResultSchema:       registry.Schema{Type: "object"},
		Scopes:             []string{"weather:read"},
		CompatibleVersions: []string{"1.0"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func TestCatalogPage(t *testing.T) {
	srv := httptest.NewServer(Handler(testRegistry(t)))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/tools")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "weather.query") {
		t.Fatal("目录页应包含工具名")
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("Content-Type = %q", ct)
	}
}

func TestCatalogJSON(t *testing.T) {
	srv := httptest.NewServer(Handler(testRegistry(t)))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/tools")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var tools []registry.ToolDescriptor
	if err := json.NewDecoder(resp.Body).Decode(&tools); err != nil {
		t.Fatal(err)
	}
	if len(tools) != 1 || tools[0].Name != "weather.query" {
		t.Fatalf("tools = %+v", tools)
	}
}
