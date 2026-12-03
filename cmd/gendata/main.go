// gendata 生成确定性的历史样例集（mock 数据），供模拟器回放使用。
package main

import (
	"flag"
	"fmt"
	"hash/fnv"

	"qcrouter/internal/domain"
	"qcrouter/internal/samples"
)

func hashUnit(parts ...string) float64 {
	h := fnv.New64a()
	for _, part := range parts {
		h.Write([]byte(part))
		h.Write([]byte("|"))
	}
	return float64(h.Sum64()%1_000_000) / 1_000_000
}

func main() {
	out := flag.String("out", "testdata/samples.json", "样例输出路径")
	count := flag.Int("count", 30, "生成样例数量")
	flag.Parse()

	difficulties := []string{"easy", "medium", "hard"}
	tenants := []string{"tenant-a", "tenant-b", "tenant-c"}
	set := samples.Set{Source: "seed://historical-samples/v1", Version: "v1"}

	for i := range *count {
		id := fmt.Sprintf("req-%04d", i+1)
		difficulty := difficulties[i%len(difficulties)]
		tenant := tenants[i%len(tenants)]
		tokensIn := int64(400 + hashUnit("in", id)*1800)
		tokensOut := int64(150 + hashUnit("out", id)*900)
		sample := domain.Sample{
			ID:         id,
			Source:     "historical-log/2026-11",
			Tenant:     tenant,
			Difficulty: difficulty,
			TokensIn:   tokensIn,
			TokensOut:  tokensOut,
			RecordedAt: fmt.Sprintf("2026-11-%02dT09:%02d:00Z", 1+i%28, i%60),
		}
		switch {
		case i%7 == 0:
			sample.MaxLatency = 350
			sample.MaxCost = 0.02
		case i%5 == 0:
			sample.MaxLatency = 700
		default:
			sample.MaxCost = 0.05
		}
		set.Samples = append(set.Samples, sample)
	}

	if err := samples.Save(*out, set); err != nil {
		panic(err)
	}
	fmt.Printf("已生成 %d 条历史样例 -> %s（来源 %s）\n", len(set.Samples), *out, set.Source)
}
