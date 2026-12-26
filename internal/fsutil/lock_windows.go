package fsutil

import (
	"golang.org/x/sys/windows"
	"os"
)

func lock(f *os.File, write, try bool) error {
	var flags uint32
	if write {
		flags = windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	if try {
		flags |= windows.LOCKFILE_FAIL_IMMEDIATELY
	}
	return windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, &windows.Overlapped{})
}
func busy(e error) bool { return e == windows.ERROR_LOCK_VIOLATION }
