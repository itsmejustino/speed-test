//go:build !windows && !linux

package main

import "time"

func cpuTimes() (busy, total time.Duration, ok bool) { return 0, 0, false }
