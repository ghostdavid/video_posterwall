package core

import (
	"fmt"
	"os"
	"path/filepath"
)

type WriteGuardError struct{ Message string }

func (e *WriteGuardError) Error() string { return e.Message }

func guardError(format string, values ...any) error {
	return &WriteGuardError{Message: fmt.Sprintf(format, values...)}
}

type WriteGuard struct {
	root     string
	writable map[string]struct{}
	dirs     map[string]struct{}
	media    map[string]struct{}
	renames  map[[2]string]struct{}
}

func NewWriteGuard(root string, writable, dirs, media map[string]struct{}, renames map[[2]string]struct{}) (*WriteGuard, error) {
	resolved, err := resolvedRoot(root)
	if err != nil {
		return nil, &WriteGuardError{Message: err.Error()}
	}
	return &WriteGuard{root: resolved, writable: writable, dirs: dirs, media: media, renames: renames}, nil
}

func (g *WriteGuard) inside(path, label string) (string, error) {
	resolved, err := resolvedInside(g.root, path)
	if err != nil {
		return "", guardError("拒绝写盘：%s 超出所选专辑文件夹范围（%s）", label, path)
	}
	return resolved, nil
}

func checkAllowed(path string, allowed map[string]struct{}, label string) error {
	if allowed != nil {
		if _, found := allowed[pathKey(path)]; !found {
			return guardError("拒绝写盘：%s 不在允许清单内（%s）", label, path)
		}
	}
	return nil
}

func (g *WriteGuard) ReadBytes(path string) ([]byte, error) {
	resolved, err := g.inside(path, "读取")
	if err != nil {
		return nil, err
	}
	if err := checkAllowed(resolved, g.writable, "读取"); err != nil {
		return nil, err
	}
	return os.ReadFile(resolved)
}

func (g *WriteGuard) Mkdir(path string) error {
	target, err := g.inside(path, "创建目录")
	if err != nil {
		return err
	}
	if err := checkAllowed(target, g.dirs, "创建目录"); err != nil {
		return err
	}
	if !isDir(filepath.Dir(target)) {
		return guardError("拒绝创建上级目录：%s", filepath.Dir(target))
	}
	return os.Mkdir(target, 0o777)
}

func (g *WriteGuard) RmdirIfEmpty(path string) error {
	target, err := g.inside(path, "删除空目录")
	if err != nil {
		return err
	}
	if err := checkAllowed(target, g.dirs, "删除空目录"); err != nil {
		return err
	}
	if !fileExists(target) {
		return nil
	}
	if !isDir(target) {
		return guardError("目录路径已被其它文件占用：%s", target)
	}
	if err := os.Remove(target); err != nil {
		return guardError("目录非空或无法删除，恢复记录将保留：%s：%v", target, err)
	}
	return nil
}

func (g *WriteGuard) prepareWrite(path, label string) (string, error) {
	target, err := g.inside(path, label)
	if err != nil {
		return "", err
	}
	if err := checkAllowed(target, g.writable, label); err != nil {
		return "", err
	}
	if !isDir(filepath.Dir(target)) {
		return "", guardError("目标目录不存在，拒绝创建：%s", filepath.Dir(target))
	}
	return target, nil
}

func atomicWrite(target string, data []byte) (err error) {
	temporary, err := os.CreateTemp(filepath.Dir(target), ".video_posterwall-*.tmp")
	if err != nil {
		return err
	}
	temporaryName := temporary.Name()
	defer func() {
		_ = temporary.Close()
		_ = os.Remove(temporaryName)
	}()
	if info, statErr := os.Stat(target); statErr == nil {
		if err = temporary.Chmod(info.Mode().Perm()); err != nil {
			return err
		}
	}
	if _, err = temporary.Write(data); err != nil {
		return err
	}
	if err = temporary.Sync(); err != nil {
		return err
	}
	if err = temporary.Close(); err != nil {
		return err
	}
	return replaceAtomic(temporaryName, target)
}

func (g *WriteGuard) WriteBytes(path string, data []byte) error {
	target, err := g.prepareWrite(path, "写入文件")
	if err != nil {
		return err
	}
	return atomicWrite(target, data)
}

func (g *WriteGuard) Unlink(path string) error {
	target, err := g.inside(path, "删除文件")
	if err != nil {
		return err
	}
	if err := checkAllowed(target, g.writable, "删除文件"); err != nil {
		return err
	}
	info, err := os.Lstat(target)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		if isInvalidPathError(err) {
			return deleteFile(target)
		}
		return err
	}
	if !info.Mode().IsRegular() {
		return guardError("删除目标不是普通文件：%s", target)
	}
	return deleteFile(target)
}

func (g *WriteGuard) RenameRoot(source, destination string) error {
	resolvedSource, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	resolvedSource, err = filepath.EvalSymlinks(resolvedSource)
	if err != nil {
		return err
	}
	resolvedSource = filepath.Clean(resolvedSource)
	target := absolutePath(destination)
	if pathKey(resolvedSource) != pathKey(g.root) || pathKey(filepath.Dir(target)) != pathKey(filepath.Dir(g.root)) {
		return guardError("只允许将所选专辑目录在同一父目录内改名")
	}
	if !isDir(resolvedSource) {
		return guardError("专辑目录不存在：%s", resolvedSource)
	}
	if fileExists(target) {
		return guardError("拒绝覆盖已有剧集目录：%s", target)
	}
	if err := renameNoReplace(resolvedSource, target); err != nil {
		return err
	}
	g.root = target
	return nil
}

func (g *WriteGuard) Move(source, destination string) error {
	resolvedSource, err := g.inside(source, "移动来源")
	if err != nil {
		return err
	}
	target, err := g.inside(destination, "移动目标")
	if err != nil {
		return err
	}
	if err := checkAllowed(resolvedSource, g.media, "移动来源"); err != nil {
		return err
	}
	if err := checkAllowed(target, g.media, "移动目标"); err != nil {
		return err
	}
	if filepath.Base(resolvedSource) != filepath.Base(target) {
		if _, found := g.renames[[2]string{pathKey(resolvedSource), pathKey(target)}]; !found {
			return guardError("拒绝未登记的改名：%s -> %s", filepath.Base(resolvedSource), filepath.Base(target))
		}
	}
	info, err := os.Lstat(resolvedSource)
	if err != nil || !info.Mode().IsRegular() {
		return guardError("移动来源不是普通文件：%s", resolvedSource)
	}
	if fileExists(target) {
		return guardError("拒绝覆盖已有文件：%s", target)
	}
	if !isDir(filepath.Dir(target)) {
		return guardError("目标目录不存在：%s", filepath.Dir(target))
	}
	return renameNoReplace(resolvedSource, target)
}
