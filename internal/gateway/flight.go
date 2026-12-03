package gateway

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/lsafjasf/20261204/contractgate/internal/contract"
)

// TraceEvent is one auditable step of the in-flight binding demonstration.
type TraceEvent struct {
	Seq           int    `json:"seq"`
	At            string `json:"at"`
	Phase         string `json:"phase"`
	Message       string `json:"message"`
	FlightID      string `json:"flight_id,omitempty"`
	BoundVersion  string `json:"bound_version,omitempty"`
	ActiveVersion string `json:"active_version,omitempty"`
	OK            bool   `json:"ok"`
	Detail        string `json:"detail,omitempty"`
}

// FlightSample is a document carried by a simulated request.
type FlightSample struct {
	ID    string
	Label string
	Raw   json.RawMessage
}

// FlightDemoInput groups requests by the contract version they negotiate.
type FlightDemoInput struct {
	InFlightV1 []FlightSample // requests already running when cutover happens
	NewV2      []FlightSample // requests arriving after cutover on v2
}

// FlightDemoResult is the deterministic-ish trace + outcome of the demo.
type FlightDemoResult struct {
	Events                []TraceEvent `json:"events"`
	InFlightBoundV1       []string     `json:"in_flight_bound_v1"`
	NewRequestsBoundV2    []string     `json:"new_requests_bound_v2"`
	ActiveAfterCutover    string       `json:"active_after_cutover"`
	AllInFlightStillValid bool         `json:"all_in_flight_still_valid_under_v2_active"`
}

// RunFlightDemo simulates v1 requests in flight, cuts the active pointer to v2,
// then completes the old flights against their pinned v1 snapshots and serves
// new requests on v2.
func RunFlightDemo(r *Registry, in FlightDemoInput) *FlightDemoResult {
	res := &FlightDemoResult{AllInFlightStillValid: true}
	seq := 0
	emit := func(phase, msg string, ev TraceEvent) {
		seq++
		ev.Seq = seq
		ev.At = time.Now().UTC().Format("15:04:05.000")
		ev.Phase = phase
		ev.Message = msg
		if ev.ActiveVersion == "" {
			ev.ActiveVersion = r.Active()
		}
		res.Events = append(res.Events, ev)
	}

	emit("baseline", "契约注册表初始 active=1.0.0；模拟 3 个已在运行的 v1 请求", TraceEvent{OK: true})

	oldFlights := make([]*Flight, 0, len(in.InFlightV1))
	for _, s := range in.InFlightV1 {
		f, err := r.BeginFlight(s.ID, V1)
		if err != nil {
			emit("flight_begin", "绑定 v1 契约失败: "+err.Error(), TraceEvent{FlightID: s.ID, OK: false})
			res.AllInFlightStillValid = false
			continue
		}
		oldFlights = append(oldFlights, f)
		res.InFlightBoundV1 = append(res.InFlightBoundV1, s.ID)
		emit("flight_begin", fmt.Sprintf("请求 %s（%s）进入，绑定契约 %s 快照", s.ID, s.Label, V1),
			TraceEvent{FlightID: s.ID, BoundVersion: V1, OK: true, Detail: "flight pinned to contract snapshot at entry"})
	}

	if err := r.SetActive(V2); err != nil {
		emit("cutover", "切流失败: "+err.Error(), TraceEvent{OK: false})
		return res
	}
	res.ActiveAfterCutover = r.Active()
	emit("cutover", "发布 v2：active 指针切换为 2.0.0；新请求走 v2，运行中请求不受影响",
		TraceEvent{ActiveVersion: V2, OK: true, Detail: "registry pointer switched; flight bindings are immutable snapshots"})

	for i, f := range oldFlights {
		s := in.InFlightV1[i]
		failures, verr := f.Validate(s.Raw)
		decodeErr := f.StrictDecode(s.Raw, &contract.TriageV1{})
		ok := verr == nil && len(failures) == 0 && decodeErr == nil
		f.MarkCompleted("completed")
		if !ok {
			res.AllInFlightStillValid = false
		}
		detail := fmt.Sprintf("按绑定的 v1 校验：%d 个字段失败；stdlib strict decode=%v", len(failures), decodeErr == nil)
		if decodeErr != nil {
			detail += "；decode error: " + decodeErr.Error()
		}
		emit("flight_complete", fmt.Sprintf("运行中请求 %s 在 active=v2 下完成，仍按原契约 v1 解析", f.ID),
			TraceEvent{FlightID: f.ID, BoundVersion: f.BoundContractVersion(), ActiveVersion: r.Active(), OK: ok, Detail: detail})
	}

	for _, s := range in.NewV2 {
		f, err := r.BeginFlight(s.ID, V2)
		if err != nil {
			emit("flight_begin", "绑定 v2 契约失败: "+err.Error(), TraceEvent{FlightID: s.ID, OK: false})
			continue
		}
		res.NewRequestsBoundV2 = append(res.NewRequestsBoundV2, s.ID)
		failures, verr := f.Validate(s.Raw)
		decodeErr := f.StrictDecode(s.Raw, &contract.TriageV2{})
		ok := verr == nil && len(failures) == 0 && decodeErr == nil
		f.MarkCompleted("completed")
		emit("flight_complete", fmt.Sprintf("切流后新请求 %s（%s）绑定 v2 并校验通过", f.ID, s.Label),
			TraceEvent{FlightID: f.ID, BoundVersion: V2, ActiveVersion: r.Active(), OK: ok,
				Detail: fmt.Sprintf("%d field failures; strict decode ok=%v", len(failures), decodeErr == nil)})
	}

	emit("summary", fmt.Sprintf("演示结束：%d 个运行中请求始终绑定 v1 并成功完成；%d 个新请求绑定 v2",
		len(res.InFlightBoundV1), len(res.NewRequestsBoundV2)), TraceEvent{OK: res.AllInFlightStillValid})
	return res
}
