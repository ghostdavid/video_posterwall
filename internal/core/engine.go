package core

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"sync"
)

type LogFunc func(message string)

type Engine struct{}

func applyAction(action *Action, guard *WriteGuard) error {
	switch action.Kind {
	case "rename_root":
		if action.Src == "" {
			return fmt.Errorf("剧集目录改名缺少来源路径")
		}
		return guard.RenameRoot(action.Src, action.Dst)
	case "mkdir":
		if isDir(action.Dst) {
			return nil
		}
		if fileExists(action.Dst) {
			return fmt.Errorf("目录目标已被文件占用：%s", action.Dst)
		}
		return guard.Mkdir(action.Dst)
	case "move":
		if action.Src == "" {
			return fmt.Errorf("移动动作缺少来源文件")
		}
		return guard.Move(action.Src, action.Dst)
	}
	switch action.Kind {
	case "write", "write_bytes":
		return guard.WriteBytes(action.Dst, action.Data)
	case "delete":
		return guard.Unlink(action.Dst)
	default:
		return fmt.Errorf("未知动作类型：%s", action.Kind)
	}
}

type actionResult struct {
	action    *Action
	err       error
	cancelled bool
	newWrite  bool
}

func rollbackFailedGroups(failedGroups map[string]bool, newWrites, completedMoves map[string][]*Action, guard *WriteGuard, summary *JobSummary, log LogFunc) {
	for group := range failedGroups {
		for _, action := range newWrites[group] {
			if !fileExists(action.Dst) {
				continue
			}
			payload, err := guard.ReadBytes(action.Dst)
			if err == nil && !bytes.Equal(payload, action.Data) {
				err = fmt.Errorf("文件已被外部修改，未自动删除")
			}
			if err == nil {
				err = guard.Unlink(action.Dst)
			}
			if err != nil {
				summary.Failed++
				message := "清理失败条目新建 NFO 失败：" + action.Dst + "：" + err.Error()
				summary.Messages = append(summary.Messages, message)
				if log != nil {
					log(message)
				}
			}
		}
		moves := completedMoves[group]
		for index := len(moves) - 1; index >= 0; index-- {
			action := moves[index]
			if err := guard.Move(action.Dst, action.Src); err != nil {
				summary.Failed++
				message := "失败条目回退失败：" + action.Dst + " -> " + action.Src + "：" + err.Error()
				summary.Messages = append(summary.Messages, message)
				if log != nil {
					log(message)
				}
				continue
			}
			if log != nil {
				log("条目处理失败，已移回原始位置：" + action.Src)
			}
		}
	}
}

func (e *Engine) RunGeneration(ctx context.Context, album *Album, actions []*Action, threads int, log LogFunc, progress ProgressFunc) JobSummary {
	for _, action := range actions {
		if action == nil || !action.Enabled {
			return JobSummary{Failed: max(1, len(actions)), Messages: []string{"生成计划包含禁用动作，已阻止整批写盘"}, Root: album.Root}
		}
	}
	if err := SaveRecoverySnapshot(album, actions); err != nil {
		return JobSummary{Failed: max(1, len(actions)), Messages: []string{"保存原始目录结构配置失败：" + err.Error()}, Root: album.Root}
	}
	if log != nil {
		log("原始目录结构、文件命名和受影响的 NFO/封面数据已保存到 " + filepath.Join(album.Root, RecoveryFileName))
	}
	return e.RunActions(ctx, "生成", album, actions, threads, log, progress)
}

func (e *Engine) RunActions(ctx context.Context, name string, album *Album, actions []*Action, threads int, log LogFunc, progress ProgressFunc) JobSummary {
	for _, action := range actions {
		if action == nil || !action.Enabled {
			return JobSummary{Failed: max(1, len(actions)), Messages: []string{name + "计划包含禁用动作，已阻止整批写盘"}, Root: album.Root}
		}
	}
	guard, err := NewWriteGuard(album.Root, album.writableFiles, album.allowedDirs, album.mediaPaths, album.renamePairs)
	if err != nil {
		return JobSummary{Failed: len(actions), Messages: []string{err.Error()}, Root: album.Root}
	}
	total := max(1, len(actions))
	summary := JobSummary{Root: album.Root}
	if log != nil {
		log(fmt.Sprintf("开始%s：%d 条动作，%d 线程；仅按白名单移动和受控改名，不修改视频/图片字节、不覆盖已有文件", name, len(actions), NormalizeThreads(threads)))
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
	newWrites := map[string][]*Action{}
	completedMoves := map[string][]*Action{}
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
			if ctx.Err() != nil {
				summary.Cancelled = true
				break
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
			if summary.Cancelled {
				break
			}
			continue
		}
		results := make(chan actionResult, len(candidates))
		semaphore := make(chan struct{}, NormalizeThreads(threads))
		var wait sync.WaitGroup
		for _, action := range candidates {
			wait.Add(1)
			go func(action *Action) {
				defer wait.Done()
				select {
				case semaphore <- struct{}{}:
					defer func() { <-semaphore }()
				case <-ctx.Done():
					results <- actionResult{action: action, cancelled: true}
					return
				}
				if ctx.Err() != nil {
					results <- actionResult{action: action, cancelled: true}
					return
				}
				newWrite := action.Group != "" && (action.Kind == "write" || action.Kind == "write_bytes") && !fileExists(action.Dst)
				results <- actionResult{action: action, err: applyAction(action, guard), newWrite: newWrite}
			}(action)
		}
		wait.Wait()
		close(results)
		for result := range results {
			action := result.action
			if result.cancelled {
				skippedDuringRun++
			} else if result.err != nil {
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
				if action.Kind == "rename_root" {
					album.Root = action.Dst
				}
				if action.Group != "" {
					if result.newWrite {
						newWrites[action.Group] = append(newWrites[action.Group], action)
					}
					if action.Kind == "move" {
						completedMoves[action.Group] = append(completedMoves[action.Group], action)
					}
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
		if ctx.Err() != nil {
			summary.Cancelled = true
			break
		}
	}
	summary.Skipped = len(actions) - summary.OK - summary.Failed
	rollbackFailedGroups(failedGroups, newWrites, completedMoves, guard, &summary, log)
	summary.Root = album.Root
	if log != nil {
		log(fmt.Sprintf("%s结束：成功 %d，失败 %d", name, summary.OK, summary.Failed))
	}
	return summary
}

func (e *Engine) DeleteNFOs(ctx context.Context, album *Album, paths []string, threads int, log LogFunc, progress ProgressFunc) JobSummary {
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
	summary := e.RunActions(ctx, "删除 NFO", album, actions, threads, log, progress)
	summary.Skipped += rejected
	return summary
}
