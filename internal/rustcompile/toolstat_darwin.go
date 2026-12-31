package rustcompile

import (
	"io/fs"
	"os"
	"syscall"
)

func sameToolFile(before, now fs.FileInfo) bool {
	return os.SameFile(before, now) && before.Size() == now.Size() && before.Mode() == now.Mode() &&
		before.ModTime().Equal(now.ModTime()) && before.Sys().(*syscall.Stat_t).Ctimespec == now.Sys().(*syscall.Stat_t).Ctimespec
}
