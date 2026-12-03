// Package engine orchestrates the dependency DAG of sub-questions:
// topological scheduling, de-duplicated retrieval, gap short-circuiting,
// affected-branch reruns, paged evidence read-back and per-node undo.
package engine

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lsafjasf/20261204/retrieval/internal/mock"
	"github.com/lsafjasf/20261204/retrieval/internal/model"
	"github.com/lsafjasf/20261204/retrieval/internal/store"
)

// ErrConflict signals a duplicate call for work that is already resolved.
var ErrConflict = errors.New("duplicate sub-question: result already exists")

// ErrGap is returned when a hop cannot proceed because a prerequisite is
// missing evidence. The blocked node carries the human-readable reason.
var ErrGap = errors.New("prerequisite evidence missing")

// RecallClient abstracts the local mock so the engine stays transport-free.
type RecallClient interface {
	Recall(mock.RecallRequest) mock.RecallResponse
}

type Engine struct {
	store    *store.Store
	splitter *mock.Service
	recall   RecallClient
	now      func() time.Time
}

func New(archive *store.Store, splitter *mock.Service, recall RecallClient) *Engine {
	return &Engine{
		store:    archive,
		splitter: splitter,
		recall:   recall,
		now:      time.Now,
	}
}

// CreateRun splits a complex question into a DAG and archives it before any
// retrieval hop happens.
func (e *Engine) CreateRun(runID, question string) (*model.Run, error) {
	split := e.splitter.Split(question)
	now := e.now()

	run := &model.Run{
		ID:        runID,
		Question:  question,
		Subs:      make(map[string]*model.SubQuestion),
		Hops:      make([]model.Hop, 0),
		Results:   make(map[string]*model.Result),
		Undos:     make([]model.UndoRecord, 0),
		Gaps:      make([]string, 0),
		CreatedAt: now,
		UpdatedAt: now,
	}

	for index, spec := range split.Subs {
		id := subID(index)
		deps := append([]string(nil), spec.Dependencies...)
		sub := &model.SubQuestion{
			ID:           id,
			Text:         spec.Text,
			Dependencies: deps,
			Query:        buildQuery(question, spec.Text, deps),
			Fingerprint:  mock.Fingerprint(spec.Text, deps),
			Status:       model.StatusPending,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		run.Subs[id] = sub
	}

	if _, err := e.validate(run); err != nil {
		return nil, err
	}
	if err := e.store.Create(run); err != nil {
		return nil, err
	}
	return run, nil
}

// validate checks dependency existence and acyclicity, returning the
// topological order as a side effect.
func (e *Engine) validate(run *model.Run) ([]string, error) {
	indegree := make(map[string]int, len(run.Subs))
	for id, sub := range run.Subs {
		for _, dep := range sub.Dependencies {
			if _, ok := run.Subs[dep]; !ok {
				return nil, fmt.Errorf("sub %s depends on unknown node %s", id, dep)
			}
			indegree[id]++
		}
		if _, ok := indegree[id]; !ok {
			indegree[id] = 0
		}
	}

	queue := make([]string, 0)
	for id, degree := range indegree {
		if degree == 0 {
			queue = append(queue, id)
		}
	}
	slices.Sort(queue)

	order := make([]string, 0, len(run.Subs))
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		order = append(order, current)
		for id, sub := range run.Subs {
			if !slices.Contains(sub.Dependencies, current) {
				continue
			}
			indegree[id]--
			if indegree[id] == 0 {
				queue = append(queue, id)
				slices.Sort(queue)
			}
		}
	}

	if len(order) != len(run.Subs) {
		return nil, errors.New("dependency cycle detected in sub-question DAG")
	}
	return order, nil
}

func subID(index int) string {
	return fmt.Sprintf("S%d", index+1)
}

func buildQuery(question, text string, deps []string) string {
	if len(deps) == 0 {
		return text
	}
	return fmt.Sprintf("%s [基于 %s 的结论]", text, strings.Join(deps, ","))
}
