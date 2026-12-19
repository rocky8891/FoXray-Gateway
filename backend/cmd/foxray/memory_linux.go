package main

import (
	"golang.org/x/sys/unix"
	"log"
	"os"
	"runtime/debug"
)

// Apply only to the manager; DNS, maintenance helpers and Xray keep their own budgets.
func tuneManagerMemory() {
	if err := unix.Prctl(unix.PR_SET_THP_DISABLE, 1, 0, 0, 0); err != nil {
		log.Printf("manager: transparent huge pages unchanged: %v", err)
	}
	if _, set := os.LookupEnv("GOMEMLIMIT"); !set {
		debug.SetMemoryLimit(192 << 20)
	}
}
