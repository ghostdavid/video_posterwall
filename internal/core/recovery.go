package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const recoveryVersion = 1

type recoverySnapshot struct {
	Version          int              `json:"version"`
	OriginalRootName string           `json:"original_root_name"`
	Batches          []*recoveryBatch `json:"batches"`
}

type recoveryBatch struct {
	RootName          string            `json:"root_name"`
	GeneratedRootName string            `json:"generated_root_name"`
	Directories       []string          `json:"directories"`
	Files             []recoveryFile    `json:"files"`
	Changes           []*recoveryChange `json:"changes"`
}

type recoveryFile struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
}

type recoveryChange struct {
	Phase         int    `json:"phase"`
	Kind          string `json:"kind"`
	Source        string `json:"source,omitempty"`
	Destination   string `json:"destination"`
	Existed       bool   `json:"existed"`
	OriginalBytes []byte `json:"original_bytes,omitempty"`
	ExpectedHash  string `json:"expected_hash,omitempty"`
	Mode          uint32 `json:"mode,omitempty"`
	AtimeNS       int64  `json:"atime_ns,omitempty"`
	MtimeNS       int64  `json:"mtime_ns,omitempty"`
}

func recoveryHash(payload []byte) string {
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:])
}

func validRecoveryRootName(name string) bool {
	return name != "" && name != "." && name != ".." && filepath.Base(name) == name && !strings.ContainsAny(name, `/\\`)
}

