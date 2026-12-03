package docgroup

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
)

// Grouper merges retrieval hits into stable document groups using only the
// Go standard library.
type Grouper struct{}

// NewGrouper creates a Grouper.
func NewGrouper() *Grouper { return &Grouper{} }

type unionFind struct {
	parent map[string]string
}

func newUnionFind(nodes []string) *unionFind {
	parent := make(map[string]string, len(nodes))
	for _, node := range nodes {
		parent[node] = node
	}
	return &unionFind{parent: parent}
}

func (u *unionFind) find(node string) string {
	root := node
	for u.parent[root] != root {
		root = u.parent[root]
	}
	for u.parent[node] != node {
		next := u.parent[node]
		u.parent[node] = root
		node = next
	}
	return root
}

func (u *unionFind) union(a, b string) {
	ra, rb := u.find(a), u.find(b)
	// Smaller root wins so component roots are deterministic.
	if ra < rb {
		u.parent[rb] = ra
	} else if rb < ra {
		u.parent[ra] = rb
	}
}

// Group merges the documents into stable groups. Group membership never depends
// on input ordering.
func (g *Grouper) Group(docs []Document) []*DocumentGroup {
	keys := make([]string, len(docs))
	for i := range docs {
		keys[i] = docs[i].MemberKey()
	}
	uf := newUnionFind(keys)

	byHash := map[string][]string{}
	byTranslation := map[string][]string{}
	byLineage := map[string][]string{}
	for _, doc := range docs {
		key := doc.MemberKey()
		if doc.ContentHash != "" {
			byHash[doc.ContentHash] = append(byHash[doc.ContentHash], key)
		}
		if doc.TranslationGroupID != "" {
			byTranslation[doc.TranslationGroupID] = append(byTranslation[doc.TranslationGroupID], key)
		}
		if doc.LineageID != "" {
			byLineage[doc.LineageID] = append(byLineage[doc.LineageID], key)
		}
	}

	// Copies: identical content retrieved from different indexes.
	for _, members := range byHash {
		linkAll(uf, members)
	}
	// Translations: same work presented in different languages.
	for _, members := range byTranslation {
		linkAll(uf, members)
	}
	// Versions: different revisions of the same work. Version differences stay
	// visible in DocumentGroup.Versions and HasVersionDiff.
	for _, members := range byLineage {
		linkAll(uf, members)
	}

	components := map[string][]Document{}
	for _, doc := range docs {
		root := uf.find(doc.MemberKey())
		components[root] = append(components[root], doc)
	}

	groups := make([]*DocumentGroup, 0, len(components))
	for _, members := range components {
		groups = append(groups, buildGroup(members))
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].GroupID < groups[j].GroupID })
	return groups
}

func linkAll(uf *unionFind, keys []string) {
	if len(keys) < 2 {
		return
	}
	for _, key := range keys[1:] {
		uf.union(keys[0], key)
	}
}

func buildGroup(docs []Document) *DocumentGroup {
	sort.Slice(docs, func(i, j int) bool {
		return docs[i].MemberKey() < docs[j].MemberKey()
	})

	titleSet := map[string]bool{}
	langSet := map[string]bool{}
	sourceSet := map[string]bool{}
	versionSet := map[string]bool{}
	lineage := ""
	for _, doc := range docs {
		titleSet[doc.Title] = true
		langSet[doc.Lang] = true
		sourceSet[doc.IndexSource] = true
		if doc.Version != "" {
			versionSet[doc.Version] = true
		}
		if lineage == "" && doc.LineageID != "" {
			lineage = doc.LineageID
		}
	}

	memberKeys := make([]string, len(docs))
	members := make([]GroupMember, 0, len(docs))
	canonical := canonicalMember(docs)
	originalHash := originalContentHash(docs)
	for i, doc := range docs {
		memberKeys[i] = doc.MemberKey()
		members = append(members, GroupMember{
			Key:         doc.MemberKey(),
			DocID:       doc.DocID,
			Title:       doc.Title,
			Version:     doc.Version,
			Lang:        doc.Lang,
			IndexSource: doc.IndexSource,
			ContentHash: doc.ContentHash,
			Role:        roleOf(doc, canonical, originalHash),
			Score:       doc.Score,
			Location:    doc.Location,
		})
	}

	versions := buildVersions(docs)
	group := &DocumentGroup{
		GroupID:        stableGroupID(memberKeys),
		LineageID:      lineage,
		Title:          canonical.Title,
		Titles:         sortedKeys(titleSet),
		Languages:      sortedKeys(langSet),
		Versions:       versions,
		IndexSources:   sortedKeys(sourceSet),
		Members:        members,
		MemberCount:    len(members),
		HasVersionDiff: len(versionSet) > 1,
	}
	return group
}

