package negotiate

import (
	"testing"

	"toolregistry/internal/mockprobe"
	"toolregistry/internal/registry"
)

func testProber() *mockprobe.Prober {
	p := mockprobe.NewProber()
	p.Advertise(registry.ToolDescriptor{
		Name:               "weather.query",
		Version:            "2.1.0",
		Scopes:             []string{"weather:read"},
		CompatibleVersions: []string{"1.0", "1.1"},
	})
	return p
}

func TestNegotiateCompatible(t *testing.T) {
	resp := Negotiate(testProber(), CapabilityRequest{
		Tool: "weather.query", AgentVersion: "1.1.0", Scopes: []string{"weather:read"},
	})
	if !resp.Compatible {
		t.Fatalf("期望兼容，得到: %s", resp.Reason)
	}
	if resp.ToolVersion != "2.1.0" {
		t.Fatalf("ToolVersion = %q", resp.ToolVersion)
	}
}

func TestNegotiateVersionIncompatible(t *testing.T) {
	resp := Negotiate(testProber(), CapabilityRequest{
		Tool: "weather.query", AgentVersion: "9.9.9", Scopes: []string{"weather:read"},
	})
	if resp.Compatible {
		t.Fatal("版本不兼容时应返回 Compatible=false")
	}
}

func TestNegotiateMissingScope(t *testing.T) {
	resp := Negotiate(testProber(), CapabilityRequest{
		Tool: "weather.query", AgentVersion: "1.0.0", Scopes: []string{"weather:write"},
	})
	if resp.Compatible {
		t.Fatal("缺少权限范围时应返回 Compatible=false")
	}
	if len(resp.MissingScopes) != 1 || resp.MissingScopes[0] != "weather:write" {
		t.Fatalf("MissingScopes = %v", resp.MissingScopes)
	}
}

func TestNegotiateUnknownTool(t *testing.T) {
	resp := Negotiate(testProber(), CapabilityRequest{Tool: "ghost", AgentVersion: "1.0.0"})
	if resp.Compatible {
		t.Fatal("未知工具应返回 Compatible=false")
	}
}
