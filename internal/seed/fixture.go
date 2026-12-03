package seed

import (
	"fmt"
	"strings"

	"github.com/lsafjasf/20261204/licenseaudit/internal/mock"
	"github.com/lsafjasf/20261204/licenseaudit/internal/model"
)

// buildFixture builds the local mock dataset: license pages for every source
// and replacement, the replacement catalog and the per-conflict suggestion
// rules. The audit service talks to this fixture over HTTP.
func buildFixture(reg model.Registry) *mock.Fixture {
	catalog := []model.Replacement{
		{
			SourceID: "alt-open-industry-report", Title: "《2026 智能客服行业开放数据报告》",
			Publisher: "开放数据联盟（Open Data Alliance）", Score: 0.95,
			Reason:  "与付费白皮书同主题，数据口径一致；CC BY 4.0 明确允许商业使用与公开发布，地区全球开放且有效期覆盖审计时点。",
			PageURL: "https://open-data.example.org/cs-report-2026/license",
			License: model.License{
				LicenseID: "CC-BY-4.0", Name: "Creative Commons Attribution 4.0",
				AllowedUses:         []model.Use{model.UseResearch, model.UseEducation, model.UseCitation, model.UseInternal, model.UseCommercial, model.UseRedistribution, model.UseModification, model.UsePublicWeb, model.UseAITraining},
				RequiresAttribution: true, AllowedRegions: []string{"GLOBAL"},
				ValidFrom: "2025-06-01", ValidTo: "2028-06-30", ValidityTZ: "Asia/Shanghai",
				PageURL:      "https://creativecommons.org/licenses/by/4.0/",
				TermsSummary: "开放数据报告，可商用、可转载、可改写，需署名开放数据联盟。",
			},
		},
		{
			SourceID: "alt-global-open-dataset", Title: "Global Cross-Border Compliance Open Dataset",
			Publisher: "Global Open Data Foundation", Score: 0.92,
			Reason:  "覆盖欧盟数据集的全部合规字段，并以 CC0 释放到公有领域；无地区限制，CN 团队可直接研究引用。",
			PageURL: "https://data.global-open.example/compliance/license",
			License: model.License{
				LicenseID: "CC0-1.0", Name: "Creative Commons Zero 1.0（公有领域贡献）",
				AllowedUses:    []model.Use{model.UseResearch, model.UseEducation, model.UseCitation, model.UseInternal, model.UseCommercial, model.UseRedistribution, model.UseModification, model.UsePublicWeb, model.UseAITraining},
				AllowedRegions: []string{"GLOBAL"},
				ValidFrom:      "2023-01-01", ValidTo: "2099-12-31", ValidityTZ: "UTC",
				PageURL:      "https://creativecommons.org/publicdomain/zero/1.0/",
				TermsSummary: "CC0 公有领域，放弃全部著作权，无用途与地区限制。",
			},
		},
		{
			SourceID: "alt-paper-ccby", Title: "License Compatibility in LLM Knowledge Bases（作者开放版）",
			Publisher: "作者团队 / OpenReview", Score: 0.97,
			Reason:  "同一论文的作者自存档版本，采用 CC BY 4.0：允许商业使用、翻译改写与再分发，满足本次全部用途。",
			PageURL: "https://openreview.example/pdf/license-compat-llm",
			License: model.License{
				LicenseID: "CC-BY-4.0", Name: "Creative Commons Attribution 4.0",
				AllowedUses:         []model.Use{model.UseResearch, model.UseEducation, model.UseCitation, model.UseInternal, model.UseCommercial, model.UseRedistribution, model.UseModification, model.UsePublicWeb, model.UseAITraining},
				RequiresAttribution: true, AllowedRegions: []string{"GLOBAL"},
				ValidFrom: "2024-04-01", ValidTo: "2099-12-31", ValidityTZ: "UTC",
				PageURL:      "https://creativecommons.org/licenses/by/4.0/",
				TermsSummary: "作者开放版允许商业与演绎，需按要求署名。",
			},
		},
		{
			SourceID: "alt-paper-nc-sa", Title: "License Compatibility in LLM Knowledge Bases（第三方转载版）",
			Publisher: "某论文聚合站", Score: 0.58,
			Reason:  "内容相近，但转载页标注 CC BY-NC-SA 4.0，仍禁止商业用途，不能满足商业+改写需求。",
			PageURL: "https://paper-mirror.example/license-compat",
			License: model.License{
				LicenseID: "CC-BY-NC-SA-4.0", Name: "CC 署名-非商业性使用-相同方式共享 4.0",
				AllowedUses:         []model.Use{model.UseResearch, model.UseEducation, model.UseCitation, model.UseInternal, model.UseModification, model.UseRedistribution},
				RequiresAttribution: true, AllowedRegions: []string{"GLOBAL"},
				ValidFrom: "2024-05-01", ValidTo: "2099-12-31", ValidityTZ: "UTC",
				PageURL:      "https://creativecommons.org/licenses/by-nc-sa/4.0/",
				TermsSummary: "非商业且相同方式共享，商业用途与闭源衍生不被允许。",
			},
		},
		{
			SourceID: "alt-legacy-mirror-expired", Title: "Go Wiki 2024 镜像站（旧词条）",
			Publisher: "社区镜像志愿者", Score: 0.61,
			Reason:  "主题与旧 Wiki 词条一致，但镜像页声明的授权窗口已于 2024-06-30 结束，当前不可作为合规来源。",
			PageURL: "https://go-wiki-mirror.example.org/legacy/license",
			License: model.License{
				LicenseID: "CC-BY-SA-4.0-MIRROR", Name: "CC BY-SA 4.0（镜像站临时授权）",
				AllowedUses:    []model.Use{model.UseResearch, model.UseEducation, model.UseCitation, model.UseInternal, model.UseCommercial, model.UseRedistribution, model.UseModification},
				AllowedRegions: []string{"GLOBAL"},
				ValidFrom:      "2019-01-01", ValidTo: "2024-06-30", ValidityTZ: "Asia/Shanghai",
				PageURL:      "https://go-wiki-mirror.example.org/license",
				TermsSummary: "镜像站临时授权已到期，志愿者尚未取得版权方续期。",
			},
		},
		{
			SourceID: "alt-current-stdlib-docs", Title: "Go 1.24 标准库官方文档（当前稳定版）",
			Publisher: "Go Team / Google LLC", Score: 0.90,
			Reason:  "Go 1.24 为当前稳定版本，官方文档采用 BSD 许可，允许引用与教学用途，有效期长期且全球可用。",
			PageURL: "https://go.dev/doc/go1.24",
			License: model.License{
				LicenseID: "BSD-3-CLAUSE-GO", Name: "Go BSD 3-Clause License",
				AllowedUses:         []model.Use{model.UseResearch, model.UseEducation, model.UseCitation, model.UseInternal, model.UseCommercial, model.UseRedistribution, model.UseModification, model.UsePublicWeb, model.UseAITraining},
				RequiresAttribution: true, AllowedRegions: []string{"GLOBAL"},
				ValidFrom: "2025-02-11", ValidTo: "2099-12-31", ValidityTZ: "UTC",
				PageURL:      "https://go.dev/LICENSE",
				TermsSummary: "Go 官方文档许可，保留版权声明即可自由引用。",
			},
		},
	}

	rules := []mock.SuggestRule{
		{SourceID: "src-paid-report", ReplacementIDs: []string{"alt-open-industry-report"}, Note: "付费报告的同主题开放替代。"},
		{SourceID: "src-eu-gdpr-dataset", ReplacementIDs: []string{"alt-global-open-dataset"}, Note: "跨地区合规数据的全球开放替代。"},
		{SourceID: "src-paper-ncnd", ReplacementIDs: []string{"alt-paper-ccby", "alt-paper-nc-sa"}, Note: "优先作者开放 CC BY 版本；转载 NC-SA 版本仅作对照。"},
		{SourceID: "src-legacy-wiki", ReplacementIDs: []string{"alt-legacy-mirror-expired"}, Note: "仅找到同样授权过期的镜像，需引擎复核。"},
		{SourceID: "src-future-doc", ReplacementIDs: []string{"alt-current-stdlib-docs"}, Note: "未生效预览文档改用当前稳定版官方文档。"},
		{
			SourceID: "src-embargoed-db", ReplacementIDs: []string{},
			NoReplacementReason: "该数据库许可明确禁止 CN 地区访问与引用；本地 mock 替代目录中没有同主题且面向 CN 的合规来源，建议更换知识来源或取得 Meridian 书面地区授权。",
			Note:                "地区禁运场景，mock 不返回可用替换。",
		},
	}

	pages := make([]mock.PageFixture, 0, len(reg.Sources)+len(catalog))
	for _, src := range reg.Sources {
		pages = append(pages, mock.PageFixture{
			SourceID: src.ID, LicenseID: src.License.LicenseID, Title: src.Title,
			PageURL: src.License.PageURL, Language: "zh-CN", Body: renderLicensePage(src.Title, src.Publisher, src.License),
		})
	}
	for _, rep := range catalog {
		pages = append(pages, mock.PageFixture{
			SourceID: rep.SourceID, LicenseID: rep.License.LicenseID, Title: rep.Title,
			PageURL: rep.PageURL, Language: "zh-CN", Body: renderLicensePage(rep.Title, rep.Publisher, rep.License),
		})
	}

	return &mock.Fixture{
		Service: mock.ServiceName,
		Version: "mock-fixture-2026-12-04",
		Note:    "知识引用许可审计本地 mock：许可证页与可替换来源建议均为确定性夹具数据。",
		Pages:   pages,
		Catalog: catalog,
		Rules:   rules,
	}
}

