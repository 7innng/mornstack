//go:build unix

package planner

import (
	"os"
	"syscall"
)

func plainProjectEntry(info os.FileInfo) bool {
	return info.IsDir() || info.Mode().IsRegular()
}

func singleProjectLink(_ *os.File, info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Nlink == 1
}

func localProjectVolume(string) bool { return true }
