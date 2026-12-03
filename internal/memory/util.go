package memory

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
)

// readDirJSON returns the .json file base names in dir (empty dir is OK).
func readDirJSON(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".json" {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

func isNotExist(err error) bool { return errors.Is(err, os.ErrNotExist) }

// sortRunsByStart orders runs by started_at ascending; unparseable times
// sort after parseable ones.
func sortRunsByStart(runs []MigrationRun) {
	sort.SliceStable(runs, func(i, j int) bool {
		ti, oki := parseTime(runs[i].StartedAt)
		tj, okj := parseTime(runs[j].StartedAt)
		switch {
		case oki && okj:
			return ti.Before(tj)
		case oki:
			return true
		case okj:
			return false
		default:
			return runs[i].ID < runs[j].ID
		}
	})
}
