package web

import (
	"sync"
	"sync/atomic"
	"testing"
)

// requests sent together cannot all slip in under the limit
func TestLimiterHoldsUnderConcurrency(t *testing.T) {
	var l loginLimiter
	var let atomic.Int32
	var wg sync.WaitGroup
	for range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if l.Try("Alice ") {
				let.Add(1)
			}
		}()
	}
	wg.Wait()
	if let.Load() != maxLoginFails {
		t.Fatalf("%d attempts went ahead", let.Load())
	}
	l.Succeed("alice")
	if !l.Try("alice") {
		t.Fatal("still locked after a right answer")
	}
}

func TestPendingIsBoundedAndUsedOnce(t *testing.T) {
	var p pending[int]
	var last string
	for i := range pendingMax + 100 {
		last = p.put(i)
	}
	if len(p.items) > pendingMax {
		t.Fatalf("%d items", len(p.items))
	}
	if v, ok := p.take(last); !ok || v != pendingMax+99 {
		t.Fatalf("the newest is gone: %d %v", v, ok)
	}
	if _, ok := p.take(last); ok {
		t.Fatal("used twice")
	}
}
