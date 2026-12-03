package recovery

import (
	"errors"
	"fmt"
	"time"
)

// ErrStepNotFound 表示诊断中不存在该步骤。
var ErrStepNotFound = errors.New("recovery step not found in diagnosis")

// ConfirmAndExecute 在人工确认后执行恢复动作，并把确认与执行结果留档。
func (s *Service) ConfirmAndExecute(diagnosisID, stepID, operator string) (Confirmation, Execution, error) {
	d, ok := s.GetDiagnosis(diagnosisID)
	if !ok {
		return Confirmation{}, Execution{}, fmt.Errorf("diagnosis %q not found", diagnosisID)
	}
	var step *RecoveryStep
	for i := range d.Steps {
		if d.Steps[i].ID == stepID {
			step = &d.Steps[i]
			break
		}
	}
	if step == nil {
		return Confirmation{}, Execution{}, ErrStepNotFound
	}

	conf := Confirmation{
		ID:          NewID("conf"),
		DiagnosisID: diagnosisID,
		StepID:      stepID,
		Action:      step.Action,
		Operator:    operator,
		ConfirmedAt: time.Now(),
	}
	if err := s.store.AddConfirmation(conf); err != nil {
		return Confirmation{}, Execution{}, err
	}

	exec := MockExecute(d.Error, step.Action)
	exec.ID = NewID("exec")
	exec.ConfirmationID = conf.ID
	if err := s.store.AddExecution(exec); err != nil {
		return Confirmation{}, Execution{}, err
	}
	return conf, exec, nil
}

// RecordEffect 在步骤完成后记录实际效果，留档供后续诊断优先推荐验证过的方案。
func (s *Service) RecordEffect(executionID, effect, note string) (EffectRecord, error) {
	switch effect {
	case "resolved", "partial", "failed":
	default:
		return EffectRecord{}, fmt.Errorf("invalid effect %q", effect)
	}
	var exec *Execution
	var diag Diagnosis
	arc := s.store.Archive()
	for i := range arc.Executions {
		if arc.Executions[i].ID == executionID {
			exec = &arc.Executions[i]
			break
		}
	}
	if exec == nil {
		return EffectRecord{}, fmt.Errorf("execution %q not found", executionID)
	}
	for _, c := range arc.Confirmations {
		if c.ID == exec.ConfirmationID {
			if d, ok := s.GetDiagnosis(c.DiagnosisID); ok {
				diag = d
			}
			break
		}
	}
	rec := EffectRecord{
		ID:          NewID("eff"),
		ExecutionID: executionID,
		ErrorCode:   diag.Error.Code,
		Action:      exec.Action,
		Effect:      effect,
		Note:        note,
		RecordedAt:  time.Now(),
	}
	if err := s.store.AddEffect(rec); err != nil {
		return EffectRecord{}, err
	}
	return rec, nil
}
