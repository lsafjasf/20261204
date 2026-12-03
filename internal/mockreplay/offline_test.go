package mockreplay

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReplayPackageUsesNoNetworkImports(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Dir(file)

	fset := token.NewFileSet()
	packages, err := parser.ParseDir(fset, dir, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("parse package: %v", err)
	}
	for _, pkg := range packages {
		for filename, astFile := range pkg.Files {
			if strings.HasSuffix(filename, "_test.go") {
				continue
			}
			for _, imported := range astFile.Imports {
				path := strings.Trim(imported.Path.Value, `"`)
				if strings.HasPrefix(path, "net") {
					t.Fatalf("mock replay must stay offline, found import %s in %s", path, filename)
				}
				if strings.Contains(path, ".") && !strings.HasPrefix(path, "tool-discovery/") {
					t.Fatalf("third-party import %s in %s is not allowed", path, filename)
				}
			}
		}
	}
}
