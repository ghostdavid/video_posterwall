package core

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type LogFunc func(message string)

type Engine struct {
	mutex sync.Mutex
	undo  [][]*UndoEntry
}

func (e *Engine) CanUndo() bool {
	e.mutex.Lock()
	defer e.mutex.Unlock()
	return len(e.undo) > 0
}

func (e *Engine) appendUndo(entries []*UndoEntry) {
	if len(entries) == 0 {
		return
	}
	e.mutex.Lock()
	e.undo = append(e.undo, entries)
	e.mutex.Unlock()
}

type fileMetadata struct {
	mode         uint32
	atime, mtime int64
}

func captureMetadata(path string) (fileMetadata, error) {
	info, err := os.Stat(path)
	if err != nil {
		return fileMetadata{}, err
	}
	return fileMetadata{mode: uint32(info.Mode().Perm()), atime: accessTime(info), mtime: info.ModTime().UnixNano()}, nil
}

func restoreMetadata(path string, entry *UndoEntry) error {
	if err := os.Chmod(path, os.FileMode(entry.Mode)); err != nil {
		return err
	}
	atime := entry.AtimeNS
	if atime == 0 {
		atime = entry.MtimeNS
	}
	return os.Chtimes(path, time.Unix(0, atime), time.Unix(0, entry.MtimeNS))
}

func verifyUndo(entry *UndoEntry, guard *WriteGuard) error {
	switch entry.Kind {
	case "created":
		if fileExists(entry.Path) {
			return guardError("新建文件仍存在：%s", entry.Path)
		}
	case "overwritten", "deleted":
		payload, err := guard.ReadBytes(entry.Path)
		if err != nil {
			return err
		}
		if !bytes.Equal(payload, entry.OriginalBytes) {
			return guardError("原始字节校验失败：%s", entry.Path)
		}
	case "moved":
		if fileExists(entry.Path) || !isFile(entry.Src) {
			return guardError("媒体路径恢复校验失败：%s", entry.Src)
		}
	case "root_moved":
		if fileExists(entry.Path) || !isDir(entry.Src) {
			return guardError("根目录恢复校验失败：%s", entry.Src)
		}
	case "dir":
		if fileExists(entry.Path) {
			return guardError("新建目录仍存在：%s", entry.Path)
		}
	}
	return nil
}

func applyAction(action *Action, guard *WriteGuard) (*UndoEntry, error) {
	switch action.Kind {
	case "rename_root":
		if action.Src == "" {
			return nil, fmt.Errorf("剧集目录改名缺少来源路径")
		}
		if err := guard.RenameRoot(action.Src, action.Dst); err != nil {
			return nil, err
		}
		return &UndoEntry{Kind: "root_moved", Path: action.Dst, Src: action.Src}, nil
	case "mkdir":
		if fileExists(action.Dst) {
			return nil, nil
		}
		if err := guard.Mkdir(action.Dst); err != nil {
			return nil, err
		}
		return &UndoEntry{Kind: "dir", Path: action.Dst}, nil
	case "move":
		if action.Src == "" {
			return nil, fmt.Errorf("移动动作缺少来源文件")
		}
		if err := guard.Move(action.Src, action.Dst); err != nil {
			return nil, err
		}
		return &UndoEntry{Kind: "moved", Path: action.Dst, Src: action.Src}, nil
	}
	existed := fileExists(action.Dst)
	var metadata fileMetadata
	var original []byte
	var err error
	if existed {
		metadata, err = captureMetadata(action.Dst)
		if err != nil {
			return nil, err
		}
		original, err = guard.ReadBytes(action.Dst)
		if err != nil {
			return nil, err
		}
	}
	switch action.Kind {
	case "write", "write_bytes":
		if err := guard.WriteBytes(action.Dst, action.Data); err != nil {
			return nil, err
		}
	case "delete":
		if !existed {
			return nil, nil
		}
		if err := guard.Unlink(action.Dst); err != nil {
			return nil, err
		}
		return &UndoEntry{Kind: "deleted", Path: action.Dst, OriginalBytes: original, Mode: metadata.mode, AtimeNS: metadata.atime, MtimeNS: metadata.mtime}, nil
	default:
		return nil, fmt.Errorf("未知动作类型：%s", action.Kind)
	}
	if existed {
		return &UndoEntry{Kind: "overwritten", Path: action.Dst, OriginalBytes: original, Mode: metadata.mode, AtimeNS: metadata.atime, MtimeNS: metadata.mtime}, nil
	}
	return &UndoEntry{Kind: "created", Path: action.Dst}, nil
}

