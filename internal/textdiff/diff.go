package textdiff

import (
	"strings"

	"docparse/internal/model"
)

type edit struct {
	kind              string
	primaryLine       int
	compatibilityLine int
	primaryText       string
	compatibilityText string
}

func Compare(primary, compatibility string) ([]model.Difference, model.DiffSummary) {
	primaryLines := splitLines(primary)
	compatLines := splitLines(compatibility)
	if len(primaryLines) == 0 {
		summary := model.DiffSummary{CompatibilityOnly: len(compatLines), Total: len(compatLines)}
		differences := make([]model.Difference, 0, len(compatLines))
		for index, line := range compatLines {
			differences = append(differences, model.Difference{
				Kind:              model.DifferenceCompatibilityOnly,
				CompatibilityLine: index + 1,
				CompatibilityText: line,
			})
		}
		return differences, summary
	}
	var edits []edit
	if len(primaryLines)*len(compatLines) <= 2_000_000 {
		edits = sequenceDiff(primaryLines, compatLines)
	} else {
		edits = positionalDiff(primaryLines, compatLines)
	}
	differences := make([]model.Difference, 0, len(edits))
	summary := model.DiffSummary{}
	for _, item := range edits {
		differences = append(differences, model.Difference{
			Kind:              item.kind,
			PrimaryLine:       item.primaryLine,
			CompatibilityLine: item.compatibilityLine,
			PrimaryText:       item.primaryText,
			CompatibilityText: item.compatibilityText,
		})
		switch item.kind {
		case model.DifferenceAdded:
			summary.Added++
		case model.DifferenceRemoved:
			summary.Removed++
		case model.DifferenceChanged:
			summary.Changed++
		}
	}
	summary.Total = len(differences)
	return differences, summary
}

func sequenceDiff(primary, compatibility []string) []edit {
	rows := len(primary) + 1
	cols := len(compatibility) + 1
	table := make([]int, rows*cols)
	at := func(i, j int) int {
		return i*cols + j
	}
	for i := 1; i < rows; i++ {
		for j := 1; j < cols; j++ {
			if primary[i-1] == compatibility[j-1] {
				table[at(i, j)] = table[at(i-1, j-1)] + 1
				continue
			}
			if table[at(i-1, j)] >= table[at(i, j-1)] {
				table[at(i, j)] = table[at(i-1, j)]
			} else {
				table[at(i, j)] = table[at(i, j-1)]
			}
		}
	}
	var raw []edit
	i, j := len(primary), len(compatibility)
	for i > 0 || j > 0 {
		switch {
		case i > 0 && j > 0 && primary[i-1] == compatibility[j-1]:
			i--
			j--
		case j > 0 && (i == 0 || table[at(i, j-1)] >= table[at(i-1, j)]):
			raw = append(raw, edit{kind: model.DifferenceAdded, compatibilityLine: j, compatibilityText: compatibility[j-1]})
			j--
		default:
			raw = append(raw, edit{kind: model.DifferenceRemoved, primaryLine: i, primaryText: primary[i-1]})
			i--
		}
	}
	reverse(raw)
	return pairChanges(raw)
}

func pairChanges(raw []edit) []edit {
	var out []edit
	for index := 0; index < len(raw); {
		if raw[index].kind != model.DifferenceRemoved {
			out = append(out, raw[index])
			index++
			continue
		}
		removed := []edit{}
		added := []edit{}
		for index < len(raw) && raw[index].kind != model.DifferenceAdded {
			removed = append(removed, raw[index])
			index++
		}
		for index < len(raw) && raw[index].kind == model.DifferenceAdded {
			added = append(added, raw[index])
			index++
		}
		for offset := 0; offset < minInt(len(removed), len(added)); offset++ {
			out = append(out, edit{
				kind:              model.DifferenceChanged,
				primaryLine:       removed[offset].primaryLine,
				compatibilityLine: added[offset].compatibilityLine,
				primaryText:       removed[offset].primaryText,
				compatibilityText: added[offset].compatibilityText,
			})
		}
		out = append(out, removed[minInt(len(removed), len(added)):]...)
		out = append(out, added[minInt(len(removed), len(added)):]...)
	}
	return out
}

func positionalDiff(primary, compatibility []string) []edit {
	var edits []edit
	common := minInt(len(primary), len(compatibility))
	for index := 0; index < common; index++ {
		if primary[index] == compatibility[index] {
			continue
		}
		edits = append(edits, edit{
			kind:              model.DifferenceChanged,
			primaryLine:       index + 1,
			compatibilityLine: index + 1,
			primaryText:       primary[index],
			compatibilityText: compatibility[index],
		})
	}
	for index := common; index < len(primary); index++ {
		edits = append(edits, edit{kind: model.DifferenceRemoved, primaryLine: index + 1, primaryText: primary[index]})
	}
	for index := common; index < len(compatibility); index++ {
		edits = append(edits, edit{kind: model.DifferenceAdded, compatibilityLine: index + 1, compatibilityText: compatibility[index]})
	}
	return edits
}

func splitLines(value string) []string {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.ReplaceAll(value, "\r", "\n")
	value = strings.TrimSuffix(value, "\n")
	if value == "" {
		return nil
	}
	return strings.Split(value, "\n")
}

func reverse(items []edit) {
	for left, right := 0, len(items)-1; left < right; left, right = left+1, right-1 {
		items[left], items[right] = items[right], items[left]
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
