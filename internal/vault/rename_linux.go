package vault

import (
	"errors"

	"golang.org/x/sys/unix"
)

// moveNoReplace renames src to dst without ever replacing dst, atomically
// where the kernel and filesystem support RENAME_NOREPLACE.
func moveNoReplace(src, dst string) error {
	err := unix.Renameat2(unix.AT_FDCWD, src, unix.AT_FDCWD, dst, unix.RENAME_NOREPLACE)
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOTSUP) {
		return linkMove(src, dst)
	}
	return err
}
