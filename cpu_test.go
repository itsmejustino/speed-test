package main

import (
	"runtime"
	"testing"
	"time"
)

func TestCPUMeter(t *testing.T) {
	m := newCPUMeter()
	if _, _, ok := cpuTimes(); !ok {
		if runtime.GOOS == "windows" || runtime.GOOS == "linux" {
			t.Fatal("cpuTimes should work on " + runtime.GOOS)
		}
		if m.read() != -1 {
			t.Fatal("want -1 where the system can't tell")
		}
		return
	}
	// Keep one core busy for a moment: the reading must be a share, above zero.
	end := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(end) {
	}
	v := m.read()
	if v <= 0 || v > 1 {
		t.Fatalf("busy share = %v, want (0, 1]", v)
	}
	t.Logf("busy %.0f%% on %d CPUs", v*100, runtime.NumCPU())
}
