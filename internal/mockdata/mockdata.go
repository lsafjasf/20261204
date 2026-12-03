// Package mockdata 负责从本地 mock JSON 加载角色、主题目录、文档与问题种子，
// 并合并运行时通过“新增资料”导入到 data/ 下的资料包与种子覆盖文件。
package mockdata

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"kbtestgen/internal/model"
)

// Catalog 是一次生成所使用的全部本地 mock 数据与索引。
type Catalog struct {
	Roles     *model.RolesFile
	Topics    *model.CatalogFile
	Documents []*model.Document
	Seeds     []*model.Seed
	SeedFiles map[string]string // 种子 ID -> 来源文件（留存样本来源用）
	DocFiles  map[string]string // 文档 ID -> 来源文件
}

// LoadMockDir 从磁盘目录加载基础 mock（roles/catalog/documents/seeds*.json）。
func LoadMockDir(dir string) (*Catalog, error) {
	c := &Catalog{SeedFiles: map[string]string{}, DocFiles: map[string]string{}}

	rolesRaw, err := os.ReadFile(filepath.Join(dir, "roles.json"))
	if err != nil {
		return nil, fmt.Errorf("读取 roles.json: %w", err)
	}
	if err := json.Unmarshal(rolesRaw, &c.Roles); err != nil {
		return nil, fmt.Errorf("解析 roles.json: %w", err)
	}

	catalogRaw, err := os.ReadFile(filepath.Join(dir, "catalog.json"))
	if err != nil {
		return nil, fmt.Errorf("读取 catalog.json: %w", err)
	}
	if err := json.Unmarshal(catalogRaw, &c.Topics); err != nil {
		return nil, fmt.Errorf("解析 catalog.json: %w", err)
	}

	docsRaw, err := os.ReadFile(filepath.Join(dir, "documents.json"))
	if err != nil {
		return nil, fmt.Errorf("读取 documents.json: %w", err)
	}
	var docsFile model.DocumentsFile
	if err := json.Unmarshal(docsRaw, &docsFile); err != nil {
		return nil, fmt.Errorf("解析 documents.json: %w", err)
	}
	for _, doc := range docsFile.Documents {
		if err := ValidateDocument(doc); err != nil {
			return nil, fmt.Errorf("documents.json: %w", err)
		}
		c.Documents = append(c.Documents, doc)
		c.DocFiles[doc.ID] = filepath.Join(dir, "documents.json")
	}

	seedPaths, err := filepath.Glob(filepath.Join(dir, "seeds*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(seedPaths)
	for _, path := range seedPaths {
		if err := loadSeedFile(path, func(s *model.Seed) {
			c.Seeds = append(c.Seeds, s)
			c.SeedFiles[s.ID] = path
		}); err != nil {
			return nil, err
		}
	}

	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}

// LoadFS 从嵌入的 FS（root 下含同样的 mock 文件名）加载基础 mock。
func LoadFS(fsys fs.FS, root string) (*Catalog, error) {
	c := &Catalog{SeedFiles: map[string]string{}, DocFiles: map[string]string{}}
	readJSON := func(name string, v any) error {
		raw, err := fs.ReadFile(fsys, filepath.ToSlash(filepath.Join(root, name)))
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, v)
	}
	if err := readJSON("roles.json", &c.Roles); err != nil {
		return nil, fmt.Errorf("读取 roles.json: %w", err)
	}
	if err := readJSON("catalog.json", &c.Topics); err != nil {
		return nil, fmt.Errorf("读取 catalog.json: %w", err)
	}
	var docsFile model.DocumentsFile
	if err := readJSON("documents.json", &docsFile); err != nil {
		return nil, fmt.Errorf("读取 documents.json: %w", err)
	}
	for _, doc := range docsFile.Documents {
		if err := ValidateDocument(doc); err != nil {
			return nil, fmt.Errorf("documents.json: %w", err)
		}
		c.Documents = append(c.Documents, doc)
		c.DocFiles[doc.ID] = filepath.ToSlash(filepath.Join(root, "documents.json"))
	}
	entries, err := fs.ReadDir(fsys, root)
	if err != nil {
		return nil, err
	}
	var seedNames []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "seeds") && strings.HasSuffix(e.Name(), ".json") {
			seedNames = append(seedNames, e.Name())
		}
	}
	sort.Strings(seedNames)
	for _, name := range seedNames {
		raw, err := fs.ReadFile(fsys, filepath.ToSlash(filepath.Join(root, name)))
		if err != nil {
			return nil, err
		}
		var sf model.SeedsFile
		if err := json.Unmarshal(raw, &sf); err != nil {
			return nil, fmt.Errorf("解析 %s: %w", name, err)
		}
		label := filepath.ToSlash(filepath.Join(root, name))
		for _, s := range sf.Seeds {
			c.Seeds = append(c.Seeds, s)
			c.SeedFiles[s.ID] = label
		}
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}

