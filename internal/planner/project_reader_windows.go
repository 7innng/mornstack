//go:build windows

package planner

import (
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

func plainProjectEntry(info os.FileInfo) bool {
	attrs, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && attrs.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0
}

func singleProjectLink(file *os.File, _ os.FileInfo) bool {
	var info windows.ByHandleFileInformation
	err := windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &info)
	return err == nil && info.NumberOfLinks == 1
}

func localProjectVolume(volume string) bool {
	path, err := windows.UTF16PtrFromString(volume)
	if err != nil {
		return false
	}
	switch windows.GetDriveType(path) {
	case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE, windows.DRIVE_RAMDISK:
		return true
	default:
		return false
	}
}
