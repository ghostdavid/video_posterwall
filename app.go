package main

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"video_posterwall_go/internal/core"
)

type JobState struct {
	Busy       bool             `json:"busy"`
	Kind       string           `json:"kind"`
	Message    string           `json:"message"`
	Done       int              `json:"done"`
	Total      int              `json:"total"`
	Error      string           `json:"error"`
	Summary    *core.JobSummary `json:"summary"`
	Completion int              `json:"completion"`
}

type Snapshot struct {
	Album    *core.Album   `json:"album"`
	Settings core.Settings `json:"settings"`
	Job      JobState      `json:"job"`
	Logs     []string      `json:"logs"`
	Author   string        `json:"author"`
}

type layoutItem struct {
	identity         string
	fallbackIdentity string
	season           int
}

type App struct {
	mutex       sync.RWMutex
	album       *core.Album
	settings    core.Settings
	job         JobState
	logs        []string
	cancel      context.CancelFunc
	engine      core.Engine
	changes     chan struct{}
	cleanupPlan *core.RecoveryCleanupPlan
}

func NewApp() *App {
	return &App{
		settings: core.Settings{Backend: "cpu", SeasonCount: 1, SeasonPosters: map[int]string{}},
		changes:  make(chan struct{}, 1),
	}
}

func (a *App) startup() {
	a.log("就绪。请先选择视频专辑文件夹，或直接输入路径后重新载入。")
	a.log("剧集名规则：【【aa】】 → aa；【bb】【cc】 → bb；【剧集名】1080P → 剧集名")
}

func (a *App) notify() {
	select {
	case a.changes <- struct{}{}:
	default:
	}
}

func (a *App) log(message string) {
	a.mutex.Lock()
	a.logs = append(a.logs, "["+time.Now().Format("15:04:05")+"] "+message)
	if len(a.logs) > 3000 {
		a.logs = append([]string(nil), a.logs[len(a.logs)-3000:]...)
	}
	a.mutex.Unlock()
	a.notify()
}

func (a *App) Log(message string) { a.log(message) }

func (a *App) progress(done, total int, message string) {
	a.mutex.Lock()
	a.job.Done, a.job.Total, a.job.Message = done, max(1, total), message
	a.mutex.Unlock()
	a.notify()
}

func (a *App) Snapshot() Snapshot {
	a.mutex.RLock()
	snapshot := Snapshot{
		Settings: a.settings, Job: a.job, Logs: append([]string(nil), a.logs...),
		Author: strings.TrimSpace(localAuthor),
	}
	if !a.job.Busy {
		snapshot.Album = a.album
	}
	a.mutex.RUnlock()
	return snapshot
}

func (a *App) IsBusy() bool {
	a.mutex.RLock()
	defer a.mutex.RUnlock()
	return a.job.Busy
}

