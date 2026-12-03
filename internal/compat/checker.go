// Package compat detects whether legacy prompts, callers and parsers remain
// compatible with a new structured-output contract. All contract decoding and
// validation goes through the Go 1.24 standard library (encoding/json).
package compat

import (
	"encoding/json"
	"runtime"
	"time"

	"github.com/lsafjasf/20261204/contractgate/internal/contract"
	"github.com/lsafjasf/20261204/contractgate/internal/mapping"
	"github.com/lsafjasf/20261204/contractgate/internal/mockdata"
)

// Decision values for one legacy actor.
const (
	DecisionNative      = "native_compatible" // already speaks v2
	DecisionMapAdapter  = "map_via_adapter"   // old shape auto-maps to v2
	DecisionMustUpgrade = "must_upgrade"      // unmappable failures remain
)

// CheckResult is the contract check for one document against one contract.
type CheckResult struct {
	SchemaValid  bool               `json:"schema_valid"`
	Failures     []contract.Failure `json:"failures"`
	StrictDecode bool               `json:"strict_decode_ok"`
	StdlibError  string             `json:"stdlib_error,omitempty"`
}

// FieldFinding is a failure pinned to an actor and (optionally) a pipeline stage.
type FieldFinding struct {
	contract.Failure
	Stage          string `json:"stage"` // legacy_vs_v2 | adapter_residual | self_v1
	ActorKind      string `json:"actor_kind"`
	ActorID        string `json:"actor_id"`
	ActorName      string `json:"actor_name"`
	ActorVersion   string `json:"actor_version"`
	TargetContract string `json:"target_contract"`
	Decision       string `json:"decision"`
	ResolvedByMap  bool   `json:"resolved_by_mapping"`
}

// ActorResult is the full compatibility verdict for one mock actor.
type ActorResult struct {
	Kind           string       `json:"kind"`
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	Version        string       `json:"version"`
	Language       string       `json:"language,omitempty"`
	TargetContract string       `json:"target_contract"`
	UpdatedAt      string       `json:"updated_at,omitempty"`
	RawV2          CheckResult  `json:"raw_against_v2"`
	SelfV1         *CheckResult `json:"self_against_declared_v1,omitempty"`
	AdaptedV2      *CheckResult `json:"adapted_against_v2,omitempty"`
	AdaptWarnings  []string     `json:"adapt_warnings,omitempty"`
	Compatible     bool         `json:"compatible"`
	Adaptable      bool         `json:"adaptable"`
	Decision       string       `json:"decision"`
	FailureCount   int          `json:"failure_count"`
}

// Summary aggregates the whole compatibility scan.
type Summary struct {
	ActorsTotal      int `json:"actors_total"`
	Prompts          int `json:"prompts"`
	Callers          int `json:"callers"`
	Parsers          int `json:"parsers"`
	NativeCompatible int `json:"native_compatible"`
	MapViaAdapter    int `json:"map_via_adapter"`
	MustUpgrade      int `json:"must_upgrade"`
	FindingsTotal    int `json:"findings_total"`
	BlockingFields   int `json:"blocking_fields"`
	FailureFields    int `json:"distinct_failure_fields"`
}

// Report is the complete pre-release compatibility result set.
type Report struct {
	GeneratedAt time.Time             `json:"generated_at"`
	Toolchain   string                `json:"toolchain"`
	StandardLib string                `json:"standard_library"`
	Root        string                `json:"root"`
	OldContract string                `json:"old_contract"`
	NewContract string                `json:"new_contract"`
	Diff        *contract.SchemaDiff  `json:"schema_diff"`
	Mapping     *contract.MappingFile `json:"mapping"`
	Actors      []ActorResult         `json:"actors"`
	Findings    []FieldFinding        `json:"findings"`
	Versions    VersionsFile          `json:"legacy_versions"`
	Summary     Summary               `json:"summary"`
}

// Run loads the workspace bundle and executes the full compatibility scan.
func Run(root string) (*Report, error) {
	v1Path, v2Path, mapPath := contract.DefaultPaths(root)
	v1, err := contract.LoadContract(v1Path)
	if err != nil {
		return nil, err
	}
	v2, err := contract.LoadContract(v2Path)
	if err != nil {
		return nil, err
	}
	mf, err := contract.LoadMapping(mapPath)
	if err != nil {
		return nil, err
	}
	bundle, err := mockdata.Load(root)
	if err != nil {
		return nil, err
	}
	return RunWith(bundle, v1, v2, mf, root), nil
}

// RunWith executes the scan against already-loaded inputs (used by tests).
func RunWith(bundle *mockdata.Bundle, v1, v2 *contract.Contract, mf *contract.MappingFile, root string) *Report {
	r := &Report{
		GeneratedAt: time.Now().UTC(),
		Toolchain:   runtime.Version(),
		StandardLib: "Go 1.24 standard library: encoding/json, html/template, net/http, sync, os",
		Root:        root,
		OldContract: v1.FullName(),
		NewContract: v2.FullName(),
		Diff:        contract.Diff(v1, v2, mf.Entries),
		Mapping:     mf,
	}
	r.Versions = BuildVersions(bundle, v1, v2)

	for _, actor := range bundle.All() {
		ar := checkActor(actor, v1, v2, mf)
		r.Actors = append(r.Actors, ar)
		r.appendFindings(actor, ar)
	}
	r.Summary = buildSummary(r)
	return r
}