func cleanRecoveryRelative(value string) (string, error) {
	if value == "" || strings.Contains(value, `\`) || filepath.IsAbs(value) {
		return "", fmt.Errorf("恢复配置包含无效相对路径：%s", value)
	}
	cleaned := path.Clean(value)
	if cleaned != value || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("恢复配置包含越界或不规范路径：%s", value)
	}
	return cleaned, nil
}

func recoveryPath(root, relative string) (string, error) {
	if _, err := cleanRecoveryRelative(relative); err != nil {
		return "", err
	}
	target := filepath.Join(root, filepath.FromSlash(relative))
	resolved, err := resolvedInside(root, target)
	if err != nil {
		return "", err
	}
	return resolved, nil
}

func recoveryRelative(root, target string) (string, error) {
	relative, err := filepath.Rel(root, absolutePath(target))
	if err != nil {
		return "", err
	}
	value := filepath.ToSlash(relative)
	return cleanRecoveryRelative(value)
}

func captureRecoveryTree(root string) ([]string, []recoveryFile, error) {
	var directories []string
	var files []recoveryFile
	var walk func(string) error
	walk = func(relative string) error {
		directory := root
		if relative != "" {
			directory = filepath.Join(root, filepath.FromSlash(relative))
		}
		entries, err := os.ReadDir(directory)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if relative == "" && strings.EqualFold(entry.Name(), RecoveryFileName) {
				continue
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("恢复配置不支持符号链接或联接点：%s", filepath.Join(directory, entry.Name()))
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			item := entry.Name()
			if relative != "" {
				item = path.Join(relative, entry.Name())
			}
			switch {
			case info.IsDir():
				directories = append(directories, item)
				if err := walk(item); err != nil {
					return err
				}
			case info.Mode().IsRegular():
				files = append(files, recoveryFile{Path: item, Size: info.Size(), Mtime: info.ModTime().UnixNano()})
			default:
				return fmt.Errorf("恢复配置仅支持普通目录和文件：%s", filepath.Join(directory, entry.Name()))
			}
		}
		return nil
	}
	if err := walk(""); err != nil {
		return nil, nil, err
	}
	sort.Strings(directories)
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return directories, files, nil
}

func validateRecoverySnapshot(snapshot *recoverySnapshot) error {
	if snapshot.Version != recoveryVersion {
		return fmt.Errorf("不支持的恢复配置版本：%d", snapshot.Version)
	}
	if !validRecoveryRootName(snapshot.OriginalRootName) || len(snapshot.Batches) == 0 {
		return fmt.Errorf("恢复配置缺少有效的原始根目录或生成批次")
	}
	for _, batch := range snapshot.Batches {
		if batch == nil || !validRecoveryRootName(batch.RootName) || !validRecoveryRootName(batch.GeneratedRootName) {
			return fmt.Errorf("恢复配置包含无效批次根目录")
		}
		seen := map[string]struct{}{}
		for _, directory := range batch.Directories {
			value, err := cleanRecoveryRelative(directory)
			if err != nil {
				return err
			}
			if _, found := seen["dir:"+value]; found {
				return fmt.Errorf("恢复配置包含重复目录：%s", value)
			}
			seen["dir:"+value] = struct{}{}
		}
		for _, file := range batch.Files {
			value, err := cleanRecoveryRelative(file.Path)
			if err != nil || file.Size < 0 {
				return fmt.Errorf("恢复配置包含无效文件记录：%s", file.Path)
			}
			if _, found := seen["file:"+value]; found {
				return fmt.Errorf("恢复配置包含重复文件：%s", value)
			}
			seen["file:"+value] = struct{}{}
		}
		for _, change := range batch.Changes {
			if change == nil {
				return fmt.Errorf("恢复配置包含空动作")
			}
			if _, err := cleanRecoveryRelative(change.Destination); err != nil {
				return err
			}
			switch change.Kind {
			case "move":
				if _, err := cleanRecoveryRelative(change.Source); err != nil {
					return err
				}
			case "write", "write_bytes":
				if len(change.ExpectedHash) != sha256.Size*2 {
					return fmt.Errorf("恢复配置缺少写入校验值：%s", change.Destination)
				}
			case "delete", "mkdir":
			default:
				return fmt.Errorf("恢复配置包含未知动作：%s", change.Kind)
			}
		}
	}
	return nil
}

func recoveryMediaPaths(snapshot *recoverySnapshot) map[string]struct{} {
	paths := map[string]struct{}{}
	if snapshot == nil || len(snapshot.Batches) == 0 {
		return paths
	}
	add := func(value string) {
		if value != "" {
			paths[strings.ToLower(path.Clean(value))] = struct{}{}
		}
	}
	batch := snapshot.Batches[len(snapshot.Batches)-1]
	for _, file := range batch.Files {
		add(file.Path)
	}
	for _, change := range batch.Changes {
		if change.Kind == "move" {
			add(change.Source)
			add(change.Destination)
		}
	}
	return paths
}

type RecoveryCleanupReport struct {
	RemovedFiles   int
	RemovedChanges int
	RemovedNFOs    int
	Retained       int
}

type RecoveryCleanupItem struct {
	Kind   string
	Path   string
	Reason string
}

type RecoveryCleanupPlan struct {
	Root       string
	snapshot   *recoverySnapshot
	orphanNFOs []string
	items      []RecoveryCleanupItem
	report     RecoveryCleanupReport
}

func (p *RecoveryCleanupPlan) Items() []RecoveryCleanupItem {
	return append([]RecoveryCleanupItem(nil), p.items...)
}

func (p *RecoveryCleanupPlan) Report() RecoveryCleanupReport { return p.report }

func recoveryRecordExists(root, relative string) (bool, error) {
	target, err := recoveryPath(root, relative)
	if err != nil {
		if os.IsNotExist(err) || isInvalidPathError(err) {
			return false, nil
		}
		return false, err
	}
	if _, err = os.Lstat(target); err != nil {
		if os.IsNotExist(err) || isInvalidPathError(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func retainRecoveryChange(root string, change *recoveryChange) (bool, error) {
	if len(change.OriginalBytes) > 0 {
		return true, nil
	}
	if change.Kind == "move" {
		exists, err := recoveryRecordExists(root, change.Source)
		if err != nil || exists {
			return exists, err
		}
	}
	return recoveryRecordExists(root, change.Destination)
}

func cleanupStaleRecoveryRecords(root string, plan *RecoveryCleanupPlan, apply bool) (RecoveryCleanupReport, error) {
	var report RecoveryCleanupReport
	root, err := resolvedRoot(root)
	if err != nil {
		return report, err
	}
	configPath := filepath.Join(root, RecoveryFileName)
	if _, err = os.Lstat(configPath); err != nil {
		if os.IsNotExist(err) {
			return report, nil
		}
		return report, err
	}
	snapshot, err := loadRecoverySnapshot(root)
	if err != nil {
		return report, err
	}
	if plan != nil {
		plan.snapshot = snapshot
	}
	for _, batch := range snapshot.Batches {
		linkedPaths := map[string]bool{}
		changes := batch.Changes[:0]
		for _, change := range batch.Changes {
			retain, err := retainRecoveryChange(root, change)
			if err != nil {
				return report, err
			}
			if retain {
				changes = append(changes, change)
				linkedPaths[strings.ToLower(path.Clean(change.Destination))] = true
				if change.Kind == "move" {
					linkedPaths[strings.ToLower(path.Clean(change.Source))] = true
				}
				report.Retained++
			} else {
				report.RemovedChanges++
				if plan != nil {
					plan.items = append(plan.items, RecoveryCleanupItem{Kind: "恢复动作记录", Path: change.Destination, Reason: "来源和目标均不存在，且没有原始字节可恢复"})
				}
			}
		}
		batch.Changes = changes
		files := batch.Files[:0]
		for _, file := range batch.Files {
			exists, err := recoveryRecordExists(root, file.Path)
			if err != nil {
				return report, err
			}
			if exists || linkedPaths[strings.ToLower(path.Clean(file.Path))] {
				files = append(files, file)
				report.Retained++
			} else {
				report.RemovedFiles++
				if plan != nil {
					plan.items = append(plan.items, RecoveryCleanupItem{Kind: "恢复文件记录", Path: file.Path, Reason: "文件已不存在，且没有被有效动作引用"})
				}
			}
		}
		batch.Files = files
	}
	removed := report.RemovedFiles + report.RemovedChanges
	if removed == 0 || !apply {
		return report, nil
	}
	if err = validateRecoverySnapshot(snapshot); err != nil {
		return report, err
	}
	payload, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return report, err
	}
	payload = append(payload, '\n')
	guard, err := NewWriteGuard(root, map[string]struct{}{pathKey(configPath): {}}, nil, nil, nil)
	if err != nil {
		return report, err
	}
	if err = guard.WriteBytes(configPath, payload); err != nil {
		return report, err
	}
	return report, nil
}

func cleanupOrphanEpisodeNFOs(root string, plan *RecoveryCleanupPlan, apply bool) (int, error) {
	stack := []string{root}
	var orphans []string
	for len(stack) > 0 {
		directory := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		entries, err := os.ReadDir(directory)
		if err != nil {
			return 0, err
		}
		regular := map[string]bool{}
		videoStems := map[string]bool{}
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			if entry.IsDir() {
				stack = append(stack, filepath.Join(directory, entry.Name()))
				continue
			}
			if !entry.Type().IsRegular() {
				continue
			}
			regular[entry.Name()] = true
			extension := strings.ToLower(filepath.Ext(entry.Name()))
			if VideoExtensions[extension] {
				stem := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
				videoStems[strings.ToLower(stem)] = true
			}
		}
		for name := range regular {
			if !strings.EqualFold(filepath.Ext(name), ".nfo") || strings.EqualFold(name, SeasonNFOName) {
				continue
			}
			if pathKey(directory) == pathKey(root) && strings.EqualFold(name, TVShowName) {
				continue
			}
			stem := strings.TrimSuffix(name, filepath.Ext(name))
			if videoStems[strings.ToLower(stem)] {
				continue
			}
			orphans = append(orphans, filepath.Join(directory, name))
		}
	}
	sort.Strings(orphans)
	if plan != nil {
		for _, target := range orphans {
			relative, err := filepath.Rel(root, target)
			if err != nil {
				return 0, err
			}
			plan.orphanNFOs = append(plan.orphanNFOs, target)
			plan.items = append(plan.items, RecoveryCleanupItem{Kind: "孤立 NFO", Path: filepath.ToSlash(relative), Reason: "同目录没有同名视频，XML 内容不影响清理判定"})
		}
	}
	if len(orphans) == 0 || !apply {
		return len(orphans), nil
	}
	writable := map[string]struct{}{}
	for _, target := range orphans {
		writable[pathKey(target)] = struct{}{}
	}
	guard, err := NewWriteGuard(root, writable, nil, nil, nil)
	if err != nil {
		return 0, err
	}
	for _, target := range orphans {
		if err = guard.Unlink(target); err != nil {
			return 0, err
		}
	}
	return len(orphans), nil
}

func PrepareStaleRecovery(root string) (*RecoveryCleanupPlan, error) {
	root, err := resolvedRoot(root)
	if err != nil {
		return nil, err
	}
	plan := &RecoveryCleanupPlan{Root: root}
	report, err := cleanupStaleRecoveryRecords(root, plan, false)
	if err != nil {
		return nil, fmt.Errorf("检查恢复配置关联失败：%w", err)
	}
	report.RemovedNFOs, err = cleanupOrphanEpisodeNFOs(root, plan, false)
	if err != nil {
		return nil, fmt.Errorf("扫描孤立 NFO 失败：%w", err)
	}
	plan.report = report
	return plan, nil
}

func (p *RecoveryCleanupPlan) Apply() (RecoveryCleanupReport, error) {
	report := p.report
	if p.snapshot != nil && report.RemovedFiles+report.RemovedChanges > 0 {
		if err := validateRecoverySnapshot(p.snapshot); err != nil {
			return report, err
		}
		payload, err := json.MarshalIndent(p.snapshot, "", "  ")
		if err != nil {
			return report, err
		}
		payload = append(payload, '\n')
		configPath := filepath.Join(p.Root, RecoveryFileName)
		guard, err := NewWriteGuard(p.Root, map[string]struct{}{pathKey(configPath): {}}, nil, nil, nil)
		if err != nil {
			return report, err
		}
		if err = guard.WriteBytes(configPath, payload); err != nil {
			return report, err
		}
	}
	if len(p.orphanNFOs) > 0 {
		writable := map[string]struct{}{}
		for _, target := range p.orphanNFOs {
			extension := strings.ToLower(filepath.Ext(target))
			if extension != ".nfo" || VideoExtensions[extension] || ImageExtensions[extension] {
				return report, fmt.Errorf("清理计划包含禁止删除的非 NFO 文件：%s", target)
			}
			writable[pathKey(target)] = struct{}{}
		}
		guard, err := NewWriteGuard(p.Root, writable, nil, nil, nil)
		if err != nil {
			return report, err
		}
		removed := 0
		for _, target := range p.orphanNFOs {
			if _, err = os.Lstat(target); err != nil {
				if os.IsNotExist(err) {
					continue
				}
				if !isInvalidPathError(err) {
					return report, fmt.Errorf("检查待清理 NFO 失败：%s：%w", target, err)
				}
			}
			if err = guard.Unlink(target); err != nil {
				return report, fmt.Errorf("删除孤立 NFO 失败：%s：%w", target, err)
			}
			removed++
		}
		report.RemovedNFOs = removed
	}
	return report, nil
}

func CleanupStaleRecovery(root string) (RecoveryCleanupReport, error) {
	plan, err := PrepareStaleRecovery(root)
	if err != nil {
		return RecoveryCleanupReport{}, err
	}
	return plan.Apply()
}

func loadRecoverySnapshot(root string) (*recoverySnapshot, error) {
	path := filepath.Join(root, RecoveryFileName)
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("找不到生成前保存的原始目录结构配置：%s", path)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("恢复配置不是普通文件：%s", path)
	}
	payload, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var snapshot recoverySnapshot
	if err := json.Unmarshal(payload, &snapshot); err != nil {
		return nil, fmt.Errorf("恢复配置无法解析：%w", err)
	}
	if err := validateRecoverySnapshot(&snapshot); err != nil {
		return nil, err
	}
	return &snapshot, nil
}

func SaveRecoverySnapshot(album *Album, actions []*Action) error {
	root := album.Root
	configPath := filepath.Join(root, RecoveryFileName)
	var snapshot *recoverySnapshot
	if fileExists(configPath) {
		loaded, err := loadRecoverySnapshot(root)
		if err != nil {
			return fmt.Errorf("已有恢复配置不可覆盖：%w", err)
		}
		snapshot = loaded
	} else {
		snapshot = &recoverySnapshot{Version: recoveryVersion, OriginalRootName: filepath.Base(root)}
	}
	plannedRoot := album.PlannedRoot
	if plannedRoot == "" {
		plannedRoot = root
	}
	directories, files, err := captureRecoveryTree(root)
	if err != nil {
		return err
	}
	batch := &recoveryBatch{
		RootName: filepath.Base(root), GeneratedRootName: filepath.Base(plannedRoot),
		Directories: directories, Files: files,
	}
	for _, action := range actions {
		if !action.Enabled || action.Kind == "rename_root" {
			continue
		}
		destination, err := recoveryRelative(plannedRoot, action.Dst)
		if err != nil {
			return err
		}
		change := &recoveryChange{Phase: action.Phase, Kind: action.Kind, Destination: destination}
		if action.Kind == "move" {
			change.Source, err = recoveryRelative(plannedRoot, action.Src)
			if err != nil {
				return err
			}
		}
		actualDestination := filepath.Join(root, filepath.FromSlash(destination))
		change.Existed = fileExists(actualDestination)
		if change.Kind == "mkdir" {
			change.Existed = isDir(actualDestination)
		}
		switch change.Kind {
		case "write", "write_bytes":
			change.ExpectedHash = recoveryHash(action.Data)
		case "move", "mkdir", "delete":
		default:
			return fmt.Errorf("无法保存未知生成动作：%s", change.Kind)
		}
		if change.Existed && (change.Kind == "write" || change.Kind == "write_bytes" || change.Kind == "delete") {
			info, statErr := os.Stat(actualDestination)
			if statErr != nil || !info.Mode().IsRegular() {
				return fmt.Errorf("无法备份受影响文件：%s", actualDestination)
			}
			change.OriginalBytes, err = os.ReadFile(actualDestination)
			if err != nil {
				return err
			}
			change.Mode = uint32(info.Mode().Perm())
			change.AtimeNS = accessTime(info)
			change.MtimeNS = info.ModTime().UnixNano()
		}
		batch.Changes = append(batch.Changes, change)
	}
	snapshot.Batches = append(snapshot.Batches, batch)
	if err := validateRecoverySnapshot(snapshot); err != nil {
		return err
	}
	payload, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	key := pathKey(configPath)
	guard, err := NewWriteGuard(root, map[string]struct{}{key: {}}, nil, nil, nil)
	if err != nil {
		return err
	}
	return guard.WriteBytes(configPath, payload)
}

func recoveryGuard(root string, batch *recoveryBatch) (*WriteGuard, error) {
	writable := map[string]struct{}{pathKey(filepath.Join(root, RecoveryFileName)): {}}
	directories := map[string]struct{}{}
	media := map[string]struct{}{}
	renames := map[[2]string]struct{}{}
	addDirectory := func(relative string) error {
		value, err := recoveryPath(root, relative)
		if err != nil {
			return err
		}
		directories[pathKey(value)] = struct{}{}
		return nil
	}
	addFile := func(relative string) error {
		value, err := recoveryPath(root, relative)
		if err != nil {
			return err
		}
		key := pathKey(value)
		writable[key] = struct{}{}
		media[key] = struct{}{}
		relativeParent := path.Dir(relative)
		if relativeParent != "." {
			return addDirectory(relativeParent)
		}
		return nil
	}
	for _, directory := range batch.Directories {
		if err := addDirectory(directory); err != nil {
			return nil, err
		}
	}
	for _, file := range batch.Files {
		if err := addFile(file.Path); err != nil {
			return nil, err
		}
	}
	for _, change := range batch.Changes {
		if err := addFile(change.Destination); err != nil {
			return nil, err
		}
		if change.Kind == "mkdir" {
			if err := addDirectory(change.Destination); err != nil {
				return nil, err
			}
		}
		if change.Source != "" {
			if err := addFile(change.Source); err != nil {
				return nil, err
			}
			source, _ := recoveryPath(root, change.Source)
			destination, _ := recoveryPath(root, change.Destination)
			pair := [2]string{pathKey(source), pathKey(destination)}
			renames[pair] = struct{}{}
			renames[[2]string{pair[1], pair[0]}] = struct{}{}
		}
	}
	return NewWriteGuard(root, writable, directories, media, renames)
}

func recoveryContentHash(path string) (string, bool, error) {
	if !fileExists(path) {
		return "", false, nil
	}
	if !isFile(path) {
		return "", true, fmt.Errorf("路径不是普通文件：%s", path)
	}
	payload, err := os.ReadFile(path)
	if err != nil {
		return "", true, err
	}
	return recoveryHash(payload), true, nil
}

func preflightRecoveryBatch(root string, batch *recoveryBatch) error {
	files := make(map[string]recoveryFile, len(batch.Files))
	for _, file := range batch.Files {
		files[file.Path] = file
	}
	for _, directory := range batch.Directories {
		target, err := recoveryPath(root, directory)
		if err != nil {
			return err
		}
		if fileExists(target) && !isDir(target) {
			return fmt.Errorf("原始目录路径已被文件占用：%s", target)
		}
	}
	for _, change := range batch.Changes {
		destination, err := recoveryPath(root, change.Destination)
		if err != nil {
			return err
		}
		switch change.Kind {
		case "move":
			source, err := recoveryPath(root, change.Source)
			if err != nil {
				return err
			}
			sourceExists, destinationExists := fileExists(source), fileExists(destination)
			if sourceExists && destinationExists {
				return fmt.Errorf("恢复目标与生成后的文件同时存在：%s", source)
			}
			if !sourceExists && !destinationExists {
				return fmt.Errorf("原始文件和生成后的文件均不存在：%s", source)
			}
			if sourceExists {
				original, found := files[change.Source]
				info, statErr := os.Stat(source)
				if !found || statErr != nil || !info.Mode().IsRegular() || info.Size() != original.Size || info.ModTime().UnixNano() != original.Mtime {
					return fmt.Errorf("原始位置的文件大小或修改时间已变化，拒绝按已恢复状态跳过：%s", source)
				}
			}
			if destinationExists {
				original, found := files[change.Source]
				info, statErr := os.Stat(destination)
				if !found || statErr != nil || !info.Mode().IsRegular() || info.Size() != original.Size || info.ModTime().UnixNano() != original.Mtime {
					return fmt.Errorf("生成后的文件大小或修改时间已变化，拒绝移动覆盖：%s", destination)
				}
			}
		case "write", "write_bytes":
			hash, exists, err := recoveryContentHash(destination)
			if err != nil {
				return err
			}
			if exists && change.Existed && hash != change.ExpectedHash && hash != recoveryHash(change.OriginalBytes) {
				return fmt.Errorf("NFO/封面在生成后被外部修改，拒绝覆盖：%s", destination)
			}
			if exists && !change.Existed && hash != change.ExpectedHash {
				return fmt.Errorf("待清理文件不是本次生成内容，拒绝删除：%s", destination)
			}
		case "delete":
			hash, exists, err := recoveryContentHash(destination)
			if err != nil {
				return err
			}
			if exists && hash != recoveryHash(change.OriginalBytes) {
				return fmt.Errorf("待恢复位置已有其它内容：%s", destination)
			}
		case "mkdir":
			if fileExists(destination) && !isDir(destination) {
				return fmt.Errorf("生成目录路径已被文件占用：%s", destination)
			}
		}
	}
	if filepath.Base(root) != batch.RootName && !strings.EqualFold(filepath.Base(root), batch.RootName) {
		target := filepath.Join(filepath.Dir(root), batch.RootName)
		if fileExists(target) {
			return fmt.Errorf("原始剧集目录已存在，无法恢复根目录名：%s", target)
		}
	}
	return nil
}

func orderedRecoveryChanges(batch *recoveryBatch) []*recoveryChange {
	changes := append([]*recoveryChange(nil), batch.Changes...)
	sort.SliceStable(changes, func(i, j int) bool {
		if changes[i].Phase != changes[j].Phase {
			return changes[i].Phase > changes[j].Phase
		}
		if changes[i].Kind == "mkdir" && changes[j].Kind == "mkdir" {
			return strings.Count(changes[i].Destination, "/") > strings.Count(changes[j].Destination, "/")
		}
		return false
	})
	return changes
}

func restoreRecoveryMetadata(path string, change *recoveryChange) error {
	if err := os.Chmod(path, os.FileMode(change.Mode)); err != nil {
		return err
	}
	atime := change.AtimeNS
	if atime == 0 {
		atime = change.MtimeNS
	}
	return os.Chtimes(path, time.Unix(0, atime), time.Unix(0, change.MtimeNS))
}

func applyRecoveryChange(root string, change *recoveryChange, guard *WriteGuard) error {
	destination, err := recoveryPath(root, change.Destination)
	if err != nil {
		return err
	}
	switch change.Kind {
	case "move":
		source, err := recoveryPath(root, change.Source)
		if err != nil {
			return err
		}
		if fileExists(source) {
			return nil
		}
		if err := guard.Move(destination, source); err != nil {
			return err
		}
	case "write", "write_bytes":
		hash, exists, err := recoveryContentHash(destination)
		if err != nil {
			return err
		}
		if change.Existed {
			if !exists || hash != recoveryHash(change.OriginalBytes) {
				if err := guard.WriteBytes(destination, change.OriginalBytes); err != nil {
					return err
				}
				if err := restoreRecoveryMetadata(destination, change); err != nil {
					return err
				}
			}
		} else if exists {
			if err := guard.Unlink(destination); err != nil {
				return err
			}
		}
	case "delete":
		_, exists, err := recoveryContentHash(destination)
		if err != nil {
			return err
		}
		if !exists {
			if err := guard.WriteBytes(destination, change.OriginalBytes); err != nil {
				return err
			}
			if err := restoreRecoveryMetadata(destination, change); err != nil {
				return err
			}
		}
	case "mkdir":
		if !change.Existed && fileExists(destination) {
			if err := guard.RmdirIfEmpty(destination); err != nil {
				return err
			}
		}
	}
	return nil
}

func verifyRecoveryBatch(root string, batch *recoveryBatch) error {
	for _, directory := range batch.Directories {
		target, err := recoveryPath(root, directory)
		if err != nil {
			return err
		}
		if !isDir(target) {
			return fmt.Errorf("原始目录尚未恢复：%s", target)
		}
	}
	for _, file := range batch.Files {
		target, err := recoveryPath(root, file.Path)
		if err != nil {
			return err
		}
		if !isFile(target) {
			return fmt.Errorf("原始文件尚未恢复：%s", target)
		}
	}
	return nil
}

func (e *Engine) RestoreOriginal(ctx context.Context, root string, log LogFunc, progress ProgressFunc) JobSummary {
	snapshot, err := loadRecoverySnapshot(root)
	if err != nil {
		return JobSummary{Failed: 1, Messages: []string{err.Error()}, Root: root}
	}
	total := 1
	for _, batch := range snapshot.Batches {
		total += len(batch.Changes) + 1
	}
	summary := JobSummary{Root: root}
	processed := 0
	completed := 0
	stopped := false
	if log != nil {
		log(fmt.Sprintf("开始恢复原始目录结构与文件命名：%d 个生成批次", len(snapshot.Batches)))
	}
	for index := len(snapshot.Batches) - 1; index >= 0; index-- {
		batch := snapshot.Batches[index]
		if ctx.Err() != nil {
			summary.Cancelled = true
			break
		}
		if err := preflightRecoveryBatch(root, batch); err != nil {
			summary.Failed++
			summary.Messages = append(summary.Messages, err.Error())
			if log != nil {
				log("恢复整批阻止：" + err.Error())
			}
			break
		}
		guard, err := recoveryGuard(root, batch)
		if err != nil {
			summary.Failed++
			summary.Messages = append(summary.Messages, err.Error())
			break
		}
		batchFailed := false
		directories := append([]string(nil), batch.Directories...)
		sort.SliceStable(directories, func(i, j int) bool {
			return strings.Count(directories[i], "/") < strings.Count(directories[j], "/")
		})
		for _, directory := range directories {
			target, _ := recoveryPath(root, directory)
			if !fileExists(target) {
				if err := guard.Mkdir(target); err != nil {
					summary.Failed++
					summary.Messages = append(summary.Messages, err.Error())
					batchFailed = true
					break
				}
			}
		}
		if !batchFailed {
			for _, change := range orderedRecoveryChanges(batch) {
				if ctx.Err() != nil {
					summary.Cancelled = true
					stopped = true
					break
				}
				if err := applyRecoveryChange(root, change, guard); err != nil {
					summary.Failed++
					summary.Messages = append(summary.Messages, change.Destination+"："+err.Error())
					if log != nil {
						log("恢复失败：" + change.Destination + "：" + err.Error())
					}
					batchFailed = true
				} else {
					summary.OK++
				}
				processed++
				if progress != nil {
					progress(processed, total, fmt.Sprintf("恢复进度 %d/%d", processed, total))
				}
			}
		}
		if stopped || batchFailed {
			break
		}
		if err := verifyRecoveryBatch(root, batch); err != nil {
			summary.Failed++
			summary.Messages = append(summary.Messages, err.Error())
			break
		}
		if filepath.Base(root) != batch.RootName && !strings.EqualFold(filepath.Base(root), batch.RootName) {
			target := filepath.Join(filepath.Dir(root), batch.RootName)
			if err := guard.RenameRoot(root, target); err != nil {
				summary.Failed++
				summary.Messages = append(summary.Messages, err.Error())
				break
			}
			root = target
			summary.Root = root
		}
		summary.OK++
		processed++
		completed++
		if progress != nil {
			progress(processed, total, fmt.Sprintf("已恢复第 %d/%d 个生成批次", completed, len(snapshot.Batches)))
		}
	}
	if completed == len(snapshot.Batches) && !summary.Cancelled && summary.Failed == 0 {
		configPath := filepath.Join(root, RecoveryFileName)
		guard, err := NewWriteGuard(root, map[string]struct{}{pathKey(configPath): {}}, nil, nil, nil)
		if err == nil {
			err = guard.Unlink(configPath)
		}
		if err != nil {
			summary.Failed++
			message := "完整恢复后清理配置失败：" + err.Error()
			summary.Messages = append(summary.Messages, message)
			if log != nil {
				log(message)
			}
		} else {
			summary.OK++
			processed++
		}
	}
	summary.Root = root
	summary.Skipped = max(0, total-processed-summary.Failed)
	if log != nil {
		log(fmt.Sprintf("恢复结束：成功 %d，失败 %d；配置%s", summary.OK, summary.Failed, map[bool]string{true: "已清理", false: "已保留供重试"}[completed == len(snapshot.Batches) && summary.Failed == 0]))
	}
	return summary
}
