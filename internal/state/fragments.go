package state

import (
	"fmt"
	"time"
)

// AddFragments appends over-limit fragments for one request. Fragments are
// deduplicated by request ID plus fragment ID, and the document keeps a bounded
// history so long-running services cannot grow it without limit.
func (s *Store) AddFragments(requestID, model string, fragments []Fragment) (int, error) {
	if requestID == "" {
		return 0, fmt.Errorf("state: request id is required")
	}
	if model == "" {
		return 0, fmt.Errorf("state: model is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	seen := make(map[string]bool, len(s.overlimit.Fragments)+len(fragments))
	for _, fragment := range s.overlimit.Fragments {
		seen[fragment.RequestID+"\x00"+fragment.ID] = true
	}

	now := s.touch()
	added := 0
	for _, fragment := range fragments {
		if fragment.ID == "" || fragment.Path == "" || fragment.SHA256 == "" {
			return added, fmt.Errorf("state: fragment is missing id, path, or sha256")
		}
		key := requestID + "\x00" + fragment.ID
		if seen[key] {
			continue
		}
		fragment.RequestID = requestID
		fragment.Model = model
		if fragment.Preview == "" {
			fragment.Preview = fragment.Text
		}
		if fragment.CreatedAt.IsZero() {
			fragment.CreatedAt = now
		}
		s.overlimit.Fragments = append(s.overlimit.Fragments, fragment)
		seen[key] = true
		added++
	}
	if added == 0 {
		return 0, nil
	}
	if len(s.overlimit.Fragments) > s.maxFragments {
		s.overlimit.Fragments = s.overlimit.Fragments[len(s.overlimit.Fragments)-s.maxFragments:]
	}
	s.overlimit.UpdatedAt = now
	if err := writeJSON(s.overlimitPath(), s.overlimit); err != nil {
		return added, err
	}
	return added, nil
}

// Fragments returns a copy of the persisted fragment history.
func (s *Store) Fragments() []Fragment {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Fragment, len(s.overlimit.Fragments))
	copy(out, s.overlimit.Fragments)
	return out
}

// FragmentsForRequest returns fragments recorded for one budget request.
func (s *Store) FragmentsForRequest(requestID string) []Fragment {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Fragment, 0)
	for _, fragment := range s.overlimit.Fragments {
		if fragment.RequestID == requestID {
			out = append(out, fragment)
		}
	}
	return out
}

// FragmentHistory returns the document timestamp and a copy of all fragments.
func (s *Store) FragmentHistory() (time.Time, []Fragment) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Fragment, len(s.overlimit.Fragments))
	copy(out, s.overlimit.Fragments)
	return s.overlimit.UpdatedAt, out
}
