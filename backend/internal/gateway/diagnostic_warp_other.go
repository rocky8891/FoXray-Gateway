//go:build !linux

package gateway

func observeWarpDiagnostic(string, int) (func(string) bool, func()) {
	return func(string) bool { return false }, func() {}
}
