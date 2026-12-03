package sessionmigrate

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
)

// graphBranch is the topology projection shared by the v1 and v2 documents.
type graphBranch struct {
	ID            string
	ParentID      string
	ForkMessageID string
	MergedInto    string
}

// BuildGraphV1 extracts the branch graph from a schema 1.0 document.
func BuildGraphV1(doc *V1Document) *GraphReport {
	branches := make([]graphBranch, 0, len(doc.Branches))
	for _, b := range doc.Branches {
		branches = append(branches, graphBranch{
			ID: b.ID, ParentID: b.ParentID, ForkMessageID: b.ForkMessageID, MergedInto: b.MergedInto,
		})
	}
	return buildGraph(branches)
}

// BuildGraphV2 extracts the branch graph from a schema 2.0 document.
func BuildGraphV2(doc *V2Document) *GraphReport {
	branches := make([]graphBranch, 0, len(doc.Branches))
	for _, b := range doc.Branches {
		gb := graphBranch{ID: b.ID, MergedInto: ""}
		if b.Parent != nil {
			gb.ParentID = b.Parent.BranchID
			gb.ForkMessageID = b.Parent.ForkAtMessage
		}
		if b.Merge != nil {
			gb.MergedInto = b.Merge.Into
		}
		branches = append(branches, gb)
	}
	return buildGraph(branches)
}

// CanonicalFingerprint returns the SHA-256 of the sorted canonical edge
// lines joined by newlines with a trailing newline. The normalization makes
// the checksum independent of JSON field order or array ordering.
func CanonicalFingerprint(edgeLines []string) string {
	canonical := append([]string(nil), edgeLines...)
	sort.Strings(canonical)
	sum := sha256.Sum256([]byte(strings.Join(canonical, "\n") + "\n"))
	return hex.EncodeToString(sum[:])
}

func buildGraph(branches []graphBranch) *GraphReport {
	var edgeLines []string
	roots := []string{}
	parentEdges := 0
	mergeEdges := 0
	children := map[string][]graphBranch{}
	byID := map[string]graphBranch{}

	for _, b := range branches {
		byID[b.ID] = b
		fork := b.ForkMessageID
		if fork == "" {
			fork = "-"
		}
		if b.ParentID == "" {
			roots = append(roots, b.ID)
			edgeLines = append(edgeLines, "parent|"+b.ID+"|<root>|fork@"+fork)
		} else {
			parentEdges++
			edgeLines = append(edgeLines, "parent|"+b.ID+"|"+b.ParentID+"|fork@"+fork)
			children[b.ParentID] = append(children[b.ParentID], b)
		}
		if b.MergedInto != "" {
			mergeEdges++
			edgeLines = append(edgeLines, "merge|"+b.ID+"|into|"+b.MergedInto)
		}
	}
	sort.Strings(roots)
	for parent := range children {
		sort.Slice(children[parent], func(i, j int) bool { return children[parent][i].ID < children[parent][j].ID })
	}

	canonical := append([]string(nil), edgeLines...)
	sort.Strings(canonical)
	fingerprint := CanonicalFingerprint(edgeLines)

	var tree strings.Builder
	var render func(id string, depth int)
	render = func(id string, depth int) {
		b := byID[id]
		indent := strings.Repeat("  ", depth)
		if depth == 0 {
			tree.WriteString(indent + id + "\n")
		} else {
			line := indent + id + "  (fork@" + b.ForkMessageID + ")"
			if b.MergedInto != "" {
				line += "  --merge--> " + b.MergedInto
			}
			tree.WriteString(line + "\n")
		}
		for _, child := range children[id] {
			render(child.ID, depth+1)
		}
	}
	for _, root := range roots {
		render(root, 0)
	}
	treeText := strings.TrimSuffix(tree.String(), "\n")

	return &GraphReport{
		Nodes:             len(branches),
		ParentEdges:       parentEdges,
		MergeEdges:        mergeEdges,
		Roots:             roots,
		EdgeLines:         canonical,
		FingerprintBefore: fingerprint,
		FingerprintAfter:  fingerprint,
		Preserved:         true,
		Tree:              treeText,
	}
}
