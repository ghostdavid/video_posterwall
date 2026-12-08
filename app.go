package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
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
	CanUndo  bool          `json:"can_undo"`
	Author   string        `json:"author"`
}

type layoutItem struct {
	identity string
	season   int
}

type App struct {
	ctx      context.Context
	mutex    sync.RWMutex
	album    *core.Album
	settings core.Settings
	job      JobState
	logs     []string
	cancel   context.CancelFunc
	engine   core.Engine
}

func NewApp() *App {
	return &App{settings: core.Settings{Backend: "auto", SeasonCount: 1, SeasonPosters: map[int]string{}}}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.log("就绪。请先选择视频专辑文件夹，或直接输入路径后重新载入。")
	a.log("剧集名规则：【【aa】】 → aa；【bb】【cc】 → bb；【剧集名】1080P → 剧集名")
}

func (a *App) log(message string) {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	a.logs = append(a.logs, "["+time.Now().Format("15:04:05")+"] "+message)
	if len(a.logs) > 3000 {
		a.logs = append([]string(nil), a.logs[len(a.logs)-3000:]...)
	}
}

func (a *App) Log(message string) { a.log(message) }

func (a *App) progress(done, total int, message string) {
	a.mutex.Lock()
	a.job.Done, a.job.Total, a.job.Message = done, max(1, total), message
	a.mutex.Unlock()
}

