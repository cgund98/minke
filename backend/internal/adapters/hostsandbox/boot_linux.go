package hostsandbox

import (
	"os"
	"strings"
)

// currentBoot names the time since the computer started. Unlike the time of the
// start, it does not change with the clock.
func currentBoot() (string, error) {
	id, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(id)), err
}
