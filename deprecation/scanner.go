package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Scanner finds prompts, schemas, tools and callers that reference a
// given model/API version, so deprecation can be gated on real usage.
type Scanner struct {
	versionID string
	aliases   []string // version id, name, name:version
}

func NewScanner(v VersionConfig) *Scanner {
	return &Scanner{
		versionID: v.ID,
		aliases: []string{
			v.ID,
			v.Name + ":" + v.Version,
			v.Name + "-" + v.Version,
		},
	}
}

var refPattern = regexp.MustCompile(`(?i)(model|api|version)\s*[:=]\s*["']?([A-Za-z0-9._:-]+)`)

func (sc *Scanner) mentions(text string) bool {
	for _, m := range refPattern.FindAllStringSubmatch(text, -1) {
		for _, a := range sc.aliases {
			if strings.EqualFold(m[2], a) {
				return true
			}
		}
	}
	for _, a := range sc.aliases {
		if strings.Contains(text, a) {
			return true
		}
	}
	return false
}

// ScanDir walks a workspace and returns dependencies referencing the
// version. File classification:
//
//	*.prompt, *.prompt.md        -> prompt
//	*.schema.json                -> schema
//	tools.json, *.tools.json     -> tool
//	callers.json, *.callers.json -> caller
func (sc *Scanner) ScanDir(root string) ([]Dependency, error) {
	var deps []Dependency
	n := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		depType := classify(path)
		if depType == "" {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !sc.mentions(string(b)) {
			return nil
		}
		n++
		deps = append(deps, Dependency{
			ID:        fmt.Sprintf("dep-%s-%d", depType, n),
			Type:      depType,
			Name:      filepath.Base(path),
			VersionID: sc.versionID,
			Detail:    fmt.Sprintf("references %s in %s", sc.versionID, path),
		})
		return nil
	})
	return deps, err
}

func classify(path string) string {
	base := strings.ToLower(filepath.Base(path))
	switch {
	case strings.HasSuffix(base, ".prompt"), strings.HasSuffix(base, ".prompt.md"):
		return "prompt"
	case strings.HasSuffix(base, ".schema.json"):
		return "schema"
	case strings.HasSuffix(base, ".tools.json"), base == "tools.json":
		return "tool"
	case strings.HasSuffix(base, ".callers.json"), base == "callers.json":
		return "caller"
	}
	return ""
}

// ScanCallersManifest parses a callers.json manifest of the form
// [{"name":"svc-a","uses":["gpt-a:1"]}] and returns caller deps.
func (sc *Scanner) ScanCallersManifest(path string) ([]Dependency, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entries []struct {
		Name string   `json:"name"`
		Uses []string `json:"uses"`
	}
	if err := json.Unmarshal(b, &entries); err != nil {
		return nil, err
	}
	var deps []Dependency
	for i, e := range entries {
		for _, u := range e.Uses {
			for _, a := range sc.aliases {
				if strings.EqualFold(u, a) {
					deps = append(deps, Dependency{
						ID:        fmt.Sprintf("dep-caller-m%d", i),
						Type:      "caller",
						Name:      e.Name,
						VersionID: sc.versionID,
						Detail:    "manifest entry uses " + u,
					})
				}
			}
		}
	}
	return deps, nil
}
