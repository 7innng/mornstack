//go:build !unix && !windows

package planner

import "os"

func plainProjectEntry(os.FileInfo) bool           { return false }
func singleProjectLink(*os.File, os.FileInfo) bool { return false }

func localProjectVolume(string) bool { return false }
