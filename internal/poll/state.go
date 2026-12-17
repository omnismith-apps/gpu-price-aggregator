// Package poll runs one poll cycle of one source: it plans the writes from
// the fetched offers and the in-memory state, and writes them to Omnismith.
package poll

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/catalog"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/omni"
)

// Record is what the state knows about one compute_offer record: the
// dimensions last written and the entity id from the write response.
type Record struct {
	EntityID        string
	Dims            Dims
	LastSeenWritten time.Time
	// Seeded is true when the record came from the project at start and
	// this process did not write it yet. Its Dims hold only Provider and
	// Listed, so the next write of the key sends all values.
	Seeded bool
	// Links maps each slug of RequiredLinks to the stored id: the provider
	// and gpu_model entity ids and the billing_type list item id.
	Links map[string]string
}

// RequiredLinks are the compute_offer attributes that the project rule
// "Required offer links" requires. The platform can check the rule against
// a stored record that lags the writes by many minutes. So every
// compute_offer write sends these values, also when they did not change.
var RequiredLinks = []string{"provider", "gpu_model", "billing_type"}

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

// Lister reads the records whose boolean attribute is true.
// *omni.Client satisfies it.
type Lister interface {
	RecordsWhereTrue(ctx context.Context, templateSlug, boolSlug string, links ...string) ([]omni.KeyedEntity, error)
}

var _ Lister = (*omni.Client)(nil)

// Seed puts each listed compute_offer record of the project into st, so that
// the first complete poll of a provider delists the records that the
// provider stopped listing while the process did not run. The provider is
// the part of the key before the first colon. It returns the number of
// records put into st.
func Seed(ctx context.Context, l Lister, st *State) (int, error) {
	recs, err := l.RecordsWhereTrue(ctx, catalog.TemplateOffer, "is_listed", RequiredLinks...)
	if err != nil {
		return 0, fmt.Errorf("read the listed offers: %w", err)
	}
	for _, e := range recs {
		provider, _, _ := strings.Cut(e.Key, ":")
		st.Put(e.Key, Record{EntityID: e.ID, Dims: Dims{Provider: provider, Listed: true}, Seeded: true, Links: e.Links})
	}
	return len(recs), nil
}
