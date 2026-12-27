package appkit

import (
	"sync"
	"testing"
	"time"
)

func TestWorkQueueRunsInOrderAndEmpties(t *testing.T) {
	var q workQueue
	const n = 300
	var mu sync.Mutex
	var order []int
	for i := 0; i < n; i++ {
		i := i
		if !q.do(func() {
			mu.Lock()
			order = append(order, i)
			mu.Unlock()
		}) {
			t.Fatalf("workQueue rejected task %d under cap", i)
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		q.mu.Lock()
		empty := len(q.tasks) == 0 && !q.worker
		q.mu.Unlock()
		if empty {
			break
		}
		time.Sleep(time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(order) != n {
		t.Fatalf("ran %d tasks, want %d", len(order), n)
	}
	for i, v := range order {
		if v != i {
			t.Fatalf("task order[%d] = %d, want %d", i, v, i)
		}
	}
}
