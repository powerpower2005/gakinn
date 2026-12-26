//go:build linux || darwin

package fsutil

import (
	"golang.org/x/sys/unix"
	"os"
)

func lock(f *os.File, write, try bool) error {
	op := unix.LOCK_SH
	if write {
		op = unix.LOCK_EX
	}
	if try {
		op |= unix.LOCK_NB
	}
	for {
		err := unix.Flock(int(f.Fd()), op)
		if err != unix.EINTR {
			return err
		}
	}
}
func busy(e error) bool { return e == unix.EWOULDBLOCK }