// canonicalMember picks the representative hit deterministically: original
// language (the most frequent language in a translation group) beats
// translations, then highest version, then lowest member key.
func canonicalMember(docs []Document) Document {
	langRank := languageRank(docs)
	best := docs[0]
	for _, doc := range docs[1:] {
		if compareCanonical(doc, best, langRank) < 0 {
			best = doc
		}
	}
	return best
}

func languageRank(docs []Document) map[string]int {
	counts := map[string]int{}
	hasTranslation := false
	for _, doc := range docs {
		counts[doc.Lang]++
		if doc.TranslationGroupID != "" {
			hasTranslation = true
		}
	}
	if !hasTranslation {
		return nil
	}
	return counts
}

func compareCanonical(a, b Document, langRank map[string]int) int {
	if a.Lang != b.Lang {
		if langRank != nil {
			ra, rb := langRank[a.Lang], langRank[b.Lang]
			if ra != rb {
				if ra > rb {
					return -1
				}
				return 1
			}
		}
		if a.Lang < b.Lang {
			return -1
		}
		return 1
	}
	if cmp := compareVersions(a.Version, b.Version); cmp != 0 {
		return -cmp
	}
	if a.MemberKey() < b.MemberKey() {
		return -1
	}
	return 1
}

// originalContentHash finds the content hash of the original-language work:
// the hash shared by the most members, ties broken lexicographically.
func originalContentHash(docs []Document) string {
	counts := map[string]int{}
	for _, doc := range docs {
		if doc.ContentHash != "" {
			counts[doc.ContentHash]++
		}
	}
	best, bestCount := "", 0
	for hash, count := range counts {
		if count > bestCount || (count == bestCount && hash < best) {
			best, bestCount = hash, count
		}
	}
	return best
}

// roleOf classifies a hit relative to the canonical representative.
func roleOf(doc, canonical Document, originalHash string) string {
	switch {
	case doc.MemberKey() == canonical.MemberKey():
		return "original"
	case doc.Version != "" && doc.Version != canonical.Version:
		return "version"
	case doc.TranslationGroupID != "" && doc.Lang != canonical.Lang:
		return "translation"
	case doc.ContentHash != "" && doc.ContentHash == originalHash && doc.IndexSource != canonical.IndexSource:
		return "copy"
	default:
		return "copy"
	}
}

func buildVersions(docs []Document) []VersionInfo {
	type bucket struct {
		langs   map[string]bool
		sources map[string]bool
		keys    []string
	}
	buckets := map[string]*bucket{}
	var order []string
	for _, doc := range docs {
		version := doc.Version
		b, ok := buckets[version]
		if !ok {
			b = &bucket{langs: map[string]bool{}, sources: map[string]bool{}}
			buckets[version] = b
			order = append(order, version)
		}
		b.langs[doc.Lang] = true
		b.sources[doc.IndexSource] = true
		b.keys = append(b.keys, doc.MemberKey())
	}
	sort.Slice(order, func(i, j int) bool { return compareVersions(order[i], order[j]) > 0 })

	out := make([]VersionInfo, 0, len(order))
	for _, version := range order {
		b := buckets[version]
		sort.Strings(b.keys)
		out = append(out, VersionInfo{
			Version:      version,
			Languages:    sortedKeys(b.langs),
			IndexSources: sortedKeys(b.sources),
			MemberKeys:   b.keys,
		})
	}
	return out
}

// compareVersions compares dotted numeric versions; non-numeric segments fall
// back to string comparison. Newer versions sort greater.
func compareVersions(a, b string) int {
	if a == b {
		return 0
	}
	pa, pb := splitVersion(a), splitVersion(b)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		sa, sb := "0", "0"
		if i < len(pa) {
			sa = pa[i]
		}
		if i < len(pb) {
			sb = pb[i]
		}
		na, errA := strconv.Atoi(sa)
		nb, errB := strconv.Atoi(sb)
		var cmp int
		if errA == nil && errB == nil {
			cmp = na - nb
			if cmp != 0 {
				return sign(cmp)
			}
			continue
		}
		if sa < sb {
			return -1
		}
		if sa > sb {
			return 1
		}
	}
	return 0
}

func splitVersion(v string) []string {
	if v == "" {
		return []string{"0"}
	}
	return strings.Split(v, ".")
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	default:
		return 0
	}
}

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for key := range set {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

// stableGroupID derives a deterministic group ID from the full sorted member
// set, so identical inputs always produce the same group across runs.
func stableGroupID(memberKeys []string) string {
	sorted := append([]string(nil), memberKeys...)
	sort.Strings(sorted)
	sum := sha256.Sum256([]byte(strings.Join(sorted, "|")))
	return "grp_" + hex.EncodeToString(sum[:])[:16]
}

// StableGroupID is exported so split/merge operations reuse the same scheme.
func StableGroupID(memberKeys []string) string { return stableGroupID(memberKeys) }
