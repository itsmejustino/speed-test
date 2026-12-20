package main

import "time"

// cpuMeter reads how busy the whole computer's processor has been between
// readings. A speed test that saturates the computer measures the computer:
// on a 4-core GitHub runner, receiving 11 Gbps over 24 connections kept the
// processor 80-100% busy, and pings from a separate program went from 9.5 to
// 32 ms, while 7 Gbps of upload at 25% busy added nothing. So the engine stops
// adding connections when the processor is busy, and says so when a phase ran
// it near full.
type cpuMeter struct {
	busy, total time.Duration
	ok          bool
}

func newCPUMeter() *cpuMeter {
	m := &cpuMeter{}
	m.busy, m.total, m.ok = cpuTimes()
	return m
}

// read returns the share of time the processor was busy since the last read,
// 0 to 1, or -1 when this system can't tell.
func (m *cpuMeter) read() float64 {
	b, t, ok := cpuTimes()
	if !ok || !m.ok {
		m.busy, m.total, m.ok = b, t, ok
		return -1
	}
	db, dt := b-m.busy, t-m.total
	m.busy, m.total = b, t
	if dt <= 0 {
		return -1
	}
	return min(1, max(0, float64(db)/float64(dt)))
}
