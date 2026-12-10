//go:build !linux

package gateway

func observeDNSDiagnosticPackets(string) (func([]any) []any, func()) {
	return func([]any) []any { return nil }, func() {}
}
