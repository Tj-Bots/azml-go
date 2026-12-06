package ext

import (
	"testing"

	"azml-go/types"
)

func TestQueuePosition(t *testing.T) {
	queueLock.Lock()
	oldO, oldM := queuedDLOrder, queuedDL
	queuedDLOrder = []string{"a", "gone", "b", "c"}
	queuedDL = map[string]chan struct{}{"a": nil, "b": nil, "c": nil}
	queueLock.Unlock()
	defer func() { queueLock.Lock(); queuedDLOrder, queuedDL = oldO, oldM; queueLock.Unlock() }()
	if p, n := QueuePosition("c", types.StatusQueuedDL); p != 3 || n != 3 {
		t.Fatalf("c: %d of %d", p, n)
	}
	if p, _ := QueuePosition("b", types.StatusDownloading); p != 0 {
		t.Fatal("not waiting")
	}
}
