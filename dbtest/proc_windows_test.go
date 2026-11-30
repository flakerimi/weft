//go:build windows

package dbtest

// processDefinitelyDead returns false on Windows when process liveness cannot
// be proven without elevated access, preserving the rule that uncertain
// ownership never triggers container cleanup (containers carry --timeout 1800
// as their backstop).
func processDefinitelyDead(_ int) bool {
	return false
}
