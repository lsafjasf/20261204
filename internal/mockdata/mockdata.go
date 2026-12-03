// Package mockdata 从本地 mock 目录（磁盘或 go:embed）加载来源资料与归一规范候选。
package mockdata

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"

	"fieldnormalizer/internal/model"
)

// Bundle 聚合本地 mock 的来源资料与全部规范版本。
type Bundle struct {
	Sources     *model.SourceBundle
	Specs       map[string]*model.Spec // 逻辑名 v1 / v2
	SpecByVer   map[string]*model.Spec // 规范版本号 -> 规范
	DefaultName string
}

// Load 从 fsys 下 prefix 目录加载 sources.json 与 mappings*.json。
// prefix 为 "mock" 时对应仓库根的 mock/ 目录；为 "." 时 fsys 根即 mock 目录。
func Load(fsys fs.FS, prefix string) (*Bundle, error) {
	sources, err := loadSources(fsys, path.Join(prefix, "sources.json"))
	if err != nil {
		return nil, fmt.Errorf("加载来源 mock 失败: %w", err)
	}
	b := &Bundle{
		Sources:     sources,
		Specs:       map[string]*model.Spec{},
		SpecByVer:   map[string]*model.Spec{},
		DefaultName: "v1",
	}

	specFiles := map[string]string{
		"v1": "mappings.json",
		"v2": "mappings-v2.json",
	}
	for name, file := range specFiles {
		spec, err := loadSpec(fsys, path.Join(prefix, file))
		if err != nil {
			if name == "v1" {
				return nil, err
			}
			continue // 可选的修订版规范缺失时不阻断服务
		}
		b.Specs[name] = spec
		b.SpecByVer[spec.Spec.Version] = spec
	}
	if b.Specs[b.DefaultName] == nil {
		for name, spec := range b.Specs {
			b.DefaultName = name
			_ = spec
			break
		}
	}
	return b, nil
}

// DefaultSpec 返回默认（首版）规范。
func (b *Bundle) DefaultSpec() *model.Spec {
	if s := b.Specs[b.DefaultName]; s != nil {
		return s
	}
	for _, s := range b.Specs {
		return s
	}
	return nil
}

// ResolveSpec 按逻辑名（v1/v2）、规范版本号或文件路径解析规范。
func (b *Bundle) ResolveSpec(name, version, specPath string) (*model.Spec, error) {
	if specPath != "" {
		return LoadSpecFile(specPath)
	}
	if name != "" {
		if s := b.Specs[name]; s != nil {
			return s, nil
		}
	}
	if version != "" {
		if s := b.SpecByVer[version]; s != nil {
			return s, nil
		}
	}
	if name == "" && version == "" {
		return b.DefaultSpec(), nil
	}
	return nil, fmt.Errorf("未找到规范: name=%q version=%q（可用: v1, v2）", name, version)
}

// LoadSpecFile 从外部 JSON 文件加载一份规范（用于“规范变化”的外部演进）。
func LoadSpecFile(file string) (*model.Spec, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("读取规范文件 %s 失败: %w", file, err)
	}
	var spec model.Spec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return nil, fmt.Errorf("解析规范文件 %s 失败: %w", file, err)
	}
	if spec.Spec.Version == "" || len(spec.Rules) == 0 {
		return nil, fmt.Errorf("规范文件 %s 缺少 version 或 rules", file)
	}
	return &spec, nil
}

func loadSources(fsys fs.FS, name string) (*model.SourceBundle, error) {
	raw, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, err
	}
	var bundle model.SourceBundle
	if err := json.Unmarshal(raw, &bundle); err != nil {
		return nil, fmt.Errorf("%s 不是合法 JSON: %w", name, err)
	}
	if len(bundle.Sources) == 0 || len(bundle.Documents) == 0 {
		return nil, fmt.Errorf("%s 缺少 sources 或 documents", name)
	}
	return &bundle, nil
}

func loadSpec(fsys fs.FS, name string) (*model.Spec, error) {
	raw, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, err
	}
	var spec model.Spec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return nil, fmt.Errorf("%s 不是合法 JSON: %w", name, err)
	}
	if spec.Spec.Version == "" || len(spec.Rules) == 0 {
		return nil, fmt.Errorf("%s 缺少 spec.version 或 rules", name)
	}
	return &spec, nil
}
