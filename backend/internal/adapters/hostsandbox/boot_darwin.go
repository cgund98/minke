package hostsandbox

import "syscall"

// currentBoot names the time since the computer started. Unlike the time of the
// start, it does not change with the clock.
func currentBoot() (string, error) { return syscall.Sysctl("kern.bootsessionuuid") }
