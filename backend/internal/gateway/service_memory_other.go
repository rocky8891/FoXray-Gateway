//go:build !linux

package gateway

import "context"

func collectSystemdServiceMemory(ctx context.Context, services []string) []serviceMemorySample {
	return nil
}
