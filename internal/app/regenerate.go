package app

import (
	"fmt"
	"time"

	"impacttrace/internal/model"
)

func (s *Service) RegenerateAnswer(id string) (model.Answer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var source *model.Answer
	for i := range s.state.Answers {
		if s.state.Answers[i].ID == id {
			source = &s.state.Answers[i]
			break
		}
	}
	if source == nil {
		return model.Answer{}, fmt.Errorf("%w: answer %s", ErrNotFound, id)
	}

	now := time.Now().UTC()
	draft := model.Answer{
		ID:              newID("answer"),
		Question:        source.Question,
		Conclusion:      "已创建重生成草稿，请基于最新来源审核后发布。",
		Status:          model.AnswerDraft,
		Published:       false,
		RegeneratedFrom: source.ID,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	draft.RegeneratePath = answerPath(draft.ID)
	draft.Claims = []model.Claim{{
		ID:     newID("claim"),
		Text:   "重生成草稿等待人工审核",
		Status: model.ClaimValid,
	}}
	s.state.Answers = append(s.state.Answers, draft)
	if err := s.persistAnswers(); err != nil {
		s.state.Answers = s.state.Answers[:len(s.state.Answers)-1]
		return model.Answer{}, err
	}
	return draft, nil
}
