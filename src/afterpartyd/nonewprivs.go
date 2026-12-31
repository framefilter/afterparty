package main

import "syscall"

// Whatever this program starts, players above all, can never gain rights through one of the stock software's setuid programs.
// Root itself loses nothing by it, so it holds for everything started from here on (also an update and what that starts).
func noNewPrivs() {
	const prSetNoNewPrivs = 38
	if _, _, e := syscall.AllThreadsSyscall(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0); e != 0 {
		logf("no_new_privs: %v", e)
	}
}
