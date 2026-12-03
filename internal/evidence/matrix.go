package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"time"
)

// Display groups, in the order the matrix page renders them.
var GroupOrder = []Stance{StanceSupport, StanceAgainst, StanceUnknown, "expired"}

// GroupLabel maps a group key to its Chinese display name.
var GroupLabel = map[Stance]string{
	StanceSupport: "支持",
	StanceAgainst: "反对",
	StanceUnknown: "未知",
	"expired":     "过期",
}

// Cell is one matrix cell: a (conclusion, group) intersection.
type Cell struct {
	Conclusion string     `json:"conclusion"`
	Group      Stance     `json:"group"`
	Hash       string     `json:"hash"`
	Count      int        `json:"count"`
	Evidence   []Evidence `json:"evidence"`
}

// Row groups the four cells belonging to one conclusion.
type Row struct {
	Conclusion string           `json:"conclusion"`
	Cells      map[Stance]*Cell `json:"cells"`
}

// Matrix is the full read-back model used by the matrix page.
type Matrix struct {
	GeneratedAt time.Time        `json:"generated_at"`
	Conclusions []string         `json:"conclusions"`
	Rows        []Row            `json:"rows"`
	Cells       map[string]*Cell `json:"cells"`
}

// CellKey is the stable map key for a (conclusion, group) cell.
func CellKey(conclusion string, group Stance) string {
	return conclusion + "\x00" + string(group)
}

// BuildMatrix constructs every cell from the current evidence set. Evidence is
// grouped into support / against / unknown / expired; parallel versions of the
// same conclusion are retained side by side inside their cell.
func BuildMatrix(evs []Evidence, now time.Time) *Matrix {
	m := &Matrix{
		GeneratedAt: now,
		Conclusions: SortedConclusions(evs),
		Cells:       map[string]*Cell{},
	}
	for _, conclusion := range m.Conclusions {
		row := Row{Conclusion: conclusion, Cells: map[Stance]*Cell{}}
		for _, group := range GroupOrder {
			cell := &Cell{Conclusion: conclusion, Group: group}
			row.Cells[group] = cell
			m.Cells[CellKey(conclusion, group)] = cell
		}
		m.Rows = append(m.Rows, row)
	}
	for _, e := range evs {
		group := e.Group(now)
		cell := m.Cells[CellKey(e.Conclusion, group)]
		cell.Evidence = append(cell.Evidence, e)
	}
	for _, cell := range m.Cells {
		finalizeCell(cell)
	}
	return m
}

// RefreshCell rebuilds only the cells touched by changedIDs plus the supplied
// stale keys (for example a cell that lost its last evidence). Everything else
// is untouched, which is how new material updates only affected matrix cells.
func RefreshCell(m *Matrix, all []Evidence, now time.Time, staleKeys []string, changedIDs ...string) []string {
	idSet := map[string]bool{}
	for _, id := range changedIDs {
		idSet[id] = true
	}
	keys := map[string]bool{}
	for _, e := range all {
		if idSet[e.ID] {
			keys[CellKey(e.Conclusion, e.Group(now))] = true
		}
	}
	for _, k := range staleKeys {
		keys[k] = true
	}

	ensureConclusions(m, all)

	var refreshed []string
	for key := range keys {
		cell := ensureCell(m, key)
		cell.Evidence = cell.Evidence[:0]
		for _, e := range all {
			if CellKey(e.Conclusion, e.Group(now)) == key {
				cell.Evidence = append(cell.Evidence, e)
			}
		}
		finalizeCell(cell)
		refreshed = append(refreshed, key)
	}
	sort.Strings(refreshed)
	return refreshed
}

func ensureConclusions(m *Matrix, all []Evidence) {
	known := map[string]bool{}
	for _, c := range m.Conclusions {
		known[c] = true
	}
	for _, e := range all {
		if known[e.Conclusion] {
			continue
		}
		known[e.Conclusion] = true
		m.Conclusions = append(m.Conclusions, e.Conclusion)
		row := Row{Conclusion: e.Conclusion, Cells: map[Stance]*Cell{}}
		for _, group := range GroupOrder {
			cell := &Cell{Conclusion: e.Conclusion, Group: group}
			row.Cells[group] = cell
			m.Cells[CellKey(e.Conclusion, group)] = cell
		}
		m.Rows = append(m.Rows, row)
	}
	sort.Strings(m.Conclusions)
	sort.SliceStable(m.Rows, func(i, j int) bool { return m.Rows[i].Conclusion < m.Rows[j].Conclusion })
}

func ensureCell(m *Matrix, key string) *Cell {
	if cell, ok := m.Cells[key]; ok {
		return cell
	}
	parts := strings.SplitN(key, "\x00", 2)
	cell := &Cell{Conclusion: parts[0], Group: Stance(parts[1])}
	m.Cells[key] = cell
	return cell
}

func finalizeCell(cell *Cell) {
	sort.SliceStable(cell.Evidence, func(i, j int) bool {
		if cell.Evidence[i].Source != cell.Evidence[j].Source {
			return cell.Evidence[i].Source < cell.Evidence[j].Source
		}
		if cell.Evidence[i].Version != cell.Evidence[j].Version {
			return cell.Evidence[i].Version < cell.Evidence[j].Version
		}
		return cell.Evidence[i].ID < cell.Evidence[j].ID
	})
	cell.Count = len(cell.Evidence)
	h := sha256.New()
	for _, e := range cell.Evidence {
		h.Write([]byte(e.ID))
		h.Write([]byte{0})
		h.Write([]byte(e.UpdatedAt.UTC().Format(time.RFC3339Nano)))
		h.Write([]byte{0})
	}
	cell.Hash = hex.EncodeToString(h.Sum(nil))[:16]
}
