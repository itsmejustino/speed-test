//go:build linux

package main

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// cpuTimes: processor time, all cores, since start-up: busy and total, from
// the first line of /proc/stat (user nice system idle iowait irq softirq steal).
func cpuTimes() (busy, total time.Duration, ok bool) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	line, _, _ := strings.Cut(string(b), "\n")
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return 0, 0, false
	}
	var idle, sum int64
	for i, v := range f[1:] {
		if i >= 8 { // guest time is already counted in user
			break
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return 0, 0, false
		}
		sum += n
		if i == 3 || i == 4 { // idle, iowait
			idle += n
		}
	}
	// Ticks; only the ratio matters.
	return time.Duration(sum - idle), time.Duration(sum), true
}
