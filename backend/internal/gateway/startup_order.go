package gateway

import (
	"os"
	"path/filepath"
	"strings"
)

// ensureTimeSyncDropIn makes certificate- and tunnel-dependent services wait
// for the installed time synchronisation barrier. Wants is intentional: a
// host without chrony-wait may still start the service, while a host with it
// avoids starting before the clock has been corrected.
func ensureTimeSyncDropIn(unit string) (bool, error) {
	if strings.TrimSpace(unit) == "" || strings.ContainsAny(unit, "/\\") {
		return false, os.ErrInvalid
	}
	path := filepath.Join("/etc/systemd/system", unit+".d", "10-foxray-time-sync.conf")
	const marker = "# FoXray: wait for the system clock before network handshakes.\n"
	directives := timeSyncDropInBody()
	raw, err := os.ReadFile(path)
	if err == nil {
		if strings.Contains(string(raw), "Wants=chrony-wait.service") && strings.Contains(string(raw), "After=chrony-wait.service") {
			return false, nil
		}
		updated := string(raw)
		if !strings.HasSuffix(updated, "\n") {
			updated += "\n"
		}
		updated += "\n" + marker + directives
		return true, atomicFile(path, []byte(updated), 0644)
	}
	if !os.IsNotExist(err) {
		return false, err
	}
	return true, atomicFile(path, []byte(marker+directives), 0644)
}

func timeSyncDropInBody() string {
	return "[Unit]\nWants=chrony-wait.service\nAfter=chrony-wait.service\n"
}
