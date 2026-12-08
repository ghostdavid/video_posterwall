package core

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func absolutePath(path string) string {
	value, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return filepath.Clean(value)
}

func pathKey(path string) string { return strings.ToLower(absolutePath(path)) }

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func fileExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func resolvedRoot(path string) (string, error) {
	absolute := absolutePath(path)
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("专辑文件夹不存在或不可访问：%s", path)
	}
	return filepath.Clean(resolved), nil
}

func resolvedInside(root, path string) (string, error) {
	root, err := resolvedRoot(root)
	if err != nil {
		return "", err
	}
	absolute := absolutePath(path)
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		if !os.IsNotExist(err) {
			return "", err
		}
		parent, parentErr := filepath.EvalSymlinks(filepath.Dir(absolute))
		if parentErr != nil {
			return "", parentErr
		}
		resolved = filepath.Join(parent, filepath.Base(absolute))
	}
	relative, err := filepath.Rel(root, resolved)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
		return "", fmt.Errorf("路径超出剧集目录：%s", path)
	}
	return filepath.Clean(resolved), nil
}

func readTextFile(path string) (string, bool) {
	if !isFile(path) {
		return "", false
	}
	payload, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return strings.ToValidUTF8(string(payload), "�"), true
}
