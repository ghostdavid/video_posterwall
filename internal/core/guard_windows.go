//go:build windows

package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

type fileRenameInfo struct {
	ReplaceIfExists uint8
	RootDirectory   windows.Handle
	FileNameLength  uint32
	FileName        [1]uint16
}

func isInvalidPathError(err error) bool { return errors.Is(err, windows.ERROR_INVALID_NAME) }

func extendedMovePath(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	path = filepath.Clean(absolute)
	if len(path) < 248 || strings.HasPrefix(path, `\\?\`) || strings.HasPrefix(path, `\??\`) || strings.HasPrefix(path, `\\.\`) {
		return path, nil
	}
	if strings.HasPrefix(path, `\\`) {
		return `\\?\UNC\` + strings.TrimPrefix(path, `\\`), nil
	}
	return `\\?\` + path, nil
}

func renameByHandle(sourcePath, destinationPath string, replace bool) error {
	source, err := windows.UTF16PtrFromString(sourcePath)
	if err != nil {
		return err
	}
	handle, err := windows.CreateFile(source, windows.DELETE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return fmt.Errorf("打开源文件句柄失败：%w", err)
	}
	defer windows.CloseHandle(handle)
	name := utf16.Encode([]rune(destinationPath))
	header := int(unsafe.Offsetof(fileRenameInfo{}.FileName))
	buffer := make([]byte, header+(len(name)+1)*2)
	info := (*fileRenameInfo)(unsafe.Pointer(&buffer[0]))
	if replace {
		info.ReplaceIfExists = 1
	}
	info.FileNameLength = uint32(len(name) * 2)
	for index, value := range name {
		buffer[header+index*2] = byte(value)
		buffer[header+index*2+1] = byte(value >> 8)
	}
	if err = windows.SetFileInformationByHandle(handle, windows.FileRenameInfo, &buffer[0], uint32(len(buffer))); err != nil {
		return fmt.Errorf("按句柄重命名失败：%w", err)
	}
	return nil
}

func moveFileEx(source, destination string, flags uint32) error {
	sourcePath, err := extendedMovePath(source)
	if err != nil {
		return err
	}
	destinationPath, err := extendedMovePath(destination)
	if err != nil {
		return err
	}
	from, err := windows.UTF16PtrFromString(sourcePath)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(destinationPath)
	if err != nil {
		return err
	}
	if err = windows.MoveFileEx(from, to, flags); err != nil {
		moveErr := err
		if err = renameByHandle(sourcePath, destinationPath, flags&windows.MOVEFILE_REPLACE_EXISTING != 0); err == nil {
			return nil
		}
		sourceUnits := len(utf16.Encode([]rune(source)))
		destinationUnits := len(utf16.Encode([]rune(destination)))
		return fmt.Errorf("MoveFileEx 失败（来源路径 %d UTF-16 单元、目标 %d；源文件名 %d UTF-8 字节、目标 %d）：%w；句柄回退也失败：%v", sourceUnits, destinationUnits, len(filepath.Base(source)), len(filepath.Base(destination)), moveErr, err)
	}
	return nil
}

func renameNoReplace(source, destination string) error {
	return moveFileEx(source, destination, 0)
}

func replaceAtomic(source, destination string) error {
	return moveFileEx(source, destination, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

func deleteFile(path string) error {
	extended, err := extendedMovePath(path)
	if err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(extended)
	if err != nil {
		return err
	}
	if err = windows.DeleteFile(target); err == nil {
		return nil
	}
	deleteErr := err
	handle, err := windows.CreateFile(target, windows.DELETE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return fmt.Errorf("DeleteFile 失败：%w；打开 NFO 句柄失败：%v", deleteErr, err)
	}
	defer windows.CloseHandle(handle)
	disposition := struct{ DeleteFile uint8 }{DeleteFile: 1}
	if err = windows.SetFileInformationByHandle(handle, windows.FileDispositionInfo, (*byte)(unsafe.Pointer(&disposition)), uint32(unsafe.Sizeof(disposition))); err != nil {
		return fmt.Errorf("DeleteFile 失败：%w；按句柄删除也失败：%v", deleteErr, err)
	}
	return nil
}

func accessTime(info os.FileInfo) int64 {
	if data, ok := info.Sys().(*windows.Win32FileAttributeData); ok {
		return data.LastAccessTime.Nanoseconds()
	}
	return info.ModTime().UnixNano()
}
