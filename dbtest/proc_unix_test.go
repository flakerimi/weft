//go:build unix

package dbtest

import (
	"errors"
	"syscall"
)

// processDefinitelyDead reports whether pid is definitely no longer a live
// process on this host. When ownership or liveness is uncertain (such as
// EPERM), it returns false so cleanup never touches the container.
func processDefinitelyDead(pid int) bool {
	if pid <= 0 {
		return false
	}
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}
