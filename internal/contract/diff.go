package contract

import "sort"

// FieldDiffKind classifies one schema difference.
type FieldDiffKind string

const (
	FieldUnchanged       FieldDiffKind = "unchanged"
	FieldAdded           FieldDiffKind = "added"
	FieldRemoved         FieldDiffKind = "removed"
	FieldRenamed         FieldDiffKind = "renamed"
	FieldTypeChanged     FieldDiffKind = "type_changed"
	FieldEnumChanged     FieldDiffKind = "enum_changed"
	FieldRequiredChanged FieldDiffKind = "required_changed"
)

// FieldDiff describes one field-level schema difference.
type FieldDiff struct {
	Path    string        `json:"path"`
	Kind    FieldDiffKind `json:"kind"`
	OldType string        `json:"old_type,omitempty"`
	NewType string        `json:"new_type,omitempty"`
	OldEnum []string      `json:"old_enum,omitempty"`
	NewEnum []string      `json:"new_enum,omitempty"`
	Detail  string        `json:"detail,omitempty"`
}

// RequiredChange describes a required-list movement for one field coordinate.
type RequiredChange struct {
	Field      string `json:"field"`
	V1Required bool   `json:"v1_required"`
	V2Required bool   `json:"v2_required"`
	Change     string `json:"change"`
	MappedTo   string `json:"mapped_to,omitempty"`
}

// EnumRename pairs an old enum value with the new value it maps to.
type EnumRename struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// EnumChange describes enum set evolution for one field.
type EnumChange struct {
	FieldPath string       `json:"field_path"`
	From      []string     `json:"from"`
	To        []string     `json:"to"`
	Added     []string     `json:"added"`
	Removed   []string     `json:"removed"`
	Renamed   []EnumRename `json:"renamed,omitempty"`
}

// SchemaDiff is the complete structural difference between two contracts.
type SchemaDiff struct {
	FromContract    string           `json:"from_contract"`
	ToContract      string           `json:"to_contract"`
	FieldDiffs      []FieldDiff      `json:"field_diffs"`
	RequiredChanges []RequiredChange `json:"required_changes"`
	EnumChanges     []EnumChange     `json:"enum_changes"`
	AddedFields     []string         `json:"added_fields"`
	RemovedFields   []string         `json:"removed_fields"`
	BreakingCount   int              `json:"breaking_count"`
}

// Diff compares old and new contracts. Mapping entries label renames and enum
// renames; the structural set comparison itself is pure schema data.
func Diff(oldC, newC *Contract, mappings []MappingEntry) *SchemaDiff {
	d := &SchemaDiff{FromContract: oldC.FullName(), ToContract: newC.FullName()}
	oldIdx := oldC.FieldIndex()
	newIdx := newC.FieldIndex()
	renameByOld := map[string]MappingEntry{}
	renameByNew := map[string]MappingEntry{}
	for _, m := range mappings {
		if m.Transform == "identity" {
			continue
		}
		renameByOld[m.From] = m
		renameByNew[m.To] = m
	}

	seen := map[string]bool{}
	for path, of := range oldIdx {
		if isArrayItemPath(path) {
			continue
		}
		seen[path] = true
		if nf, ok := newIdx[path]; ok {
			d.compareSamePath(path, of, nf, mappings)
			continue
		}
		if m, ok := renameByOld[path]; ok && containsField(newIdx, m.To) {
			nf := newIdx[m.To]
			d.FieldDiffs = append(d.FieldDiffs, FieldDiff{
				Path: path, Kind: FieldRenamed, OldType: of.Type, NewType: nf.Type,
				OldEnum: of.Enum, NewEnum: nf.Enum,
				Detail: "renamed to " + m.To + " (" + m.Transform + ")",
			})
			d.compareEnumForPair(m.To, of, nf, m)
			if of.Type != nf.Type {
				d.FieldDiffs = append(d.FieldDiffs, FieldDiff{
					Path: path, Kind: FieldTypeChanged, OldType: of.Type, NewType: nf.Type,
					Detail: "type changed alongside rename",
				})
			}
			continue
		}
		d.FieldDiffs = append(d.FieldDiffs, FieldDiff{
			Path: path, Kind: FieldRemoved, OldType: of.Type, OldEnum: of.Enum,
			Detail: "field has no counterpart in new contract",
		})
		d.RemovedFields = append(d.RemovedFields, path)
	}
	for path, nf := range newIdx {
		if isArrayItemPath(path) || seen[path] {
			continue
		}
		if _, ok := renameByNew[path]; ok {
			continue
		}
		d.FieldDiffs = append(d.FieldDiffs, FieldDiff{
			Path: path, Kind: FieldAdded, NewType: nf.Type, NewEnum: nf.Enum,
			Detail: "new field in contract " + newC.Version,
		})
		d.AddedFields = append(d.AddedFields, path)
	}

	d.buildRequiredChanges(oldC, newC, mappings)
	sort.Slice(d.FieldDiffs, func(i, j int) bool { return d.FieldDiffs[i].Path < d.FieldDiffs[j].Path })
	sort.Strings(d.AddedFields)
	sort.Strings(d.RemovedFields)
	for _, fc := range d.FieldDiffs {
		switch fc.Kind {
		case FieldRemoved, FieldRenamed, FieldTypeChanged:
			d.BreakingCount++
		case FieldEnumChanged:
			if len(fc.OldEnum) > 0 && len(fc.NewEnum) > 0 {
				d.BreakingCount++
			}
		}
	}
	return d
}

