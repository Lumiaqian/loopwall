package share

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func TestPAKEUnsupportedDoesNotFallBack(t *testing.T) {
	st := open(t)
	var calls atomic.Int32
	addr := startTLS(t, st, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/pair/pake/start" {
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
		http.NotFound(w, r)
	}))
	c := NewClient(open(t), "test")
	err := c.Pair(context.Background(), Peer{Device: st.Device(), Addr: addr}, "000007")
	if !errors.Is(err, ErrPAKEUnsupported) || calls.Load() != 1 {
		t.Fatalf("calls %d, err %v", calls.Load(), err)
	}
}

func TestPAKEGuessesShareBudgetAndSessionsAreSingleUse(t *testing.T) {
	s := NewServer(t.TempDir(), open(t))
	code := s.Code()
	s.pending = map[string]pakePending{}
	ctx := pairingContext("nonceC", "nonceS", "server", "fpS", "client", "fpC")
	x, err := ctx.exchange(code)
	if err != nil {
		t.Fatal(err)
	}
	// Construct bounded local fixtures; no external endpoint is contacted.
	ids := make([]string, 8)
	for i := range ids {
		ids[i] = randomHex(32)
		s.pending[ids[i]] = pakePending{"client", "name", "fpC", time.Now().Add(time.Minute), ctx, x}
	}
	done := make(chan int, len(ids))
	for _, id := range ids {
		go func() {
			s.mu.Lock()
			_, status := s.finishLocked(pakeFinishRequest{Device: "client", Session: id, Public: x.public}, "fpC")
			s.mu.Unlock()
			done <- status
		}()
	}
	for range ids {
		if status := <-done; status != 403 {
			t.Fatal(status)
		}
	}
	if s.failures != 5 || s.Code() != "" || len(s.pending) != 0 {
		t.Fatalf("failures %d, pending %d", s.failures, len(s.pending))
	}
	s.NewCode()
	if _, status := s.finishLocked(pakeFinishRequest{Device: "client", Session: ids[0]}, "fpC"); status != 403 || s.failures != 0 {
		t.Fatal("old session reused")
	}
}

func TestPAKEStoreKeepsVerifiedIdentity(t *testing.T) {
	st := open(t)
	if err := st.commitPair("peer", "original", "fp", "in", "out"); err != nil {
		t.Fatal(err)
	}
	err := st.commitPair("peer", "replacement", "changed", "in2", "out2")
	if !errors.Is(err, ErrChangedCertificate) {
		t.Fatal(err)
	}
	reopened, err := OpenStore(st.dir)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := reopened.Paired("peer")
	g, _ := reopened.granted("peer")
	if !p.Verified || p.Fingerprint != "fp" || p.Token != "out" || g.ClientFingerprint != "fp" || g.TokenHash != hashHex("in") {
		t.Fatal("old records changed")
	}
}
