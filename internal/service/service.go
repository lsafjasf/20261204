package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"docparse/internal/detection"
	"docparse/internal/idgen"
	"docparse/internal/mock"
	"docparse/internal/model"
	"docparse/internal/parser"
	"docparse/internal/store"
	"docparse/internal/textdiff"
)

var (
	ErrEmptyUpload = errors.New("empty upload")
	ErrRunNotFound = errors.New("run not found")
)

type CompatibilityAdvisor interface {
	RecommendCompatibility(ctx context.Context, req mock.CompatibilityRequest) (mock.CompatibilityResponse, error)
}

type Service struct {
	Store        *store.Store
	Detector     *detection.Detector
	Registry     *parser.Registry
	Advisor      CompatibilityAdvisor
	ParseTimeout time.Duration
}

func New(stateStore *store.Store, detector *detection.Detector, registry *parser.Registry, advisor CompatibilityAdvisor) *Service {
	return &Service{
		Store:        stateStore,
		Detector:     detector,
		Registry:     registry,
		Advisor:      advisor,
		ParseTimeout: 30 * time.Second,
	}
}

func (s *Service) Ingest(ctx context.Context, fileName string, data []byte) (*model.DocumentView, error) {
	if s.Store == nil || s.Detector == nil || s.Registry == nil {
		return nil, errors.New("service dependencies are incomplete")
	}
	if len(data) == 0 {
		return nil, ErrEmptyUpload
	}
	name := sanitizeFileName(fileName)
	detected, err := s.Detector.Detect(ctx, name, data)
	if err != nil {
		return nil, err
	}
	docID := idgen.New("doc")
	sourcePath, err := s.Store.SaveSource(docID, data)
	if err != nil {
		return nil, err
	}
	run := s.execute(ctx, docID, name, data, detected)
	doc := model.Document{
		ID:         docID,
		FileName:   name,
		SourcePath: sourcePath,
		Size:       int64(len(data)),
		SHA256:     detected.SHA256,
		Detection:  detected,
	}
	if _, err := s.Store.CreateDocument(doc, run); err != nil {
		_ = os.Remove(sourcePath)
		return nil, err
	}
	return s.Store.GetView(docID)
}

func (s *Service) Reparse(ctx context.Context, docID string) (*model.DocumentView, error) {
	doc, err := s.Store.GetDocument(docID)
	if err != nil {
		return nil, err
	}
	data, err := s.Store.ReadSource(doc)
	if err != nil {
		return nil, err
	}
	detected, err := s.Detector.Detect(ctx, doc.FileName, data)
	if err != nil {
		return nil, err
	}
	run := s.execute(ctx, docID, doc.FileName, data, detected)
	if _, err := s.Store.AppendRun(docID, run, &detected); err != nil {
		return nil, err
	}
	return s.Store.GetView(docID)
}

func (s *Service) Rollback(docID, targetRunID, note string) (*model.DocumentView, model.Rollback, error) {
	if len(note) > 2_000 {
		return nil, model.Rollback{}, errors.New("rollback note is too long")
	}
	return s.Store.Rollback(docID, targetRunID, strings.TrimSpace(note))
}

func (s *Service) ListDocuments() []model.Document {
	return s.Store.ListDocuments()
}

func sanitizeFileName(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	if name == "." || name == "/" || name == "" {
		return "upload.bin"
	}
	return name
}