func (a *App) Snapshot() Snapshot {
	a.mutex.RLock()
	snapshot := Snapshot{
		Settings: a.settings, Job: a.job, Logs: append([]string(nil), a.logs...),
		CanUndo: a.engine.CanUndo(), Author: strings.TrimSpace(localAuthor),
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

func captureLayout(album *core.Album) []layoutItem {
	if album == nil {
		return nil
	}
	result := make([]layoutItem, 0, len(album.Episodes))
	for _, episode := range album.Episodes {
		result = append(result, layoutItem{identity: episode.Identity(), season: episode.Season})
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
		if _, found := order[item.identity]; !found {
			order[item.identity] = index
		}
		if _, found := seasons[item.identity]; !found {
			seasons[item.identity] = item.season
		}
	}
	for _, episode := range album.Episodes {
		if season, found := seasons[episode.Identity()]; found {
			episode.Season = min(max(1, season), seasonCount)
		}
	}
	sort.SliceStable(album.Episodes, func(i, j int) bool {
		left, right := album.Episodes[i], album.Episodes[j]
		if left.Season != right.Season {
			return left.Season < right.Season
		}
		leftOrder, leftFound := order[left.Identity()]
		rightOrder, rightFound := order[right.Identity()]
		if !leftFound {
			leftOrder = 1 << 30
		}
		if !rightFound {
			rightOrder = 1 << 30
		}
		if leftOrder != rightOrder {
			return leftOrder < rightOrder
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
		core.AnalyzeAlbum(ctx, album, settings.Backend, a.progress)
		if ctx.Err() != nil {
			return nil
		}
		restoreLayout(album, layout, settings.SeasonCount)
		fixPosterSources(old, album, &settings)
		a.log(fmt.Sprintf("识别到 %d 个条目、%d 张配对封面、%d 张孤立图片；剧集名：%s；设定 %d 季；关联 ID：%s", len(album.Episodes), album.CoverCount(), len(album.OrphanImages), album.ShowName, album.SeasonCount, firstValue(album.SeriesID, "首次生成时确定")))
		for _, warning := range album.Warnings {
			a.log("[提示] " + warning)
		}
		if _, err := core.BuildPlan(album, settings); err != nil {
			a.log("生成设置暂不可用：" + err.Error())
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
		summary := a.engine.RunActions(ctx, "生成", album, plan, a.log, a.progress)
		a.mutex.Lock()
		a.job.Summary = &summary
		a.job.Message = fmt.Sprintf("成功 %d 条，失败 %d 条，跳过 %d 条", summary.OK, summary.Failed, summary.Skipped)
		a.mutex.Unlock()
		return nil
	})
}

func (a *App) ClearPrefixes() error {
	a.mutex.Lock()
	if a.job.Busy {
		a.mutex.Unlock()
		return fmt.Errorf("已有任务在执行")
	}
	if a.album == nil {
		a.mutex.Unlock()
		return fmt.Errorf("请先扫描专辑")
	}
	album := a.album
	plan, err := core.BuildClearPrefixPlan(album)
	a.mutex.Unlock()
	if err != nil {
		return err
	}
	if len(plan) == 0 {
		return fmt.Errorf("当前没有可安全恢复原始文件名的条目")
	}
	return a.startJob("恢复原始文件名", func(ctx context.Context) error {
		summary := a.engine.RunActions(ctx, "恢复原始文件名", album, plan, a.log, a.progress)
		a.mutex.Lock()
		a.job.Summary = &summary
		a.job.Message = fmt.Sprintf("成功 %d 条，失败 %d 条，跳过 %d 条", summary.OK, summary.Failed, summary.Skipped)
		a.mutex.Unlock()
		return nil
	})
}

func (a *App) DeleteNFOs(paths []string) error {
	a.mutex.RLock()
	album := a.album
	a.mutex.RUnlock()
	if album == nil {
		return fmt.Errorf("请先扫描专辑")
	}
	if len(paths) == 0 {
		return fmt.Errorf("请先在第一列勾选要处理的子视频")
	}
	return a.startJob("删除 NFO", func(ctx context.Context) error {
		summary := a.engine.DeleteNFOs(ctx, album, paths, a.log, a.progress)
		a.mutex.Lock()
		a.job.Summary = &summary
		a.job.Message = fmt.Sprintf("删除完成：成功 %d，失败 %d，跳过 %d", summary.OK, summary.Failed, summary.Skipped)
		a.mutex.Unlock()
		return nil
	})
}

func (a *App) Undo() error {
	if !a.engine.CanUndo() {
		return fmt.Errorf("没有可撤销的本次操作")
	}
	return a.startJob("撤销", func(ctx context.Context) error {
		summary := a.engine.Undo(ctx, a.log, a.progress)
		a.mutex.Lock()
		a.job.Summary = &summary
		a.job.Message = fmt.Sprintf("撤销完成：成功 %d，失败 %d", summary.OK, summary.Failed)
		a.mutex.Unlock()
		return nil
	})
}

func (a *App) ChangeSeason(identity string, season int) error {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if a.job.Busy || a.album == nil {
		return fmt.Errorf("当前无法调整季")
	}
	season = min(max(1, season), a.settings.SeasonCount)
	index := -1
	for position, episode := range a.album.Episodes {
		if episode.Key == identity || episode.Identity() == identity {
			index = position
			break
		}
	}
	if index < 0 || a.album.Episodes[index].Season == season {
		return nil
	}
	moving := a.album.Episodes[index]
	a.album.Episodes = append(a.album.Episodes[:index], a.album.Episodes[index+1:]...)
	moving.Season = season
	insertAt := -1
	for position, episode := range a.album.Episodes {
		if episode.Season == season {
			insertAt = position + 1
		}
	}
	if insertAt < 0 {
		insertAt = len(a.album.Episodes)
		for position, episode := range a.album.Episodes {
			if episode.Season > season {
				insertAt = position
				break
			}
		}
	}
	a.album.Episodes = append(a.album.Episodes, nil)
	copy(a.album.Episodes[insertAt+1:], a.album.Episodes[insertAt:])
	a.album.Episodes[insertAt] = moving
	for position, episode := range a.album.Episodes {
		episode.Order = position
	}
	_, err := core.BuildPlan(a.album, a.settings)
	return err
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

func (a *App) ApplyFingerprints(hashes map[string]string, failures map[string]string, gpu bool) error {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if a.job.Busy || a.album == nil {
		return fmt.Errorf("当前无法保存封面指纹")
	}
	for _, episode := range a.album.Episodes {
		episode.Fingerprint = hashes[episode.Key]
		if gpu {
			if failure := failures[episode.Key]; failure != "" {
				episode.Issues = appendUniqueString(episode.Issues, "封面图无法解码："+failure)
			}
		}
	}
	if gpu {
		a.album.BackendLabel = "GPU · WebGL2"
	} else {
		core.ComputeFingerprints(a.album)
		a.album.BackendLabel = "CPU 多线程"
	}
	core.AddDuplicateWarnings(a.album)
	_, err := core.BuildPlan(a.album, a.settings)
	return err
}

func appendUniqueString(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func (a *App) SelectDirectory(current string) (string, error) {
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "选择视频专辑文件夹", DefaultDirectory: current, CanCreateDirectories: false})
}

func (a *App) SelectImage(current string) (string, error) {
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择封面图片", DefaultDirectory: current,
		Filters: []runtime.FileFilter{{DisplayName: "图片文件", Pattern: "*.jpg;*.jpeg;*.jpe;*.jfif;*.png;*.webp;*.bmp;*.gif;*.tif;*.tiff;*.tbn;*.avif;*.heic;*.heif;*.ico"}},
	})
}

func (a *App) EffectiveSeasonPoster(number int) string {
	a.mutex.RLock()
	defer a.mutex.RUnlock()
	if a.album == nil || number < 1 || number > a.album.SeasonCount {
		return ""
	}
	return core.EffectiveSeasonPoster(a.album, a.settings, number)
}

func (a *App) ImageData(path string) (string, error) {
	payload, mime, err := core.ImageData(path)
	if err != nil {
		return "", err
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(payload), nil
}
