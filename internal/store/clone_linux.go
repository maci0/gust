package store

import (
	"os"
	"syscall"
)

// clone shares src's data with the empty file dst, copying it only when one
// of them changes. Btrfs, XFS and some network file systems support this.
func clone(dst, src *os.File) error {
	const ficlone = 0x40049409
	to, err := dst.SyscallConn()
	if err != nil {
		return err
	}
	from, err := src.SyscallConn()
	if err != nil {
		return err
	}
	var errno syscall.Errno
	if err := to.Control(func(out uintptr) {
		err = from.Control(func(in uintptr) {
			_, _, errno = syscall.Syscall(syscall.SYS_IOCTL, out, ficlone, in)
		})
	}); err != nil {
		return err
	}
	if err != nil {
		return err
	}
	if errno != 0 {
		return errno
	}
	return nil
}