func (s *Service) execute(ctx context.Context, docID, fileName string, data []byte, detected model.Detection) model.Run {
	startedAt := time.Now().UTC()
	selection := model.ParserSelection{
		MockSource: detected.RecognizedBy,
		SelectedAt: startedAt,
		Rationale: []string{
			fmt.Sprintf("local mock recognized format %s with confidence %.2f", detected.Format, detected.Confidence),
			encryptionRationale(detected.Encryption),
			damageRationale(detected.Damage),
		},
	}
	run := model.Run{
		ID:         idgen.New("run"),
		DocumentID: docID,
		StartedAt:  startedAt,
		Selection:  selection,
	}
	primary, ok := s.Registry.Primary(detected.Format)
	if !ok {
		run.Status = model.RunFailed
		run.Primary = attemptWithoutParser("unsupported_format", "no primary parser is registered for "+detected.Format, startedAt)
		run.Selection.Rationale = append(run.Selection.Rationale, "no primary parser matched the detected format")
		run.CompletedAt = time.Now().UTC()
		return run
	}
	run.Selection.Primary = primary.Ref()
	run.Selection.Rationale = append(run.Selection.Rationale,
		fmt.Sprintf("primary parser %s@%s selected for %s", primary.Ref().ID, primary.Ref().Version, detected.Format),
	)
	primaryAttempt := s.runParser(ctx, primary, parser.Input{FileName: fileName, Data: data, Detection: detected})
	run.Primary = primaryAttempt
	if primaryAttempt.Failure == nil {
		run.Status = model.RunPrimarySuccess
		run.CompletedAt = time.Now().UTC()
		return run
	}
	run.Selection.Rationale = append(run.Selection.Rationale,
		fmt.Sprintf("primary parser failed at %s: %s", primaryAttempt.Failure.Code, primaryAttempt.Failure.Message),
	)
	if s.Advisor == nil {
		run.Selection.Rationale = append(run.Selection.Rationale, "compatibility recommendation unavailable: advisor is not configured")
		run.Status = model.RunFailed
		run.CompletedAt = time.Now().UTC()
		return run
	}
	recommendation, err := s.Advisor.RecommendCompatibility(ctx, mock.CompatibilityRequest{
		Format:         detected.Format,
		Primary:        primary.Ref(),
		FailureStage:   primaryAttempt.Failure.Stage,
		FailureMessage: primaryAttempt.Failure.Message,
		DamageKinds:    damageKinds(detected.Damage),
	})
	if err != nil {
		run.Selection.Rationale = append(run.Selection.Rationale, "compatibility recommendation failed: "+err.Error())
		run.Status = model.RunFailed
		run.CompletedAt = time.Now().UTC()
		return run
	}
	run.Selection.MockSource = combineSources(run.Selection.MockSource, recommendation.Source)
	run.Selection.Rationale = append(run.Selection.Rationale, recommendation.Rationale)
	if recommendation.Path != "compatibility" {
		run.Selection.Rationale = append(run.Selection.Rationale, "local mock did not authorize a compatibility path")
		run.Status = model.RunFailed
		run.CompletedAt = time.Now().UTC()
		return run
	}
	compat, valid := s.Registry.Compatibility(detected.Format, recommendation.Parser)
	if !valid {
		run.Selection.Rationale = append(run.Selection.Rationale,
			fmt.Sprintf("compatibility recommendation %s@%s was rejected because it does not match the %s compatibility slot",
				recommendation.Parser.ID, recommendation.Parser.Version, detected.Format),
		)
		run.Status = model.RunFailed
		run.CompletedAt = time.Now().UTC()
		return run
	}
	run.Selection.Compatibility = compat.Ref()
	run.Selection.Rationale = append(run.Selection.Rationale,
		fmt.Sprintf("compatibility parser %s@%s accepted as the only fallback", compat.Ref().ID, compat.Ref().Version),
	)
	compatAttempt := s.runParser(ctx, compat, parser.Input{FileName: fileName, Data: data, Detection: detected})
	run.Compatibility = &compatAttempt
	run.Differences, run.DiffSummary = textdiff.Compare(primaryAttempt.Output, compatAttempt.Output)
	if compatAttempt.Failure == nil {
		run.Status = model.RunCompatibilitySuccess
	} else {
		run.Status = model.RunFailed
		run.Selection.Rationale = append(run.Selection.Rationale,
			fmt.Sprintf("compatibility parser failed at %s: %s", compatAttempt.Failure.Code, compatAttempt.Failure.Message),
		)
	}
	run.CompletedAt = time.Now().UTC()
	return run
}