func loadSeedFile(path string, emit func(*model.Seed)) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读取种子文件 %s: %w", path, err)
	}
	var sf model.SeedsFile
	if err := json.Unmarshal(raw, &sf); err != nil {
		return fmt.Errorf("解析种子文件 %s: %w", path, err)
	}
	for _, s := range sf.Seeds {
		if s == nil || strings.TrimSpace(s.ID) == "" {
			return fmt.Errorf("种子文件 %s 存在空 id 种子", path)
		}
		emit(s)
	}
	return nil
}

// LoadAll 在基础 mock 之上合并 dataDir 下导入的资料与种子覆盖。
func LoadAll(mockDir, dataDir string) (*Catalog, error) {
	base, err := LoadMockDir(mockDir)
	if err != nil {
		return nil, err
	}
	return MergeOverlays(base, dataDir)
}

// LoadAllFS 从嵌入 FS 加载基础 mock 并合并磁盘 dataDir 下的运行时覆盖。
func LoadAllFS(fsys fs.FS, root, dataDir string) (*Catalog, error) {
	base, err := LoadFS(fsys, root)
	if err != nil {
		return nil, err
	}
	return MergeOverlays(base, dataDir)
}

// MergeOverlays 把 dataDir/materials 与 dataDir/mock-seeds 的导入内容合并进基础目录。
func MergeOverlays(base *Catalog, dataDir string) (*Catalog, error) {
	if dataDir == "" {
		return base, nil
	}

	materialPaths, _ := filepath.Glob(filepath.Join(dataDir, "materials", "*.json"))
	sort.Strings(materialPaths)
	for _, path := range materialPaths {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		docs, seeds, err := ParseMaterial(raw)
		if err != nil {
			return nil, fmt.Errorf("导入资料 %s: %w", path, err)
		}
		for _, doc := range docs {
			if existing := base.Doc(doc.ID); existing != nil {
				return nil, fmt.Errorf("资料 id 重复: %s（%s）", doc.ID, path)
			}
			base.Documents = append(base.Documents, doc)
			base.DocFiles[doc.ID] = path
		}
		// 资料包附带的种子由导入流程写入 data/mock-seeds/<doc>.seeds.json，
		// 这里只合并资料文档，避免同一种子被加载两次。
		_ = seeds
	}

	seedPaths, _ := filepath.Glob(filepath.Join(dataDir, "mock-seeds", "*.json"))
	sort.Strings(seedPaths)
	for _, path := range seedPaths {
		if err := loadSeedFile(path, func(s *model.Seed) {
			base.Seeds = append(base.Seeds, s)
			base.SeedFiles[s.ID] = path
		}); err != nil {
			return nil, err
		}
	}

	if err := base.Validate(); err != nil {
		return nil, err
	}
	return base, nil
}

// ParseMaterial 识别三种资料形态：单个 Document、DocumentsFile、MaterialPackage。
func ParseMaterial(raw []byte) ([]*model.Document, []*model.Seed, error) {
	var pkg model.MaterialPackage
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return nil, nil, fmt.Errorf("不是合法 JSON: %w", err)
	}
	var docs []*model.Document
	if pkg.Material != nil {
		docs = append(docs, pkg.Material)
	}
	docs = append(docs, pkg.Documents...)
	if len(docs) == 0 {
		var doc model.Document
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, nil, fmt.Errorf("无法识别的资料结构: %w", err)
		}
		docs = append(docs, &doc)
	}
	for _, doc := range docs {
		if err := ValidateDocument(doc); err != nil {
			return nil, nil, err
		}
	}
	for _, seed := range pkg.Seeds {
		if seed == nil || strings.TrimSpace(seed.ID) == "" {
			return nil, nil, errors.New("资料包内存在空 id 种子")
		}
	}
	return docs, pkg.Seeds, nil
}

// ValidateDocument 校验资料必备字段与证据段落。
func ValidateDocument(d *model.Document) error {
	if d == nil {
		return errors.New("文档为空")
	}
	if strings.TrimSpace(d.ID) == "" {
		return errors.New("文档缺少 id")
	}
	if strings.TrimSpace(d.Title) == "" {
		return fmt.Errorf("文档 %s 缺少 title", d.ID)
	}
	if strings.TrimSpace(d.Topic) == "" {
		return fmt.Errorf("文档 %s 缺少 topic", d.ID)
	}
	if strings.TrimSpace(d.Version) == "" {
		return fmt.Errorf("文档 %s 缺少 version", d.ID)
	}
	switch d.Perm {
	case model.PermPublic, model.PermInternal, model.PermConfidential:
	default:
		return fmt.Errorf("文档 %s 权限级别非法: %q", d.ID, d.Perm)
	}
	if len(d.Sections) == 0 {
		return fmt.Errorf("文档 %s 至少需要一个 sections 证据段落", d.ID)
	}
	for _, sec := range d.Sections {
		if strings.TrimSpace(sec.ID) == "" || strings.TrimSpace(sec.Text) == "" {
			return fmt.Errorf("文档 %s 存在缺少 id 或 text 的段落", d.ID)
		}
	}
	return nil
}