type actionResult struct {
	action *Action
	entry  *UndoEntry
	err    error
}

func (e *Engine) RunActions(ctx context.Context, name string, album *Album, actions []*Action, log LogFunc, progress ProgressFunc) JobSummary {
	guard, err := NewWriteGuard(album.Root, album.writableFiles, album.allowedDirs, album.mediaPaths, album.renamePairs)
	if err != nil {
		return JobSummary{Failed: len(actions), Skipped: 0, Messages: []string{err.Error()}, Root: album.Root}
	}
	total := max(1, len(actions))
	summary := JobSummary{Root: album.Root}
	var collected []*UndoEntry
	if log != nil {
		log(fmt.Sprintf("开始%s：%d 条动作；仅按白名单移动和受控改名，不修改视频/图片字节、不覆盖已有文件", name, len(actions)))
	}
	if progress != nil {
		progress(0, total, "开始"+name)
	}
	phases := map[int]bool{}
	for _, action := range actions {
		phases[action.Phase] = true
	}
	var orderedPhases []int
	for phase := range phases {
		orderedPhases = append(orderedPhases, phase)
	}
	sort.Ints(orderedPhases)
	failedGroups := map[string]bool{}
	skippedDuringRun := 0
	abort := false
	for _, phase := range orderedPhases {
		if ctx.Err() != nil {
			summary.Cancelled = true
			break
		}
		var candidates []*Action
		for _, action := range actions {
			if action.Phase != phase {
				continue
			}
			if action.Group != "" && failedGroups[action.Group] {
				skippedDuringRun++
				message := action.Desc + "：同条目已有动作失败，已跳过后续处理"
				summary.Messages = append(summary.Messages, message)
				if log != nil {
					log("跳过：" + message)
				}
			} else {
				candidates = append(candidates, action)
			}
		}
		if len(candidates) == 0 {
			continue
		}
		results := make(chan actionResult, len(candidates))
		semaphore := make(chan struct{}, DefaultThreads())
		var wait sync.WaitGroup
		for _, action := range candidates {
			wait.Add(1)
			go func(action *Action) {
				defer wait.Done()
				semaphore <- struct{}{}
				defer func() { <-semaphore }()
				entry, applyErr := applyAction(action, guard)
				results <- actionResult{action: action, entry: entry, err: applyErr}
			}(action)
		}
		wait.Wait()
		close(results)
		for result := range results {
			action := result.action
			if result.err != nil {
				summary.Failed++
				if action.Group != "" {
					failedGroups[action.Group] = true
				}
				if action.Kind == "rename_root" {
					abort = true
				}
				summary.Messages = append(summary.Messages, action.Desc+"："+result.err.Error())
				if log != nil {
					log(fmt.Sprintf("失败：%s -> %v", action.Desc, result.err))
				}
			} else {
				if result.entry != nil {
					collected = append(collected, result.entry)
				}
				if action.Kind == "rename_root" {
					album.Root = action.Dst
				}
				summary.OK++
			}
			processed := summary.OK + summary.Failed + skippedDuringRun
			if progress != nil {
				progress(processed, total, fmt.Sprintf("%s进度 %d/%d", name, processed, total))
			}
		}
		if abort {
			if log != nil {
				log("剧集目录改名失败，已跳过后续所有写盘动作")
			}
			break
		}
	}
	for _, entry := range collected {
		entry.Root = album.Root
		entry.Writable = album.writableFiles
		entry.Dirs = album.allowedDirs
		entry.Media = album.mediaPaths
		entry.Renames = album.renamePairs
	}
	e.appendUndo(collected)
	summary.Skipped = len(actions) - summary.OK - summary.Failed
	summary.Root = album.Root
	if log != nil {
		log(fmt.Sprintf("%s结束：成功 %d，失败 %d", name, summary.OK, summary.Failed))
	}
	return summary
}

