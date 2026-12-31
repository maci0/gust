package compiler

import (
	"io/fs"
	"os"
	"syscall"
	"time"
)

func SameFile(before, now fs.FileInfo) bool {
	return os.SameFile(before, now) && before.Size() == now.Size() && before.Mode() == now.Mode() &&
		before.ModTime().Equal(now.ModTime()) && before.Sys().(*syscall.Stat_t).Ctimespec == now.Sys().(*syscall.Stat_t).Ctimespec
}

func ChangeTime(info fs.FileInfo) time.Time {
	st := info.Sys().(*syscall.Stat_t).Ctimespec
	return time.Unix(st.Sec, int64(st.Nsec))
}