func checkActor(a mockdata.Actor, v1, v2 *contract.Contract, mf *contract.MappingFile) ActorResult {
	ar := ActorResult{
		Kind: a.Kind, ID: a.ID, Name: a.Name, Version: a.Version,
		Language: a.Language, TargetContract: a.TargetContract, UpdatedAt: a.UpdatedAt,
	}

	// Native v2 actor (e.g. analytics sync already on 2.0.0).
	if a.TargetContract == v2.FullName() {
		ar.RawV2 = checkDocument(a.Sample, v2, &contract.TriageV2{})
		ar.Compatible = ar.RawV2.SchemaValid && ar.RawV2.StrictDecode
		ar.Decision = DecisionNative
		ar.FailureCount = len(ar.RawV2.Failures)
		return ar
	}

	// Legacy actor: self-check its sample against the declared v1 contract.
	self := checkDocument(a.Sample, v1, &contract.TriageV1{})
	ar.SelfV1 = &self

	// Raw compatibility against the new v2 contract (no adapter).
	ar.RawV2 = checkDocument(a.Sample, v2, &contract.TriageV2{})
	ar.Compatible = ar.RawV2.SchemaValid && ar.RawV2.StrictDecode

	// Adapted path: apply declared field mapping, then re-check against v2.
	adapted, err := mapping.Apply(a.Sample, mf)
	if err != nil {
		ar.AdaptWarnings = append(ar.AdaptWarnings, err.Error())
	} else {
		ar.AdaptWarnings = append(ar.AdaptWarnings, adapted.Warnings...)
		ac := checkDocument(adapted.MustJSON(), v2, &contract.TriageV2{})
		ar.AdaptedV2 = &ac
		ar.Adaptable = ac.SchemaValid && ac.StrictDecode
	}

	switch {
	case ar.Compatible:
		ar.Decision = DecisionNative
	case ar.Adaptable:
		ar.Decision = DecisionMapAdapter
	default:
		ar.Decision = DecisionMustUpgrade
	}
	ar.FailureCount = len(ar.RawV2.Failures)
	return ar
}

// checkDocument runs schema-walk validation plus a strict stdlib typed decode.
func checkDocument(raw json.RawMessage, c *contract.Contract, dst any) CheckResult {
	failures, err := contract.ValidateDocument(raw, c)
	cr := CheckResult{Failures: failures}
	if err != nil {
		cr.StdlibError = "schema parse: " + err.Error()
		return cr
	}
	cr.SchemaValid = len(failures) == 0
	if err := contract.StrictDecode(raw, dst); err != nil {
		cr.StdlibError = err.Error()
		cr.StrictDecode = false
	} else {
		cr.StrictDecode = true
	}
	return cr
}

func (r *Report) appendFindings(a mockdata.Actor, ar ActorResult) {
	for _, f := range ar.RawV2.Failures {
		r.Findings = append(r.Findings, FieldFinding{
			Failure: f, Stage: "legacy_vs_v2", ActorKind: a.Kind, ActorID: a.ID,
			ActorName: a.Name, ActorVersion: a.Version, TargetContract: a.TargetContract,
			Decision: ar.Decision, ResolvedByMap: ar.Adaptable,
		})
	}
	if ar.AdaptedV2 != nil {
		for _, f := range ar.AdaptedV2.Failures {
			r.Findings = append(r.Findings, FieldFinding{
				Failure: f, Stage: "adapter_residual", ActorKind: a.Kind, ActorID: a.ID,
				ActorName: a.Name, ActorVersion: a.Version, TargetContract: a.TargetContract,
				Decision: ar.Decision, ResolvedByMap: false,
			})
		}
	}
	if ar.SelfV1 != nil && !ar.SelfV1.SchemaValid {
		for _, f := range ar.SelfV1.Failures {
			r.Findings = append(r.Findings, FieldFinding{
				Failure: f, Stage: "self_v1_drift", ActorKind: a.Kind, ActorID: a.ID,
				ActorName: a.Name, ActorVersion: a.Version, TargetContract: a.TargetContract,
				Decision: ar.Decision, ResolvedByMap: false,
			})
		}
	}
}

func buildSummary(r *Report) Summary {
	s := Summary{ActorsTotal: len(r.Actors)}
	fieldPaths := map[string]bool{}
	for _, a := range r.Actors {
		switch a.Kind {
		case "prompt":
			s.Prompts++
		case "caller":
			s.Callers++
		case "parser":
			s.Parsers++
		}
		switch a.Decision {
		case DecisionNative:
			s.NativeCompatible++
		case DecisionMapAdapter:
			s.MapViaAdapter++
		case DecisionMustUpgrade:
			s.MustUpgrade++
		}
	}
	for _, f := range r.Findings {
		if f.Stage != "legacy_vs_v2" {
			continue
		}
		s.FindingsTotal++
		if f.Severity == "blocking" {
			s.BlockingFields++
		}
		fieldPaths[f.FieldPath] = true
	}
	s.FailureFields = len(fieldPaths)
	return s
}
