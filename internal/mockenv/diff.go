package mockenv

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"handover/internal/domain"
)

// Provider serves local mock environment profiles and computes version diffs.
// It is safe for concurrent use; tests may override the receiver profile to
// simulate a version change after confirmation.
type Provider struct {
	mu             sync.RWMutex
	source         domain.EnvironmentRef
	receiver       domain.EnvironmentRef
	receiverGrants []string
	now            func() time.Time
}

// New returns the default deterministic mock provider.
func New() *Provider {
	return &Provider{
		source:         SourceProfile(),
		receiver:       ReceiverProfile(),
		receiverGrants: ReceiverGrants(),
		now:            func() time.Time { return time.Now().UTC() },
	}
}

// WithClock overrides the check timestamp (tests).
func (p *Provider) WithClock(now func() time.Time) *Provider {
	p.now = now
	return p
}

// SetReceiver replaces the current receiver profile (drift simulation).
func (p *Provider) SetReceiver(profile domain.EnvironmentRef) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.receiver = profile
}

// SetReceiverGrants replaces the receiver capability set (policy tests).
func (p *Provider) SetReceiverGrants(grants []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.receiverGrants = append([]string(nil), grants...)
}

// Source returns the mock source profile.
func (p *Provider) Source() domain.EnvironmentRef {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.source
}

// Receiver returns the current mock receiver profile.
func (p *Provider) Receiver() domain.EnvironmentRef {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.receiver
}

// Grants returns the receiver capability scopes.
func (p *Provider) Grants() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return append([]string(nil), p.receiverGrants...)
}

// Diff compares a handover baseline against the provider's current receiver
// environment. Every added/removed/changed coordinate forces re-confirm.
func (p *Provider) Diff(baseline domain.EnvironmentRef) domain.DiffReport {
	p.mu.RLock()
	target := p.receiver
	mockSource := MockSource
	now := p.now
	p.mu.RUnlock()

	report := domain.DiffReport{
		Source:     baseline,
		Target:     target,
		CheckedAt:  now(),
		MockSource: mockSource,
		Diffs:      []domain.VersionDiff{},
	}

	baseCoords := append([]domain.VersionCoordinate{baseline.Model}, baseline.Tools...)
	curCoords := append([]domain.VersionCoordinate{target.Model}, target.Tools...)
	baseByKey := make(map[string]domain.VersionCoordinate, len(baseCoords))
	for _, c := range baseCoords {
		baseByKey[c.CoordinateKey()] = c
	}
	curByKey := make(map[string]domain.VersionCoordinate, len(curCoords))
	for _, c := range curCoords {
		curByKey[c.CoordinateKey()] = c
	}

	keySet := make(map[string]struct{})
	for k := range baseByKey {
		keySet[k] = struct{}{}
	}
	for k := range curByKey {
		keySet[k] = struct{}{}
	}
	ordered := make([]string, 0, len(keySet))
	for k := range keySet {
		ordered = append(ordered, k)
	}
	sort.Strings(ordered)

	for _, key := range ordered {
		base, inBase := baseByKey[key]
		cur, inCur := curByKey[key]
		switch {
		case inBase && !inCur:
			report.Diffs = append(report.Diffs, domain.VersionDiff{
				Kind: base.Kind, Name: base.Name, Change: domain.DiffRemoved,
				From: base.Version, Severity: "high", RequiresReconfirm: true,
				Message: fmt.Sprintf("%s %s 在新会话环境中已移除（原版本 %s），相关行为可能不可用，需重新确认。",
					kindLabel(base.Kind), base.Name, base.Version),
			})
		case !inBase && inCur:
			report.Diffs = append(report.Diffs, domain.VersionDiff{
				Kind: cur.Kind, Name: cur.Name, Change: domain.DiffAdded,
				To: cur.Version, Severity: "medium", RequiresReconfirm: true,
				Message: fmt.Sprintf("新会话新增%s %s@%s，交接包未记录该能力，需重新确认是否启用。",
					kindLabel(cur.Kind), cur.Name, cur.Version),
			})
		case base.Version != cur.Version:
			sev := severityFor(base.Version, cur.Version)
			report.Diffs = append(report.Diffs, domain.VersionDiff{
				Kind: cur.Kind, Name: cur.Name, Change: domain.DiffChanged,
				From: base.Version, To: cur.Version, Severity: sev, RequiresReconfirm: true,
				Message: fmt.Sprintf("%s %s 版本由 %s 变为 %s（%s），模型/工具行为可能存在差异，必须重新确认后才能恢复。",
					kindLabel(cur.Kind), cur.Name, base.Version, cur.Version, severityHint(sev)),
			})
		default:
			report.Diffs = append(report.Diffs, domain.VersionDiff{
				Kind: cur.Kind, Name: cur.Name, Change: domain.DiffUnchanged,
				From: cur.Version, To: cur.Version, Severity: "none", RequiresReconfirm: false,
				Message: fmt.Sprintf("%s %s 版本一致（%s）。", kindLabel(cur.Kind), cur.Name, cur.Version),
			})
		}
	}

	for _, d := range report.Diffs {
		if d.RequiresReconfirm {
			report.Changed = true
			report.ChangedCount++
		}
	}
	report.Fingerprint = domain.Fingerprint(diffFingerprintParts(report))
	if report.Changed {
		report.Notice = fmt.Sprintf("本地 mock 检测到 %d 项模型/工具版本变化；接收方必须逐项知悉并显式重新确认。", report.ChangedCount)
	} else {
		report.Notice = "本地 mock 未检测到模型或工具版本变化；仍需接收方显式确认交接。"
	}
	return report
}

func kindLabel(kind string) string {
	if kind == "model" {
		return "模型"
	}
	return "工具"
}

// diffFingerprintParts returns the stable subset used for drift detection.
func diffFingerprintParts(r domain.DiffReport) []string {
	parts := make([]string, 0, len(r.Diffs))
	for _, d := range r.Diffs {
		parts = append(parts, strings.Join([]string{d.Kind, d.Name, string(d.Change), d.From, d.To}, "|"))
	}
	sort.Strings(parts)
	return parts
}

// parseSemver parses "v?MAJOR.MINOR.PATCH" with optional prerelease suffix.
func parseSemver(v string) (major, minor, patch int, ok bool) {
	v = strings.TrimSpace(strings.TrimPrefix(v, "v"))
	core := strings.SplitN(v, "-", 2)[0]
	segments := strings.Split(core, ".")
	nums := make([]int, 3)
	for i := 0; i < 3 && i < len(segments); i++ {
		n, err := strconv.Atoi(strings.TrimSpace(segments[i]))
		if err != nil {
			return 0, 0, 0, false
		}
		nums[i] = n
	}
	return nums[0], nums[1], nums[2], true
}

func severityFor(from, to string) string {
	fMaj, fMin, _, fOK := parseSemver(from)
	tMaj, tMin, _, tOK := parseSemver(to)
	if !fOK || !tOK {
		return "medium"
	}
	if fMaj != tMaj {
		return "high"
	}
	if fMaj == 0 && fMin != tMin {
		// 0.x coordinates: a minor bump is treated as a breaking change.
		return "high"
	}
	if fMin != tMin {
		return "medium"
	}
	return "low"
}

func severityHint(sev string) string {
	switch sev {
	case "high":
		return "高风险差异"
	case "medium":
		return "中风险差异"
	case "low":
		return "低风险差异"
	default:
		return "无差异"
	}
}