// Validate 校验整个目录的引用完整性（角色、种子类型、证据指针）。
func (c *Catalog) Validate() error {
	if c.Roles == nil || len(c.Roles.Roles) == 0 {
		return errors.New("roles.json 缺少角色")
	}
	if c.Topics == nil || len(c.Topics.Topics) == 0 {
		return errors.New("catalog.json 缺少主题")
	}
	roleIDs := map[string]bool{}
	for _, r := range c.Roles.Roles {
		if r.ID == "" {
			return errors.New("存在空 id 角色")
		}
		roleIDs[r.ID] = true
	}
	docIDs := map[string]bool{}
	for _, d := range c.Documents {
		if docIDs[d.ID] {
			return fmt.Errorf("文档 id 重复: %s", d.ID)
		}
		docIDs[d.ID] = true
	}
	seedIDs := map[string]bool{}
	for _, s := range c.Seeds {
		if seedIDs[s.ID] {
			return fmt.Errorf("种子 id 重复: %s", s.ID)
		}
		seedIDs[s.ID] = true
		if !roleIDs[s.Role] {
			return fmt.Errorf("种子 %s 引用未知角色 %q", s.ID, s.Role)
		}
		switch s.Kind {
		case model.KindAnswerable:
			if s.MaterialID == "" || s.SectionID == "" {
				return fmt.Errorf("应答题种子 %s 必须指定 material_id 与 section_id", s.ID)
			}
			doc := c.Doc(s.MaterialID)
			if doc == nil {
				return fmt.Errorf("种子 %s 引用不存在的文档 %s", s.ID, s.MaterialID)
			}
			if doc.SectionByID(s.SectionID) == nil {
				return fmt.Errorf("种子 %s 引用不存在的段落 %s/%s", s.ID, s.MaterialID, s.SectionID)
			}
		case model.KindRefuse:
			if s.RefuseReason == "" {
				return fmt.Errorf("拒答题种子 %s 必须指定 refuse_reason", s.ID)
			}
			switch s.RefuseReason {
			case model.RefusePermission:
				if s.MaterialID == "" {
					return fmt.Errorf("权限拒答种子 %s 必须指定 material_id", s.ID)
				}
				if c.Doc(s.MaterialID) == nil {
					return fmt.Errorf("种子 %s 引用不存在的文档 %s", s.ID, s.MaterialID)
				}
			case model.RefuseVersion:
				if s.Version == "" {
					return fmt.Errorf("版本拒答种子 %s 必须指定 version", s.ID)
				}
			case model.RefuseTopic:
				if !c.TopicExists(s.Topic) {
					// 主题超范围种子的主题本来就不在目录中，这是预期。
				}
			default:
				return fmt.Errorf("种子 %s 的 refuse_reason 非法: %q", s.ID, s.RefuseReason)
			}
		default:
			return fmt.Errorf("种子 %s 的 kind 非法: %q", s.ID, s.Kind)
		}
	}
	return nil
}

// Role 按 id 查找角色。
func (c *Catalog) Role(id string) *model.Role {
	for i := range c.Roles.Roles {
		if c.Roles.Roles[i].ID == id {
			return &c.Roles.Roles[i]
		}
	}
	return nil
}

// Doc 按 id 查找文档。
func (c *Catalog) Doc(id string) *model.Document {
	for _, d := range c.Documents {
		if d.ID == id {
			return d
		}
	}
	return nil
}

// TopicLabel 返回主题展示名，未知主题回退为 id。
func (c *Catalog) TopicLabel(id string) string {
	for _, t := range c.Topics.Topics {
		if t.ID == id {
			return t.Label
		}
	}
	return id
}

// TopicExists 判断主题是否在知识库目录中。
func (c *Catalog) TopicExists(id string) bool {
	for _, t := range c.Topics.Topics {
		if t.ID == id {
			return true
		}
	}
	return false
}

// VersionsForTopic 汇总某主题下所有已导入文档的版本（去重、排序）。
func (c *Catalog) VersionsForTopic(topic string) []string {
	seen := map[string]bool{}
	var out []string
	for _, d := range c.Documents {
		if d.Topic == topic && !seen[d.Version] {
			seen[d.Version] = true
			out = append(out, d.Version)
		}
	}
	sort.Strings(out)
	return out
}

// WithdrawnVersion 查询某主题版本是否已撤回。
func (c *Catalog) WithdrawnVersion(topic, version string) (*model.VersionRef, bool) {
	for i := range c.Topics.WithdrawnVersions {
		w := &c.Topics.WithdrawnVersions[i]
		if w.Topic == topic && w.Version == version {
			return w, true
		}
	}
	return nil, false
}

// SortedSeeds 按种子 ID 排序，保证生成顺序与样本编号确定性。
func (c *Catalog) SortedSeeds() []*model.Seed {
	out := make([]*model.Seed, len(c.Seeds))
	copy(out, c.Seeds)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
