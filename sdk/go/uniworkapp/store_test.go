package uniworkapp

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func claim(t *testing.T, s *MemoryStore, key string, want ClaimState) Claim {
	t.Helper()
	c, err := s.Claim(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	if c.State != want {
		t.Fatalf("claim of %q is %q, want %q", key, c.State, want)
	}
	return c
}

func TestMemoryStoreGivesAnIDToOneCaller(t *testing.T) {
	s := NewMemoryStore()
	var won atomic.Int32
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if c, _ := s.Claim(context.Background(), "a"); c.State == ClaimNew {
				won.Add(1)
			}
		}()
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("%d callers own the id", won.Load())
	}
	claim(t, s, "a", ClaimRunning)
	_ = s.Finish(context.Background(), "a", []byte("reply"))
	if c := claim(t, s, "a", ClaimDone); string(c.Reply) != "reply" {
		t.Fatalf("reply %q", c.Reply)
	}
	_ = s.Release(context.Background(), "a")
	claim(t, s, "a", ClaimNew)
}

func TestMemoryStoreKeepsAnIDFor24Hours(t *testing.T) {
	s := NewMemoryStore()
	now := time.Unix(1700000000, 0)
	s.now = func() time.Time { return now }
	claim(t, s, "finished", ClaimNew)
	_ = s.Finish(context.Background(), "finished", []byte("reply"))
	claim(t, s, "running", ClaimNew)
	claim(t, s, "released", ClaimNew)
	_ = s.Release(context.Background(), "released")

	now = now.Add(24*time.Hour - time.Second)
	claim(t, s, "finished", ClaimDone)
	claim(t, s, "running", ClaimRunning)
	claim(t, s, "released", ClaimNew)

	now = now.Add(time.Second)
	claim(t, s, "finished", ClaimNew)
	claim(t, s, "running", ClaimNew)
	// Its 24 hours count from the second claim.
	claim(t, s, "released", ClaimRunning)

	now = now.Add(48 * time.Hour)
	claim(t, s, "last", ClaimNew)
	if len(s.entries) != 1 || len(s.order) != 1 {
		t.Fatalf("%d entries and %d places are left of the old ids", len(s.entries), len(s.order))
	}
}
