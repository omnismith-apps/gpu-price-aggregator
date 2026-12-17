// Package poll runs one poll cycle of one source: it plans the writes from
// the fetched offers and the in-memory state, and writes them to Omnismith.
package poll

import (
	"sort"
	"sync"
	"time"
)

// Record is what the state knows about one compute_offer record: the
// dimensions last written and the entity id from the write response.
type Record struct {
	EntityID        string
	Dims            Dims
	LastSeenWritten time.Time
}

// State holds the last written dimensions per offer key. It is in memory
// only. It is safe for concurrent use by the pollers of several sources.
type State struct {
	mu      sync.Mutex
	records map[string]Record
}

// NewState returns an empty state.
func NewState() *State {
	return &State{records: map[string]Record{}}
}

// Get returns the record of key.
func (s *State) Get(key string) (Record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.records[key]
	return r, ok
}

// Put stores the record of key.
func (s *State) Put(key string, r Record) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[key] = r
}

// KeysOf returns the keys of the records of one provider, sorted.
func (s *State) KeysOf(provider string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for k, r := range s.records {
		if r.Dims.Provider == provider {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}
