package uploadlock

import (
	"sync"
	"testing"
	"time"
)

func TestLockSerializes(t *testing.T) {
	l := New()
	k := Key{Name: "a", Version: "1.0.0"}

	var mu sync.Mutex
	var seq []int
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			unlock := l.Lock(k)
			defer unlock()
			mu.Lock()
			seq = append(seq, id)
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	if len(seq) != 10 {
		t.Fatalf("expected 10 acquisitions, got %d", len(seq))
	}
}

func TestLockDifferentKeysParallel(t *testing.T) {
	l := New()
	k1 := Key{Name: "a", Version: "1.0.0"}
	k2 := Key{Name: "b", Version: "1.0.0"}

	// Holding lock on k1 should not block k2.
	unlock1 := l.Lock(k1)
	acquired := make(chan struct{})
	go func() {
		unlock2 := l.Lock(k2)
		unlock2()
		close(acquired)
	}()
	select {
	case <-acquired:
	case <-time.After(time.Second):
		t.Fatalf("lock on k2 should not be blocked by k1")
	}
	unlock1()
}

func TestLockCleanup(t *testing.T) {
	l := New()
	k := Key{Name: "a", Version: "1.0.0"}
	unlock := l.Lock(k)
	unlock()
	l.mu.Lock()
	if len(l.locks) != 0 {
		t.Fatalf("lock should be removed after release, have %d", len(l.locks))
	}
	l.mu.Unlock()
}
