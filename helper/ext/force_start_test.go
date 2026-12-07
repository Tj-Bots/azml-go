package ext

import "testing"

func TestForceStart(t *testing.T) {
	ch := make(chan struct{})
	queueLock.Lock()
	queuedDL["fs1"] = ch
	queuedDLOrder = append(queuedDLOrder, "fs1")
	queueLock.Unlock()
	if !ForceStart("fs1") {
		t.Fatal("not started")
	}
	select {
	case <-ch:
	default:
		t.Fatal("not woken")
	}
	if ForceStart("fs1") || ForceStart("nope") {
		t.Fatal("started a task that does not wait")
	}
	ReleaseDownload("fs1")
}