func (e *Engine) DeleteNFOs(ctx context.Context, album *Album, paths []string, log LogFunc, progress ProgressFunc) JobSummary {
	if album.writableFiles == nil {
		buildWhitelists(album)
	}
	unique := map[string]string{}
	for _, path := range paths {
		key := pathKey(path)
		if _, found := album.writableFiles[key]; found && isFile(path) {
			unique[key] = path
		}
	}
	rejected := len(paths) - len(unique)
	var actions []*Action
	for _, path := range unique {
		actions = append(actions, &Action{Kind: "delete", Dst: path, Enabled: true, Desc: "删除单集 NFO：" + filepath.Base(path)})
	}
	sortActions(actions)
	summary := e.RunActions(ctx, "删除 NFO", album, actions, log, progress)
	summary.Skipped += rejected
	return summary
}

func (e *Engine) Undo(ctx context.Context, log LogFunc, progress ProgressFunc) JobSummary {
	e.mutex.Lock()
	if len(e.undo) == 0 {
		e.mutex.Unlock()
		return JobSummary{Messages: []string{"没有可撤销的本次操作"}}
	}
	batch := e.undo[len(e.undo)-1]
	e.mutex.Unlock()
	entries := make([]*UndoEntry, len(batch))
	for index := range batch {
		entries[len(batch)-1-index] = batch[index]
	}
	var remaining []*UndoEntry
	summary := JobSummary{}
	for index, entry := range entries {
		if ctx.Err() != nil {
			remaining = append(remaining, entries[index:]...)
			summary.Cancelled = true
			break
		}
		err := func() error {
			if entry.Root == "" {
				return fmt.Errorf("撤销记录缺少专辑路径")
			}
			guard, err := NewWriteGuard(entry.Root, entry.Writable, entry.Dirs, entry.Media, entry.Renames)
			if err != nil {
				return err
			}
			switch entry.Kind {
			case "created":
				if err := guard.Unlink(entry.Path); err != nil {
					return err
				}
			case "overwritten", "deleted":
				if err := guard.WriteBytes(entry.Path, entry.OriginalBytes); err != nil {
					return err
				}
			case "moved":
				if err := guard.Move(entry.Path, entry.Src); err != nil {
					return err
				}
			case "root_moved":
				if len(remaining) > 0 {
					return fmt.Errorf("仍有目录内文件未恢复，暂不改回剧集根目录名")
				}
				if err := guard.RenameRoot(entry.Path, entry.Src); err != nil {
					return err
				}
				summary.Root = entry.Src
			case "dir":
				if err := guard.RmdirIfEmpty(entry.Path); err != nil {
					return err
				}
			default:
				return fmt.Errorf("未知撤销类型：%s", entry.Kind)
			}
			if err := verifyUndo(entry, guard); err != nil {
				return err
			}
			if entry.Kind == "overwritten" || entry.Kind == "deleted" {
				return restoreMetadata(entry.Path, entry)
			}
			return nil
		}()
		if err != nil {
			remaining = append(remaining, entry)
			summary.Failed++
			summary.Messages = append(summary.Messages, filepath.Base(entry.Path)+"："+err.Error())
			if log != nil {
				log(fmt.Sprintf("撤销失败：%s -> %v", entry.Path, err))
			}
		} else {
			summary.OK++
		}
		if progress != nil {
			progress(index+1, len(entries), fmt.Sprintf("撤销进度 %d/%d", index+1, len(entries)))
		}
	}
	e.mutex.Lock()
	if len(remaining) > 0 {
		batch = make([]*UndoEntry, len(remaining))
		for index := range remaining {
			batch[len(remaining)-1-index] = remaining[index]
		}
		e.undo[len(e.undo)-1] = batch
	} else {
		e.undo = e.undo[:len(e.undo)-1]
	}
	e.mutex.Unlock()
	message := fmt.Sprintf("撤销完成：成功 %d，失败 %d", summary.OK, summary.Failed)
	if summary.Cancelled {
		message += "，已中止"
	}
	if log != nil {
		log(message)
	}
	return summary
}
