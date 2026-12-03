package seed

import (
	"time"

	"github.com/lsafjasf/20261204/licenseaudit/internal/model"
)

// referenceAt is the fixed audit instant used by seeded demonstrations and
// tests: 2026-12-04 10:00:00 +08:00.
var referenceAt = time.Date(2026, 12, 4, 2, 0, 0, 0, time.UTC)

// buildRegistry returns the seeded knowledge citation workspace: eight
// citation requests against eight sources whose licenses deliberately cover
// compliant, use-conflict, region-conflict, expiry, future-effective and
// region-embargo branches.
func buildRegistry() model.Registry {
	sources := []model.Source{
		{
			ID: "src-go124-stdlib", Title: "Go 1.24 标准库文档（net/http、time、encoding/json）",
			Publisher: "Go Team / Google LLC", SourceURL: "https://go.dev/doc/go1.24",
			Tags: []string{"go", "stdlib", "reference"},
			License: model.License{
				LicenseID: "BSD-3-CLAUSE-GO", Name: "Go BSD 3-Clause License", Version: "1.0",
				AllowedUses:         []model.Use{model.UseResearch, model.UseEducation, model.UseCitation, model.UseInternal, model.UseCommercial, model.UseRedistribution, model.UseModification, model.UsePublicWeb, model.UseAITraining},
				RequiresAttribution: true,
				AllowedRegions:      []string{"GLOBAL"},
				ValidFrom:           "2025-02-11", ValidTo: "2099-12-31", ValidityTZ: "UTC",
				PageURL:      "https://go.dev/LICENSE",
				TermsSummary: "允许自由使用、修改与再分发，包括商业用途；需保留版权声明与免责声明。",
			},
		},
		{
			ID: "src-open-atlas", Title: "开放知识配图集 · 知识图谱插图 12 幅",
			Publisher: "Open Atlas Collective", SourceURL: "https://example.org/open-atlas",
			Tags: []string{"image", "cc-by"},
			License: model.License{
				LicenseID: "CC-BY-4.0", Name: "Creative Commons Attribution 4.0",
				AllowedUses:         []model.Use{model.UseResearch, model.UseEducation, model.UseCitation, model.UseInternal, model.UseCommercial, model.UseRedistribution, model.UseModification, model.UsePublicWeb, model.UseAITraining},
				RequiresAttribution: true,
				AllowedRegions:      []string{"GLOBAL"},
				ValidFrom:           "2021-05-01", ValidTo: "2099-12-31", ValidityTZ: "UTC",
				PageURL:      "https://creativecommons.org/licenses/by/4.0/",
				TermsSummary: "可商用、可修改、可再分发，必须署名并注明许可链接。",
			},
		},
		{
			ID: "src-paid-report", Title: "《2026 中国智能客服行业白皮书》（付费报告）",
			Publisher: "华衡行业研究院", SourceURL: "https://reports.example.cn/ai-cs-2026",
			Tags: []string{"report", "paid", "china"},
			License: model.License{
				LicenseID: "PHR-Proprietary-1.0", Name: "华衡付费研究许可协议", Version: "1.0",
				AllowedUses:    []model.Use{model.UseResearch, model.UseInternal},
				AllowedRegions: []string{"CN"},
				ValidFrom:      "2025-01-01", ValidTo: "2025-11-30", ValidityTZ: "Asia/Shanghai",
				PageURL:      "https://reports.example.cn/license",
				TermsSummary: "仅授权购买方内部研究使用；禁止公开网络发布、商业转载与再分发；授权期一年。",
			},
		},
		{
			ID: "src-eu-gdpr-dataset", Title: "EU Cross-Border Compliance Dataset 2025",
			Publisher: "EU Open Data Portal", SourceURL: "https://data.europa.eu/datasets/cross-border-compliance-2025",
			Tags: []string{"dataset", "eu", "compliance"},
			License: model.License{
				LicenseID: "EU-ODL-1.2", Name: "EU Open Data Licence v1.2",
				AllowedUses:    []model.Use{model.UseResearch, model.UseEducation, model.UseCitation, model.UseInternal},
				AllowedRegions: []string{"EU", "EEA"},
				ValidFrom:      "2024-01-01", ValidTo: "2026-12-31", ValidityTZ: "Europe/Brussels",
				PageURL:      "https://data.europa.eu/euodl/en",
				TermsSummary: "仅限欧盟/欧洲经济区境内的研究、教学与内部使用；跨地区引用需另行授权。",
			},
		},
		{
			ID: "src-paper-ncnd", Title: "License Compatibility in LLM Knowledge Bases（预印本）",
			Publisher: "arXiv 预印本平台 / 作者团队", SourceURL: "https://arxiv.org/abs/2601.0042",
			Tags: []string{"paper", "cc-by-nc-nd"},
			License: model.License{
				LicenseID: "CC-BY-NC-ND-4.0", Name: "CC 署名-非商业性使用-禁止演绎 4.0",
				AllowedUses:         []model.Use{model.UseResearch, model.UseEducation, model.UseCitation},
				RequiresAttribution: true,
				AllowedRegions:      []string{"GLOBAL"},
				ValidFrom:           "2024-03-15", ValidTo: "2099-12-31", ValidityTZ: "UTC",
				PageURL:      "https://creativecommons.org/licenses/by-nc-nd/4.0/",
				TermsSummary: "允许署名引用与学习；禁止商业用途，禁止修改、翻译或再分发衍生版本。",
			},
		},
		{
			ID: "src-legacy-wiki", Title: "Go 语言旧版 Wiki 词条（2019 社区归档镜像）",
			Publisher: "Go 中文社区 Wiki 归档", SourceURL: "https://go-wiki-archive.example.org/legacy",
			Tags: []string{"wiki", "archive", "expired"},
			License: model.License{
				LicenseID: "CC-BY-SA-3.0-LEGACY", Name: "CC BY-SA 3.0（旧版归档授权）",
				AllowedUses:    []model.Use{model.UseResearch, model.UseEducation, model.UseCitation, model.UseInternal, model.UseRedistribution, model.UseModification, model.UseCommercial},
				AllowedRegions: []string{"GLOBAL"},
				ValidFrom:      "2018-01-01", ValidTo: "2024-12-31", ValidityTZ: "Asia/Shanghai",
				PageURL:      "https://go-wiki-archive.example.org/license",
				TermsSummary: "旧版归档页面的授权有效期至 2024 年底，归档站未完成续期。",
			},
		},
		{
			ID: "src-future-doc", Title: "Go Next 标准库预览文档（2027 版草案）",
			Publisher: "Go 社区预览站", SourceURL: "https://go-next-preview.example.dev/std",
			Tags: []string{"preview", "future"},
			License: model.License{
				LicenseID: "PREVIEW-DOC-1.0", Name: "预览文档许可协议（未生效）",
				AllowedUses:    []model.Use{model.UseResearch, model.UseEducation, model.UseCitation},
				AllowedRegions: []string{"GLOBAL"},
				ValidFrom:      "2027-01-01", ValidTo: "2028-12-31", ValidityTZ: "UTC",
				PageURL:      "https://go-next-preview.example.dev/license",
				TermsSummary: "草案文档许可自 2027-01-01 起生效；生效前仅可阅读，不得作为正式引用来源。",
			},
		},
		{
			ID: "src-embargoed-db", Title: "Global Markets Embargoed Database（受限金融数据库）",
			Publisher: "Meridian Data Ltd.", SourceURL: "https://data.meridian.example/embargoed",
			Tags: []string{"database", "embargo", "restricted"},
			License: model.License{
				LicenseID: "EMBARGO-DATA-2.0", Name: "Meridian 受限数据许可 2.0",
				AllowedUses:    []model.Use{model.UseResearch, model.UseInternal},
				AllowedRegions: []string{},
				DeniedRegions:  []string{"CN", "RU"},
				ValidFrom:      "2022-01-01", ValidTo: "2030-12-31", ValidityTZ: "UTC",
				PageURL:      "https://data.meridian.example/license",
				TermsSummary: "全球范围授权研究使用，但明确禁止 CN、RU 地区的访问、引用与数据导出。",
			},
		},
	}

	citations := []model.CitationRequest{
		{
			ID: "CIT-01", KnowledgeID: "KN-GO124-NOTES", Title: "Go 1.24 新特性知识卡片：omitzero 与 os.Root",
			SourceID: "src-go124-stdlib", IntendedUses: []model.Use{model.UseCitation, model.UseEducation},
			Region: "CN", Note: "技术教程中引用标准库文档段落。",
		},
		{
			ID: "CIT-02", KnowledgeID: "KN-ATLAS-ILLUSTRATION", Title: "产品白皮书配图：知识图谱示意",
			SourceID: "src-open-atlas", IntendedUses: []model.Use{model.UseCommercial, model.UsePublicWeb},
			Region: "US", Note: "商业产品官网使用配图，需署名。",
		},
		{
			ID: "CIT-03", KnowledgeID: "KN-CS-REPORT-2026", Title: "行业趋势章节引用付费白皮书数据",
			SourceID: "src-paid-report", IntendedUses: []model.Use{model.UseCommercial, model.UsePublicWeb},
			Region: "CN", Note: "计划在商业公众号文章中公开发布并引用报告图表。",
		},
		{
			ID: "CIT-04", KnowledgeID: "KN-GDPR-CROSSBORDER", Title: "跨境数据合规知识库引用欧盟数据集",
			SourceID: "src-eu-gdpr-dataset", IntendedUses: []model.Use{model.UseResearch},
			Region: "CN", Note: "中国团队的合规研究项目需要引用该数据集结论。",
		},
		{
			ID: "CIT-05", KnowledgeID: "KN-LLM-LICENSE-PAPER", Title: "论文观点用于商业产品并改写插图",
			SourceID: "src-paper-ncnd", IntendedUses: []model.Use{model.UseCommercial, model.UseModification},
			Region: "US", Note: "商业产品文档计划翻译并改写论文中的许可兼容矩阵图。",
		},
		{
			ID: "CIT-06", KnowledgeID: "KN-GO-WIKI-LEGACY", Title: "引用旧 Wiki 中关于 weak 指针的说明",
			SourceID: "src-legacy-wiki", IntendedUses: []model.Use{model.UseCitation},
			Region: "CN", Note: "教程引用 2019 归档词条的历史说明。",
		},
		{
			ID: "CIT-07", KnowledgeID: "KN-GO-NEXT-PREVIEW", Title: "前瞻文章引用 2027 版预览文档",
			SourceID: "src-future-doc", IntendedUses: []model.Use{model.UseCitation, model.UseEducation},
			Region: "CN", Note: "年度前瞻直播材料引用预览站内容。",
		},
		{
			ID: "CIT-08", KnowledgeID: "KN-MARKETS-EMBARGO", Title: "金融风控研究引用受限数据库",
			SourceID: "src-embargoed-db", IntendedUses: []model.Use{model.UseResearch},
			Region: "CN", Note: "境内研究团队拟在内部研报中引用该库统计。",
		},
	}

	return model.Registry{Version: 1, GeneratedAt: referenceAt, Sources: sources, Citations: citations}
}