func (s *Service) runParser(ctx context.Context, target parser.Parser, input parser.Input) model.Attempt {
	attempt := model.Attempt{
		Parser:    target.Ref(),
		Status:    "running",
		StartedAt: time.Now().UTC(),
	}
	timeout := s.ParseTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	parseCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	result := safeParse(parseCtx, target, input)
	attempt.Output = result.Output
	attempt.Failure = result.Failure
	if attempt.Failure == nil && parseCtx.Err() != nil {
		code := "parse_canceled"
		message := parseCtx.Err().Error()
		if errors.Is(parseCtx.Err(), context.DeadlineExceeded) {
			code = "parse_timeout"
			message = fmt.Sprintf("parser exceeded %s timeout", timeout)
		}
		attempt.Failure = &model.Failure{
			Parser:  target.Ref(),
			Stage:   "parse",
			Code:    code,
			Message: message,
			At:      time.Now().UTC(),
		}
	}
	if attempt.Failure != nil {
		attempt.Status = "failed"
	} else {
		attempt.Status = "success"
	}
	attempt.CompletedAt = time.Now().UTC()
	return attempt
}

func safeParse(ctx context.Context, target parser.Parser, input parser.Input) (result parser.Result) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = parser.Result{
				Failure: &model.Failure{
					Parser:  target.Ref(),
					Stage:   "panic",
					Code:    "parser_panic",
					Message: fmt.Sprintf("%v", recovered),
					At:      time.Now().UTC(),
				},
			}
		}
	}()
	return target.Parse(ctx, input)
}

func attemptWithoutParser(code, message string, at time.Time) model.Attempt {
	return model.Attempt{
		Status:    "failed",
		StartedAt: at,
		Failure: &model.Failure{
			Stage:   "selection",
			Code:    code,
			Message: message,
			At:      time.Now().UTC(),
		},
		CompletedAt: time.Now().UTC(),
	}
}

func encryptionRationale(finding model.EncryptionFinding) string {
	if !finding.Encrypted {
		return "encryption scan found no protected container"
	}
	return fmt.Sprintf("encryption scan found %s at byte %d", finding.Method, finding.Offset)
}

func damageRationale(damage []model.DamageRange) string {
	if len(damage) == 0 {
		return "damage scan found no structural or text corruption"
	}
	first := damage[0]
	location := fmt.Sprintf("byte %d-%d", first.StartByte, first.EndByte)
	if first.Entry != "" {
		location = first.Entry + " offset " + fmt.Sprintf("%d", first.EntryOffset)
	}
	return fmt.Sprintf("damage scan found %d range(s); first %s at %s", len(damage), first.Kind, location)
}

func damageKinds(damage []model.DamageRange) []string {
	seen := map[string]bool{}
	kinds := make([]string, 0, len(damage))
	for _, item := range damage {
		if !seen[item.Kind] {
			seen[item.Kind] = true
			kinds = append(kinds, item.Kind)
		}
	}
	return kinds
}

func combineSources(left, right string) string {
	switch {
	case left == "":
		return right
	case right == "" || left == right:
		return left
	default:
		return left + "," + right
	}
}

type Review struct {
	Document      model.Document        `json:"document"`
	CurrentRun    *model.Run            `json:"currentRun"`
	Runs          []*model.Run          `json:"runs"`
	Detection     model.Detection       `json:"detection"`
	Selection     model.ParserSelection `json:"selection"`
	Primary       model.Attempt         `json:"primary"`
	Compatibility *model.Attempt        `json:"compatibility,omitempty"`
	Differences   []model.Difference    `json:"differences"`
	DiffSummary   model.DiffSummary     `json:"diffSummary"`
	Rollbacks     []model.Rollback      `json:"rollbacks"`
}

func (s *Service) Review(docID string) (*Review, error) {
	view, err := s.Store.GetView(docID)
	if err != nil {
		return nil, err
	}
	if view.CurrentRun == nil {
		return nil, ErrRunNotFound
	}
	current := view.CurrentRun
	return &Review{
		Document:      view.Document,
		CurrentRun:    current,
		Runs:          view.Runs,
		Detection:     view.Document.Detection,
		Selection:     current.Selection,
		Primary:       current.Primary,
		Compatibility: current.Compatibility,
		Differences:   current.Differences,
		DiffSummary:   current.DiffSummary,
		Rollbacks:     view.Rollbacks,
	}, nil
}
