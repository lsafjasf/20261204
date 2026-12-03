// ranker 是来源权威排序工具的命令行入口，仅使用 Go 1.24 标准库。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"uid4-0008/internal/rank"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "mock":
		err = cmdMock()
	case "rank":
		err = cmdRank()
	case "set-level":
		err = cmdSetLevel(os.Args[2:])
	case "bump-rule":
		err = cmdBumpRule(os.Args[2:])
	case "override":
		err = cmdOverride(os.Args[2:])
	case "version":
		err = cmdVersion()
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `用法: ranker <命令>
  mock        生成种子数据与本地 mock(旧排序、权威样例)
  rank        全量排序,保留冲突来源并输出冲突结果页
  set-level   修改来源权威等级并重算受影响结果  -source ID -level N
  bump-rule   升级权威规则版本并重算全部结果    [-notes 说明]
  override    记录管理员覆盖(理由+有效期)       -claim-key K -claim 文本 -reason 理由 [-admin 名字] [-valid-days N]
  version     显示当前权威规则版本`)
}

func now() time.Time { return time.Now().UTC() }

// cmdMock 生成 data/ 种子数据与 artifacts/mock/ 下的旧排序、权威样例。
func cmdMock() error {
	ts := now()
	sources := rank.MockSources(ts)
	claims := rank.MockClaims()
	rules := rank.DefaultRules(ts)
	if _, err := os.Stat(rank.SourcesFile); os.IsNotExist(err) {
		if err := rank.SaveSources(sources); err != nil {
			return err
		}
		if err := rank.SaveRules(rules); err != nil {
			return err
		}
		if err := saveClaims(claims); err != nil {
			return err
		}
	} else {
		if sources, err = rank.LoadSources(); err != nil {
			return err
		}
		if rules, err = rank.LoadRules(); err != nil {
			return err
		}
		if claims, err = rank.LoadClaims(); err != nil {
			return err
		}
	}
	q := rank.MockQuery()
	legacy := rank.BuildLegacyRanking(q, sources, claims, rules, ts)
	if err := saveMock("legacy-ranking.json", legacy); err != nil {
		return err
	}
	if err := saveMock("authority-samples.json", rank.BuildAuthoritySamples(rules, ts)); err != nil {
		return err
	}
	fmt.Println("已生成本地 mock: artifacts/mock/legacy-ranking.json, artifacts/mock/authority-samples.json")
	return nil
}

func saveClaims(claims []rank.Claim) error {
	return saveJSON(rank.ClaimsFile, claims)
}

func saveMock(name string, v any) error {
	return saveJSON(rank.MockDir+"/"+name, v)
}

func saveJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// loadAll 读取排序所需的全部输入。
func loadAll() ([]rank.Source, []rank.Claim, rank.Rules, []rank.Override, error) {
	sources, err := rank.LoadSources()
	if err != nil {
		return nil, nil, rank.Rules{}, nil, fmt.Errorf("缺少来源配置,请先运行 ranker mock: %w", err)
	}
	claims, err := rank.LoadClaims()
	if err != nil {
		return nil, nil, rank.Rules{}, nil, err
	}
	rules, err := rank.LoadRules()
	if err != nil {
		return nil, nil, rank.Rules{}, nil, err
	}
	overrides, err := rank.LoadOverrides()
	if err != nil {
		return nil, nil, rank.Rules{}, nil, err
	}
	return sources, claims, rules, overrides, nil
}

// cmdRank 全量排序并输出当前结果与冲突结果页。
func cmdRank() error {
	sources, claims, rules, overrides, err := loadAll()
	if err != nil {
		return err
	}
	res := rank.BuildResult(rank.MockQuery(), sources, claims, rules, overrides, now())
	if err := rank.SaveResult(res); err != nil {
		return err
	}
	if err := rank.WriteConflictPages(res); err != nil {
		return err
	}
	fmt.Printf("排序完成: %d 组, %d 个冲突, 规则版本 v%d -> %s\n",
		len(res.Groups), res.ConflictCount, res.RuleVersion, rank.ResultFile)
	return nil
}

