package impact

import "impacttrace/internal/model"

type Verdict struct {
	ClaimID string
	Status  string
	Reason  string
}

type Judge interface {
	Judge(question string, claims []model.Claim, affectedCitations map[string]bool) []Verdict
}

// LocalMock is a deterministic stand-in for an external conclusion analyzer.
// A claim is affected when at least one of its citation snapshots is affected.
type LocalMock struct{}

func NewLocalMock() LocalMock {
	return LocalMock{}
}

func (LocalMock) Judge(_ string, claims []model.Claim, affectedCitations map[string]bool) []Verdict {
	verdicts := make([]Verdict, 0, len(claims))
	for _, claim := range claims {
		status := model.ClaimValid
		reason := "本地 mock：引用快照未受影响"
		for _, citationID := range claim.CitationIDs {
			if affectedCitations[citationID] {
				status = model.ClaimSourceInvalid
				reason = "本地 mock：结论依赖的引用快照已失效"
				break
			}
		}
		verdicts = append(verdicts, Verdict{
			ClaimID: claim.ID,
			Status:  status,
			Reason:  reason,
		})
	}
	return verdicts
}
