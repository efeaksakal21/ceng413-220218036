package main

import (
	"os"
	"strconv"
	"strings"
)

// cgroup files that hold the container memory limit (v2 first, then v1).
var cgroupMemoryFiles = []string{
	"/sys/fs/cgroup/memory.max",
	"/sys/fs/cgroup/memory/memory.limit_in_bytes",
}

// memoryLimitFromCgroup returns a Go soft memory limit of 90% of the container
// limit, so the GC works harder before the pod reaches its limit and is OOM-killed.
// It returns false when GOMEMLIMIT is set (the runtime already uses it) or when
// no finite limit is found (for example when running outside a container).
func memoryLimitFromCgroup(getenv func(string) string, files []string) (int64, bool) {
	if getenv("GOMEMLIMIT") != "" {
		return 0, false
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		s := strings.TrimSpace(string(b))
		if s == "max" {
			return 0, false
		}
		n, err := strconv.ParseInt(s, 10, 64)
		// cgroup v1 reports "no limit" as a huge number.
		if err != nil || n <= 0 || n >= 1<<50 {
			return 0, false
		}
		return n / 10 * 9, true
	}
	return 0, false
}