// renderLicensePage renders a readable license page whose three audited
// dimensions are explicit in the body text.
func renderLicensePage(title, publisher string, lic model.License) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 许可证页 · %s\n\n", title)
	fmt.Fprintf(&b, "发布方：%s\n", publisher)
	fmt.Fprintf(&b, "许可证：%s（%s）\n", lic.Name, lic.LicenseID)
	fmt.Fprintf(&b, "许可主页：%s\n\n", lic.PageURL)

	fmt.Fprintf(&b, "## 一、允许用途\n")
	if len(lic.AllowedUses) == 0 {
		b.WriteString("未授予任何用途。\n")
	} else {
		for _, u := range lic.AllowedUses {
			fmt.Fprintf(&b, "- %s（%s）\n", model.UseLabel(u), u)
		}
	}
	if lic.RequiresAttribution {
		b.WriteString("- 署名要求：必须保留作者/发布方署名与本许可证链接。\n")
	}
	b.WriteString("\n")

	fmt.Fprintf(&b, "## 二、地区限制\n")
	if len(lic.DeniedRegions) > 0 {
		fmt.Fprintf(&b, "- 明确禁止地区：%s\n", strings.Join(lic.DeniedRegions, "、"))
	}
	if len(lic.AllowedRegions) == 0 {
		b.WriteString("- 允许地区：全球（未设置地区白名单）。\n")
	} else {
		fmt.Fprintf(&b, "- 允许地区：%s（GLOBAL 表示全球）。\n", strings.Join(lic.AllowedRegions, "、"))
	}
	b.WriteString("\n")

	fmt.Fprintf(&b, "## 三、有效期\n")
	fmt.Fprintf(&b, "- 生效日期：%s（按 %s 时区日历日）\n", lic.ValidFrom, lic.ValidityTZ)
	fmt.Fprintf(&b, "- 到期日期：%s（当日结束后失效）\n", lic.ValidTo)
	if lic.TermsSummary != "" {
		fmt.Fprintf(&b, "- 条款摘要：%s\n", lic.TermsSummary)
	}
	b.WriteString("\n> 本页面由本地 mock 许可门户接口提供，供审计系统通过 HTTP 读取与留痕。\n")
	return b.String()
}