func (a *App) startJob(kind string, work func(context.Context) error) error {
	a.mutex.Lock()
	if a.job.Busy {
		a.mutex.Unlock()
		return fmt.Errorf("已有任务在执行，请等待完成或先停止")
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.job.Kind = kind
	a.job.Busy = true
	a.job.Done, a.job.Total = 0, 1
	a.job.Message = "开始" + kind
	a.job.Error = ""
	a.job.Summary = nil
	a.mutex.Unlock()
	a.notify()
	go func() {
		err := func() (err error) {
			defer func() {
				if recovered := recover(); recovered != nil {
					err = fmt.Errorf("内部错误：%v", recovered)
				}
			}()
			return work(ctx)
		}()
		a.mutex.Lock()
		a.job.Busy = false
		a.job.Completion++
		if ctx.Err() != nil {
			a.job.Message = kind + "已停止"
		} else if err != nil {
			a.job.Error = err.Error()
			a.job.Message = kind + "失败"
		} else if a.job.Summary == nil {
			a.job.Message = kind + "完成"
		}
		a.cancel = nil
		a.mutex.Unlock()
		a.notify()
		if err != nil {
			a.log(kind + "失败：" + err.Error())
		}
	}()
	return nil
}

func (a *App) Cancel() {
	a.mutex.Lock()
	cancel := a.cancel
	busy := a.job.Busy
	a.mutex.Unlock()
	if busy && cancel != nil {
		cancel()
		a.log("已请求停止，正在结束当前批次……")
	}
}

func fallbackLayoutIdentity(episode *core.Episode) string {
	if episode.OriginalVideoName != "" {
		return "name:" + strings.ToLower(episode.OriginalVideoName) + "|dir:" + episode.SourceKey
	}
	if episode.Video != nil {
		return "path:" + strings.ToLower(filepath.Clean(episode.Video.Path))
	}
	return ""
}

func captureLayout(album *core.Album) []layoutItem {
	if album == nil {
		return nil
	}
	result := make([]layoutItem, 0, len(album.Episodes))
	for _, episode := range album.Episodes {
		result = append(result, layoutItem{identity: episode.Identity(), fallbackIdentity: fallbackLayoutIdentity(episode), season: episode.Season})
	}
	return result
}

func restoreLayout(album *core.Album, layout []layoutItem, seasonCount int) {
	if album == nil || len(layout) == 0 {
		return
	}
	order := map[string]int{}
	seasons := map[string]int{}
	for index, item := range layout {
		for _, key := range []string{item.identity, item.fallbackIdentity} {
			if key == "" {
				continue
			}
			if _, found := order[key]; !found {
				order[key] = index
			}
			if _, found := seasons[key]; !found {
				seasons[key] = item.season
			}
		}
	}
	orders := map[*core.Episode]int{}
	for _, episode := range album.Episodes {
		identity := episode.Identity()
		fallback := fallbackLayoutIdentity(episode)
		episodeOrder := 1 << 30
		if index, found := order[identity]; found {
			episodeOrder = index
		} else if index, found := order[fallback]; found {
			episodeOrder = index
		}
		if episode.Season != 0 {
			if season, found := seasons[identity]; found {
				episode.Season = min(max(0, season), seasonCount)
			} else if season, found := seasons[fallback]; found {
				episode.Season = min(max(0, season), seasonCount)
			}
		}
		orders[episode] = episodeOrder
	}
	sort.SliceStable(album.Episodes, func(i, j int) bool {
		left, right := album.Episodes[i], album.Episodes[j]
		if left.Season != right.Season {
			return left.Season < right.Season
		}
		if orders[left] != orders[right] {
			return orders[left] < orders[right]
		}
		return left.Order < right.Order
	})
	for index, episode := range album.Episodes {
		episode.Order = index
	}
}

func posterIdentity(album *core.Album, path string) string {
	if album == nil || path == "" {
		return ""
	}
	for _, episode := range album.Episodes {
		if episode.Cover != nil && strings.EqualFold(filepath.Clean(episode.Cover.Path), filepath.Clean(path)) {
			return episode.Identity()
		}
	}
	return ""
}

func fixPosterSources(old, current *core.Album, settings *core.Settings) {
	if old == nil || current == nil {
		return
	}
	byIdentity := map[string]string{}
	byName := map[string]string{}
	for _, episode := range current.Episodes {
		if episode.Cover == nil {
			continue
		}
		byIdentity[episode.Identity()] = episode.Cover.Path
		name := strings.ToLower(filepath.Base(episode.Cover.Path))
		if _, found := byName[name]; !found {
			byName[name] = episode.Cover.Path
		}
	}
	identity := posterIdentity(old, settings.PosterSource)
	if replacement := byIdentity[identity]; replacement != "" {
		settings.PosterSource = replacement
	} else if settings.PosterSource != "" {
		if replacement := byName[strings.ToLower(filepath.Base(settings.PosterSource))]; replacement != "" {
			settings.PosterSource = replacement
		}
	}
	for number, source := range settings.SeasonPosters {
		identity := posterIdentity(old, source)
		if replacement := byIdentity[identity]; replacement != "" {
			settings.SeasonPosters[number] = replacement
		} else if replacement := byName[strings.ToLower(filepath.Base(source))]; replacement != "" {
			settings.SeasonPosters[number] = replacement
		}
	}
}

func (a *App) Load(root string, settings core.Settings, reset bool) error {
	if reset {
		settings.ShowNameSet = false
		settings.PosterSource = ""
		settings.PosterRemove = false
		settings.SeasonPosters = map[int]string{}
		settings.SeasonPosterRemove = nil
	} else if settings.ShowNameSet {
		name, err := core.ValidateShowName(settings.ShowName)
		if err != nil {
			return err
		}
		settings.ShowName = name
	}
	settings.SeasonCount = min(99, max(1, settings.SeasonCount))
	return a.startJob("扫描", func(ctx context.Context) error {
		a.mutex.Lock()
		a.cleanupPlan = nil
		old := a.album
		if reset {
			old = nil
		}
		layout := captureLayout(old)
		a.album = nil
		a.settings = settings
		a.mutex.Unlock()
		a.log(fmt.Sprintf("开始扫描：%s", root))
		album, err := core.ScanAlbum(root, settings)
		if err != nil {
			return err
		}
		core.AnalyzeAlbum(ctx, album, settings.Backend, settings.Threads, a.progress)
		if ctx.Err() != nil {
			return nil
		}
		restoreLayout(album, layout, album.SeasonCount)
		settings.SeasonCount = album.SeasonCount
		fixPosterSources(old, album, &settings)
		a.log(fmt.Sprintf("识别到 %d 个条目、%d 张配对封面、%d 张孤立图片；剧集名：%s；设定 %d 季；关联 ID：%s", len(album.Episodes), album.CoverCount(), len(album.OrphanImages), album.ShowName, album.SeasonCount, firstValue(album.SeriesID, "首次生成时确定")))
		for _, warning := range album.Warnings {
			a.log("[提示] " + warning)
		}
		if _, err := core.BuildPlan(album, settings); err != nil {
			a.log("生成设置暂不可用：" + err.Error())
		} else {
			a.logNamingReport(album)
		}
		a.mutex.Lock()
		a.album = album
		a.settings = settings
		a.mutex.Unlock()
		return nil
	})
}

func firstValue(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func (a *App) logNamingReport(album *core.Album) {
	standard := 0
	fallback := 0
	unassigned := 0
	for _, episode := range album.Episodes {
		if episode.Season <= 0 {
			unassigned++
			if episode.StorageNote != "" {
				a.log(fmt.Sprintf("[命名兼容] %s -> %s；原因：%s", episode.Video.Name(), filepath.Join(episode.SeasonDir, firstValue(episode.StorageVideoName, core.BaseVideoName(episode))), episode.StorageNote))
			}
			continue
		}
		videoName, _, _, note, err := core.EpisodeStorageNames(episode, album.ShowName)
		if err != nil {
			a.log("命名检查失败：" + episode.Video.Name() + "：" + err.Error())
			continue
		}
		if note == "" {
			standard++
			continue
		}
		fallback++
		a.log(fmt.Sprintf("[命名兼容] %s -> %s；原因：%s", episode.Video.Name(), filepath.Join(episode.SeasonDir, videoName), note))
	}
	if unassigned > 0 {
		a.log(fmt.Sprintf("命名检查：%d 个根目录条目未分配季，按规则使用清理或截断后的文件名且不生成单集 NFO", unassigned))
	}
	if fallback == 0 && standard > 0 {
		a.log(fmt.Sprintf("命名检查通过：%d 个待整理条目均使用“SxxEyy.原始文件名”格式", standard))
	} else if fallback > 0 {
		a.log(fmt.Sprintf("命名检查完成：%d 个条目使用标准格式，%d 个条目因上述原因使用长文件名兼容格式", standard, fallback))
	}
}

func (a *App) applySettingsLocked(settings core.Settings) {
	settings.SeasonCount = min(99, max(1, settings.SeasonCount))
	if a.album != nil && a.album.SeasonCount != settings.SeasonCount {
		for _, episode := range a.album.Episodes {
			episode.Season = min(episode.Season, settings.SeasonCount)
		}
		sort.SliceStable(a.album.Episodes, func(i, j int) bool {
			if a.album.Episodes[i].Season != a.album.Episodes[j].Season {
				return a.album.Episodes[i].Season < a.album.Episodes[j].Season
			}
			return a.album.Episodes[i].Order < a.album.Episodes[j].Order
		})
		for index, episode := range a.album.Episodes {
			episode.Order = index
		}
	}
	if settings.SeasonPosters == nil {
		settings.SeasonPosters = map[int]string{}
	}
	a.settings = settings
}

func (a *App) Preview(settings core.Settings) error {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if a.job.Busy {
		return fmt.Errorf("任务执行中，无法更新计划")
	}
	if a.album == nil {
		return fmt.Errorf("请先选择并扫描视频专辑文件夹")
	}
	a.applySettingsLocked(settings)
	_, err := core.BuildPlan(a.album, a.settings)
	return err
}

func (a *App) Generate(settings core.Settings) error {
	a.mutex.Lock()
	if a.job.Busy {
		a.mutex.Unlock()
		return fmt.Errorf("已有任务在执行")
	}
	if a.album == nil {
		a.mutex.Unlock()
		return fmt.Errorf("请先扫描专辑")
	}
	a.applySettingsLocked(settings)
	album := a.album
	plan, err := core.BuildPlan(album, settings)
	a.mutex.Unlock()
	if err != nil {
		return err
	}
	return a.startJob("生成", func(ctx context.Context) error {
		a.logNamingReport(album)
		summary := a.engine.RunGeneration(ctx, album, plan, settings.Threads, a.log, a.progress)
		a.mutex.Lock()
		a.job.Summary = &summary
		a.job.Message = fmt.Sprintf("成功 %d 条，失败 %d 条，跳过 %d 条", summary.OK, summary.Failed, summary.Skipped)
		a.mutex.Unlock()
		return nil
	})
}

func (a *App) RestoreOriginal() error {
	a.mutex.Lock()
	if a.job.Busy {
		a.mutex.Unlock()
		return fmt.Errorf("已有任务在执行")
	}
	if a.album == nil {
		a.mutex.Unlock()
		return fmt.Errorf("请先扫描专辑")
	}
	root := a.album.Root
	a.mutex.Unlock()
	if !fileExists(filepath.Join(root, core.RecoveryFileName)) {
		return fmt.Errorf("当前专辑没有生成前保存的原始目录结构配置")
	}
	return a.startJob("恢复原始目录结构", func(ctx context.Context) error {
		summary := a.engine.RestoreOriginal(ctx, root, a.log, a.progress)
		a.mutex.Lock()
		a.job.Summary = &summary
		a.job.Message = fmt.Sprintf("成功 %d 条，失败 %d 条，跳过 %d 条", summary.OK, summary.Failed, summary.Skipped)
		a.mutex.Unlock()
		return nil
	})
}

func (a *App) PrepareCleanup() error {
	a.mutex.RLock()
	album := a.album
	a.mutex.RUnlock()
	if album == nil {
		return fmt.Errorf("请先扫描专辑")
	}
	root := album.Root
	return a.startJob("检查无效记录", func(ctx context.Context) error {
		plan, err := core.PrepareStaleRecovery(root)
		if err != nil {
			return err
		}
		items := plan.Items()
		messages := make([]string, 0, len(items))
		for _, item := range items {
			messages = append(messages, fmt.Sprintf("[%s] %s（%s）", item.Kind, item.Path, item.Reason))
		}
		report := plan.Report()
		message := fmt.Sprintf("发现 %d 项待清理内容：孤立 NFO %d 个、恢复文件记录 %d 条、恢复动作记录 %d 条", len(items), report.RemovedNFOs, report.RemovedFiles, report.RemovedChanges)
		a.mutex.Lock()
		a.cleanupPlan = plan
		a.job.Summary = &core.JobSummary{OK: len(items), Root: root, Messages: messages}
		a.job.Message = message
		a.mutex.Unlock()
		for _, message := range messages {
			a.log("待清理：" + message)
		}
		return nil
	})
}

func (a *App) ApplyCleanup() error {
	a.mutex.RLock()
	album := a.album
	plan := a.cleanupPlan
	a.mutex.RUnlock()
	if album == nil || plan == nil {
		return fmt.Errorf("请先检查无效记录并查看待清理清单")
	}
	root := album.Root
	if !strings.EqualFold(filepath.Clean(root), filepath.Clean(plan.Root)) {
		return fmt.Errorf("专辑已切换，请重新检查无效记录")
	}
	return a.startJob("清理无效记录", func(ctx context.Context) error {
		report, err := plan.Apply()
		if err != nil {
			return err
		}
		removed := report.RemovedFiles + report.RemovedChanges + report.RemovedNFOs
		message := fmt.Sprintf("已清理 %d 项无效内容（含 %d 个孤立 NFO），保留 %d 条有效或可恢复记录", removed, report.RemovedNFOs, report.Retained)
		a.mutex.Lock()
		a.cleanupPlan = nil
		a.job.Summary = &core.JobSummary{OK: removed, Root: root}
		a.job.Message = message
		a.mutex.Unlock()
		a.log(message)
		return nil
	})
}

func (a *App) DeleteNFOs(paths []string, threads int) error {
	a.mutex.RLock()
	album := a.album
	a.mutex.RUnlock()
	if album == nil {
		return fmt.Errorf("请先扫描专辑")
	}
	if len(paths) == 0 {
		return fmt.Errorf("请先选择要处理的子视频")
	}
	return a.startJob("删除 NFO", func(ctx context.Context) error {
		summary := a.engine.DeleteNFOs(ctx, album, paths, threads, a.log, a.progress)
		a.mutex.Lock()
		a.job.Summary = &summary
		a.job.Message = fmt.Sprintf("删除完成：成功 %d，失败 %d，跳过 %d", summary.OK, summary.Failed, summary.Skipped)
		a.mutex.Unlock()
		return nil
	})
}

func (a *App) ChangeSeason(identity string, season int) error {
	_, err := a.ChangeSeasons([]string{identity}, season)
	return err
}

func (a *App) ChangeSeasons(identities []string, season int) (int, error) {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if a.job.Busy || a.album == nil {
		return 0, fmt.Errorf("当前无法调整季")
	}
	season = min(max(0, season), a.settings.SeasonCount)
	selected := make(map[string]bool, len(identities)*2)
	for _, identity := range identities {
		if identity != "" {
			selected[identity] = true
		}
	}
	matched := 0
	moving := []*core.Episode{}
	remaining := make([]*core.Episode, 0, len(a.album.Episodes))
	for _, episode := range a.album.Episodes {
		if !selected[episode.Key] && !selected[episode.Identity()] {
			remaining = append(remaining, episode)
			continue
		}
		matched++
		if episode.Season == season {
			remaining = append(remaining, episode)
			continue
		}
		episode.Season = season
		moving = append(moving, episode)
	}
	if matched == 0 || len(moving) == 0 {
		return matched, nil
	}
	insertAt := len(remaining)
	for position, episode := range remaining {
		if episode.Season > season {
			insertAt = position
			break
		}
	}
	episodes := make([]*core.Episode, 0, len(a.album.Episodes))
	episodes = append(episodes, remaining[:insertAt]...)
	episodes = append(episodes, moving...)
	episodes = append(episodes, remaining[insertAt:]...)
	a.album.Episodes = episodes
	for position, episode := range a.album.Episodes {
		episode.Order = position
	}
	_, err := core.BuildPlan(a.album, a.settings)
	return matched, err
}

func (a *App) MoveEpisode(identity string, delta int) error {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if a.job.Busy || a.album == nil {
		return fmt.Errorf("当前无法调整顺序")
	}
	for index, episode := range a.album.Episodes {
		if episode.Key != identity && episode.Identity() != identity {
			continue
		}
		target := index + delta
		if target < 0 || target >= len(a.album.Episodes) {
			return nil
		}
		if a.album.Episodes[target].Season != episode.Season {
			return fmt.Errorf("只能在同一季内调整顺序")
		}
		a.album.Episodes[index], a.album.Episodes[target] = a.album.Episodes[target], a.album.Episodes[index]
		for position, item := range a.album.Episodes {
			item.Order = position
		}
		_, err := core.BuildPlan(a.album, a.settings)
		return err
	}
	return fmt.Errorf("未找到要调整的单集")
}

func (a *App) EffectiveSeasonPoster(number int) string {
	a.mutex.RLock()
	defer a.mutex.RUnlock()
	if a.album == nil || number < 1 || number > a.album.SeasonCount {
		return ""
	}
	return core.EffectiveSeasonPoster(a.album, a.settings, number)
}
