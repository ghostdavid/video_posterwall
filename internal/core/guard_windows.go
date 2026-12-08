//go:build windows

package core

import (
	"os"

	"golang.org/x/sys/windows"
)

func renameNoReplace(source, destination string) error {
	from, err := windows.UTF16PtrFromString(source)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(destination)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, 0)
}

func replaceAtomic(source, destination string) error {
	from, err := windows.UTF16PtrFromString(source)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(destination)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

func accessTime(info os.FileInfo) int64 {
	if data, ok := info.Sys().(*windows.Win32FileAttributeData); ok {
		return data.LastAccessTime.Nanoseconds()
	}
	return info.ModTime().UnixNano()
}