// recomputeAndSave 在规则或来源等级变化后重算受影响结果。
func recomputeAndSave(changedSources []string, ruleChanged bool, extraKeys ...string) error {
	sources, claims, rules, overrides, err := loadAll()
	if err != nil {
		return err
	}
	old, err := rank.LoadResult()
	if err != nil {
		return err
	}
	res, rep := rank.Recompute(old, rank.MockQuery(), sources, claims, rules,
		overrides, changedSources, ruleChanged, extraKeys, now())
	if err := rank.SaveResult(res); err != nil {
		return err
	}
	if err := rank.WriteConflictPages(res); err != nil {
		return err
	}
	if err := rank.SaveReport(rep); err != nil {
		return err
	}
	fmt.Printf("重算完成: 受影响 claim_key=%v, 规则版本 v%d\n",
		rep.AffectedClaimKeys, rep.RuleVersion)
	return nil
}

// cmdSetLevel 修改来源权威等级，然后只重算引用该来源的结果。
func cmdSetLevel(args []string) error {
	fs := flag.NewFlagSet("set-level", flag.ExitOnError)
	sourceID := fs.String("source", "", "来源 ID")
	level := fs.Int("level", 0, "新的权威等级(1-5)")
	fs.Parse(args)
	if *sourceID == "" || *level < 1 || *level > 5 {
		return fmt.Errorf("需要 -source ID 与 -level 1..5")
	}
	sources, err := rank.LoadSources()
	if err != nil {
		return err
	}
	found := false
	for i := range sources {
		if sources[i].ID == *sourceID {
			sources[i].AuthorityLevel = *level
			found = true
		}
	}
	if !found {
		return fmt.Errorf("来源 %q 不存在", *sourceID)
	}
	if err := rank.SaveSources(sources); err != nil {
		return err
	}
	return recomputeAndSave([]string{*sourceID}, false)
}

// cmdBumpRule 升级权威规则版本并重算全部受影响结果。
func cmdBumpRule(args []string) error {
	fs := flag.NewFlagSet("bump-rule", flag.ExitOnError)
	notes := fs.String("notes", "", "规则变更说明")
	fs.Parse(args)
	rules, err := rank.LoadRules()
	if err != nil {
		return err
	}
	rules.Version++
	rules.UpdatedAt = now()
	if err := rank.SaveRules(rules); err != nil {
		return err
	}
	if *notes != "" {
		fmt.Println("规则说明:", *notes)
	}
	return recomputeAndSave(nil, true)
}

// cmdOverride 记录管理员覆盖(理由+有效期)到 JSON 文件并重算受影响分组。
func cmdOverride(args []string) error {
	fs := flag.NewFlagSet("override", flag.ExitOnError)
	key := fs.String("claim-key", "", "目标 claim_key")
	claim := fs.String("claim", "", "被置顶的说法文本")
	reason := fs.String("reason", "", "覆盖理由(必填)")
	admin := fs.String("admin", "admin", "管理员标识")
	validDays := fs.Int("valid-days", 30, "有效期天数")
	fs.Parse(args)
	if *key == "" || *claim == "" || *reason == "" {
		return fmt.Errorf("需要 -claim-key、-claim 与 -reason")
	}
	if *validDays < 1 {
		return fmt.Errorf("-valid-days 必须 >= 1")
	}
	overrides, err := rank.LoadOverrides()
	if err != nil {
		return err
	}
	ts := now()
	overrides = append(overrides, rank.Override{
		ID:        fmt.Sprintf("ovr-%d", ts.UnixNano()),
		Admin:     *admin,
		ClaimKey:  *key,
		Claim:     *claim,
		Reason:    *reason,
		CreatedAt: ts,
		ExpiresAt: ts.Add(time.Duration(*validDays) * 24 * time.Hour),
	})
	if err := rank.SaveOverrides(overrides); err != nil {
		return err
	}
	fmt.Printf("覆盖已记录到 %s (有效期 %d 天)\n", rank.OverrideFile, *validDays)
	return recomputeAndSave(nil, false, *key)
}

// cmdVersion 显示当前权威规则版本。
func cmdVersion() error {
	rules, err := rank.LoadRules()
	if err != nil {
		return err
	}
	fmt.Printf("权威规则版本: v%d (更新于 %s)\n", rules.Version,
		rules.UpdatedAt.Format(time.RFC3339))
	return nil
}