func (d *SchemaDiff) compareSamePath(path string, of, nf *FieldSchema, mappings []MappingEntry) {
	if of.Type != nf.Type {
		d.FieldDiffs = append(d.FieldDiffs, FieldDiff{
			Path: path, Kind: FieldTypeChanged, OldType: of.Type, NewType: nf.Type,
			Detail: "field type changed",
		})
	}
	if equalStringSets(of.Enum, nf.Enum) {
		return
	}
	d.FieldDiffs = append(d.FieldDiffs, FieldDiff{
		Path: path, Kind: FieldEnumChanged, OldEnum: of.Enum, NewEnum: nf.Enum,
		Detail: "enum set changed",
	})
	ec := EnumChange{FieldPath: path, From: append([]string(nil), of.Enum...), To: append([]string(nil), nf.Enum...)}
	ec.Added, ec.Removed = setDiff(nf.Enum, of.Enum), setDiff(of.Enum, nf.Enum)
	for _, m := range mappings {
		if m.From == path && m.To == path {
			ec.Renamed = inferRenames(m.EnumMap, ec.Removed, ec.Added)
		}
	}
	d.EnumChanges = append(d.EnumChanges, ec)
}

func (d *SchemaDiff) compareEnumForPair(newPath string, of, nf *FieldSchema, m MappingEntry) {
	if equalStringSets(of.Enum, nf.Enum) {
		return
	}
	ec := EnumChange{FieldPath: newPath, From: append([]string(nil), of.Enum...), To: append([]string(nil), nf.Enum...)}
	ec.Added, ec.Removed = setDiff(nf.Enum, of.Enum), setDiff(of.Enum, nf.Enum)
	ec.Renamed = inferRenames(m.EnumMap, ec.Removed, ec.Added)
	d.EnumChanges = append(d.EnumChanges, ec)
	d.FieldDiffs = append(d.FieldDiffs, FieldDiff{
		Path: newPath, Kind: FieldEnumChanged, OldEnum: of.Enum, NewEnum: nf.Enum,
		Detail: "enum changed across rename with enum map",
	})
}

func (d *SchemaDiff) buildRequiredChanges(oldC, newC *Contract, mappings []MappingEntry) {
	oldReq := oldC.RequiredSet()
	newReq := newC.RequiredSet()
	oldToNew := map[string]string{}
	for _, m := range mappings {
		if oldReq[m.From] {
			oldToNew[m.From] = m.To
		}
	}
	all := map[string]bool{}
	for r := range oldReq {
		all[r] = true
	}
	for r := range newReq {
		all[r] = true
	}
	paths := make([]string, 0, len(all))
	for p := range all {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		rc := RequiredChange{Field: p, V1Required: oldReq[p], V2Required: newReq[p]}
		if mapped, ok := oldToNew[p]; ok {
			rc.MappedTo = mapped
		}
		switch {
		case !rc.V1Required && rc.V2Required:
			rc.Change = "added_required"
		case rc.V1Required && !rc.V2Required:
			rc.Change = "removed_required"
		default:
			rc.Change = "unchanged"
		}
		d.RequiredChanges = append(d.RequiredChanges, rc)
	}
}

func inferRenames(enumMap map[string]string, removed, added []string) []EnumRename {
	var renames []EnumRename
	addedSet := map[string]bool{}
	for _, v := range added {
		addedSet[v] = true
	}
	for _, from := range removed {
		if to, ok := enumMap[from]; ok && addedSet[to] {
			renames = append(renames, EnumRename{From: from, To: to})
		}
	}
	sort.Slice(renames, func(i, j int) bool { return renames[i].From < renames[j].From })
	return renames
}

func setDiff(a, b []string) []string {
	bset := map[string]bool{}
	for _, v := range b {
		bset[v] = true
	}
	var out []string
	for _, v := range a {
		if !bset[v] {
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

func equalStringSets(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, v := range a {
		seen[v]++
	}
	for _, v := range b {
		seen[v]--
		if seen[v] < 0 {
			return false
		}
	}
	return true
}

func containsField(idx map[string]*FieldSchema, path string) bool {
	_, ok := idx[path]
	return ok
}

func isArrayItemPath(p string) bool {
	for i := 0; i < len(p); i++ {
		if p[i] == '[' {
			return true
		}
	}
	return false
}
