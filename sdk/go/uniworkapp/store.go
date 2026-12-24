package uniworkapp

import (
	"context"
	"sync"
	"time"
)

// ClaimState is what a Store knows about an invocation.
type ClaimState string

const (
	// ClaimNew: never seen, or released. The caller owns the invocation now and
	// must run the action.
	ClaimNew ClaimState = "new"
	// ClaimRunning: claimed before and not finished. It is running, or it broke
	// half way.
	ClaimRunning ClaimState = "running"
	// ClaimDone: finished, with the reply in Claim.Reply.
	ClaimDone ClaimState = "done"
)

// Claim is the answer of Store.Claim.
type Claim struct {
	State ClaimState
	// Reply is what Finish stored. Set only with ClaimDone.
	Reply []byte
}

// Store remembers which writes already ran, and their replies. key is an opaque
// string, unique for one write of one organization. It comes again when UniWork
// repeats a call and when a person sends the same write again, and that repeat
// must get the first reply. Keep every key for at least 24 hours.
type Store interface {
	// Claim must be atomic: of any number of concurrent claims of one key,
	// exactly one is answered ClaimNew.
	Claim(ctx context.Context, key string) (Claim, error)
	// Finish stores the reply of a claimed key.
	Finish(ctx context.Context, key string, reply []byte) error
	// Release forgets a claimed key, so that the next claim is ClaimNew again.
	Release(ctx context.Context, key string) error
}

const lifetime = 24 * time.Hour

// MemoryStore is a Store for development and for a server that is one process.
// It is not shared between processes and it is lost on a restart. In production
// use a table with a unique key in your own database.
//
// It has no size limit: dropping an entry before its 24 hours are over would let
// a repeated call write a second time.
//
// Create it with NewMemoryStore.
type MemoryStore struct {
	mu      sync.Mutex
	entries map[string]*memoryEntry
	order   []*memoryEntry // by claim time; a released entry stays until it is swept
	now     func() time.Time
}

type memoryEntry struct {
	key       string
	claimedAt time.Time
	done      bool
	reply     []byte
}

// NewMemoryStore returns an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{entries: map[string]*memoryEntry{}, now: time.Now}
}

// Claim implements Store.
func (s *MemoryStore) Claim(_ context.Context, key string) (Claim, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for len(s.order) > 0 && now.Sub(s.order[0].claimedAt) >= lifetime {
		// A released key may have been claimed again since.
		if old := s.order[0]; s.entries[old.key] == old {
			delete(s.entries, old.key)
		}
		s.order[0] = nil
		s.order = s.order[1:]
	}
	entry, ok := s.entries[key]
	switch {
	case !ok:
		entry = &memoryEntry{key: key, claimedAt: now}
		s.entries[key] = entry
		s.order = append(s.order, entry)
		return Claim{State: ClaimNew}, nil
	case !entry.done:
		return Claim{State: ClaimRunning}, nil
	default:
		return Claim{State: ClaimDone, Reply: entry.reply}, nil
	}
}

// Finish implements Store.
func (s *MemoryStore) Finish(_ context.Context, key string, reply []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry, ok := s.entries[key]; ok {
		entry.done, entry.reply = true, reply
	}
	return nil
}

// Release implements Store.
func (s *MemoryStore) Release(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.entries, key)
	return nil
}
