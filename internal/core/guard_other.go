//go:build !windows

package core

import "os"

func renameNoReplace(source, destination string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return os.Rename(source, destination)
	}
	if err := os.Link(source, destination); err != nil {
		return err
	}
	if err := os.Remove(source); err != nil {
		_ = os.Remove(destination)
		return err
	}
	return nil
}

func replaceAtomic(source, destination string) error { return os.Rename(source, destination) }

func deleteFile(path string) error { return os.Remove(path) }

func isInvalidPathError(error) bool { return false }

func accessTime(info os.FileInfo) int64 { return info.ModTime().UnixNano() }
