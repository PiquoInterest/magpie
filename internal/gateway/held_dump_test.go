package gateway

import (
	"testing"
	"time"
)

// A burst of held requests gives up in the same second, and each dump of
// every goroutine stops the world: one dump serves every give-up within
// heldDumpFor, a goroutine started after it has one taken anew, and once
// the window is over the next give-up dumps again.
func TestHeldGiveUpsShareOneDump(t *testing.T) {
	now := time.Date(2026, 12, 15, 21, 0, 0, 0, time.UTC)
	was := heldDumpClock
	heldDumpClock = func() time.Time { return now }
	t.Cleanup(func() {
		heldDumpMu.Lock()
		heldDumpClock, heldDump, heldDumpAt = was, "", time.Time{}
		heldDumpMu.Unlock()
	})
	parked := func() (uint64, func()) {
		id, stop := make(chan uint64), make(chan struct{})
		go func() { id <- goroutineID(); <-stop }()
		return <-id, func() { close(stop) }
	}
	dumps := func() int {
		heldDumpMu.Lock()
		defer heldDumpMu.Unlock()
		return heldDumps
	}
	a, stopA := parked()
	defer stopA()
	start := dumps()
	if heldOwn(a).stack == "" {
		t.Fatal("a held goroutine wasn't found")
	}
	now = now.Add(time.Second)
	for range 50 {
		if heldOwn(a).stack == "" {
			t.Fatal("a held goroutine wasn't found in the kept dump")
		}
	}
	if n := dumps() - start; n != 1 {
		t.Fatalf("51 give-ups in %v took %d dumps, want 1", heldDumpFor, n)
	}
	b, stopB := parked()
	defer stopB()
	if heldOwn(b).stack == "" {
		t.Fatal("a goroutine the kept dump doesn't hold wasn't found")
	}
	if n := dumps() - start; n != 2 {
		t.Fatalf("a goroutine not in the kept dump: %d dumps, want 2", n)
	}
	now = now.Add(heldDumpFor + time.Second)
	heldOwn(a)
	if n := dumps() - start; n != 3 {
		t.Fatalf("a dump kept past heldDumpFor: %d dumps, want 3", n)
	}
}
