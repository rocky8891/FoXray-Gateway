package gateway

import (
	"os"
	"path/filepath"
)

// Never hold this lock while waiting for a DNS response. Rollback is a
// separate process and must share the file lock with resolver set updates.
func (a *App) lockWarpPolicy() (func(), error) {
	a.warpPolicyMu.Lock()
	unlock, err := lockWarpPolicyFile(a.base)
	if err != nil {
		a.warpPolicyMu.Unlock()
		return nil, err
	}
	return func() { unlock(); a.warpPolicyMu.Unlock() }, nil
}
func lockWarpPolicyFile(base string) (func(), error) {
	dir := filepath.Join(base, "private")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return lockPlan(filepath.Join(dir, "warp-policy.lock"))
}
