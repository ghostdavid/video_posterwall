package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"video_posterwall_go/internal/core"
)

const (
	nativeMainPadding       = 8
	nativeVerticalLayoutMax = 1180
	nativeSplitGap          = 6
	nativeSplitDefault      = 75
	nativeSplitFirstMin     = 440
	nativeSplitSecondMin    = 330
)

type nativeUI struct {
	app    *App
	window *mygo.Window

	root           string
	showName       string
	showNameDirty  bool
	showNameEdited time.Time
	seasonCount    float64
	threadCount    float64
	threadAuto     bool
	settings       core.Settings
	loadedRoot     string
	localStatus    string

	albumCompletion int
	lastCompletion  int
	currentAlbum    *core.Album
	selectedRow     int
	rows            []episodeRow
	checked         map[string]bool
	table           ui.ListState
	detailTable     ui.ListState
	logs            ui.ListState
	tab             int
	splitHorizontal float32
	splitVertical   float32

	seasonChoice       string
	seasonChoiceNumber int
	showAlbumDetail    bool
	albumSelectionKey  string
	detailPreview      previewSlot
	pickerBusy         bool

	dialogQueue        []dialogRequest
	dialog             *dialogRequest
	dialogOpen         bool
	closePromptPending bool
	closeApproved      bool
}

func newNativeUI(app *App) *nativeUI {
	settings := cloneSettings(app.Snapshot().Settings)
	u := &nativeUI{
		app:             app,
		settings:        settings,
		seasonCount:     float64(max(1, settings.SeasonCount)),
		threadCount:     float64(core.NormalizeThreads(settings.Threads)),
		threadAuto:      settings.Threads <= 0,
		selectedRow:     -1,
		albumCompletion: -1,
		checked:         map[string]bool{},
		splitHorizontal: nativeSplitDefault,
		splitVertical:   54,
	}
	u.resetTable()
	u.detailTable.RowHeight = 28
	u.detailTable.VirtualColumns = true
	u.logs.FollowEnd = true
	return u
}

func (u *nativeUI) resetTable() {
	u.selectedRow = -1
	u.table = ui.ListState{
		Selected:       &u.selectedRow,
		KeepAccent:     true,
		VirtualColumns: true,
		RowHeight:      34,
	}
}

func cloneSettings(settings core.Settings) core.Settings {
	settings.SeasonPosters = cloneSeasonPosters(settings.SeasonPosters)
	settings.SeasonPosterRemove = append([]int(nil), settings.SeasonPosterRemove...)
	return settings
}

func cloneSeasonPosters(posters map[int]string) map[int]string {
	result := make(map[int]string, len(posters))
	for number, path := range posters {
		result[number] = path
	}
	return result
}

func (u *nativeUI) busy() bool {
	return u.pickerBusy || u.app.IsBusy()
}

func (u *nativeUI) readSettings(forceShowName bool) core.Settings {
	settings := cloneSettings(u.settings)
	settings.Backend = "cpu"
	settings.Threads = 0
	if !u.threadAuto {
		settings.Threads = core.NormalizeThreads(int(u.threadCount))
	}
	settings.SeasonCount = min(99, max(1, int(u.seasonCount)))
	settings.ShowName = strings.TrimSpace(u.showName)
	settings.ShowNameSet = forceShowName || u.showNameDirty
	if settings.SeasonPosters == nil {
		settings.SeasonPosters = map[int]string{}
	}
	return settings
}

func samePath(left, right string) bool {
	if left == "" || right == "" {
		return left == right
	}
	return strings.EqualFold(filepath.Clean(left), filepath.Clean(right))
}

func (u *nativeUI) syncAlbum(snapshot Snapshot) {
	if snapshot.Album == nil {
		return
	}
	u.albumCompletion = snapshot.Job.Completion
	u.loadedRoot = snapshot.Album.Root
	u.settings = cloneSettings(snapshot.Settings)
	u.root = snapshot.Album.Root
	u.showName = snapshot.Album.ShowName
	u.seasonCount = float64(snapshot.Album.SeasonCount)
	u.threadCount = float64(core.NormalizeThreads(snapshot.Settings.Threads))
	u.threadAuto = snapshot.Settings.Threads <= 0
	u.showNameDirty = false
}

func (u *nativeUI) episodePanelWidth(windowWidth float32) float32 {
	contentWidth := max(0, windowWidth-2*nativeMainPadding)
	if windowWidth < nativeVerticalLayoutMax {
		return contentWidth
	}
	splitWidth := max(0, contentWidth-nativeSplitGap)
	panelWidth := splitWidth * u.splitHorizontal / 100
	if maximum := splitWidth - nativeSplitSecondMin; maximum >= nativeSplitFirstMin {
		panelWidth = min(max(panelWidth, nativeSplitFirstMin), maximum)
	}
	return panelWidth
}

func (u *nativeUI) view(c *ui.Context) {
	setNativeTheme(c)
	snapshot := u.app.Snapshot()
	if snapshot.Album != nil && u.albumCompletion != snapshot.Job.Completion {
		u.syncAlbum(snapshot)
	}
	if snapshot.Job.Completion != u.lastCompletion {
		u.lastCompletion = snapshot.Job.Completion
		u.handleCompletion(snapshot)
		snapshot = u.app.Snapshot()
	}
	u.updateShowNamePreview(c, snapshot)
	u.currentAlbum = snapshot.Album
	u.rows = buildEpisodeRows(snapshot.Album)
	u.table.Key = func(row int) any { return u.rows[row].key }
	u.table.Label = func(row int) string { return u.rows[row].label }

	ui.Column(c).Fill().Padding(nativeMainPadding).Gap(7).Background(c.Theme().Background).Children(func() {
		u.settingsView(c, snapshot)
		u.actionsView(c, snapshot)
		first := func() { u.episodePanel(c, snapshot) }
		second := func() { u.detailsPanel(c, snapshot) }
		width, _ := c.Size()
		if width < nativeVerticalLayoutMax {
			ui.SplitVerticalPercent(c, &u.splitVertical, first, second).
				SplitLimits(ui.SplitLimits{FirstMin: 200, SecondMin: 180}).SplitReset(54).SplitGap(nativeSplitGap).Grow(1).MinHeight(0)
		} else {
			ui.SplitPercent(c, &u.splitHorizontal, first, second).
				SplitLimits(ui.SplitLimits{FirstMin: nativeSplitFirstMin, SecondMin: nativeSplitSecondMin}).SplitReset(nativeSplitDefault).SplitGap(nativeSplitGap).Grow(1).MinHeight(0)
		}
		u.footerView(c, snapshot)
		if author := strings.TrimSpace(snapshot.Author); author != "" {
			ui.Text(c, author).FontSize(11).TextColor(c.Theme().TextMuted).AlignSelf(ui.End).SingleLine()
		}
	})
	u.dialogView(c)
}

func setNativeTheme(c *ui.Context) {
	theme := *ui.LightTheme().WithAccent(ui.Hex("#1f5aa6"))
	theme.Background = ui.Hex("#f3f6fa")
	theme.Surface = ui.Hex("#ffffff")
	theme.SurfaceHover = ui.Hex("#edf4fc")
	theme.SurfacePressed = ui.Hex("#e4f0fc")
	theme.Border = ui.Hex("#b8c4d1")
	theme.Text = ui.Hex("#1d2733")
	theme.TextMuted = ui.Hex("#657384")
	theme.Danger = ui.Hex("#a12b28")
	theme.Font = "Microsoft YaHei UI"
	theme.FontSize = 13
	theme.Spacing = 3
	theme.ScrollbarStyle = ui.ScrollbarStyle{
		TrackWidth: 12, ThumbWidth: 8, MinLength: 24,
		Track: ui.Hex("#e9eef4"), Thumb: ui.Hex("#9caec1"),
	}
	c.SetTheme(&theme)
}

func (u *nativeUI) settingsView(c *ui.Context, snapshot Snapshot) {
	busy := u.busy()
	ui.Column(c).Padding(8, 10).Gap(6).Radius(5).Background(c.Theme().Surface).Border(1, ui.Hex("#d2dbe5")).Children(func() {
		ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "专辑目录").Width(66).TextAlign(ui.End)
			if ui.TextInput(c, &u.root).Placeholder("选择或粘贴包含视频与同名封面的专辑文件夹").Label("专辑目录").Grow(1).Disabled(busy).Submitted() {
				u.loadAlbum(false, "")
			}
			if ui.Button(c, "选择文件夹…").Disabled(busy).Clicked() {
				u.chooseDirectory()
			}
			if ui.Button(c, "重新载入").Disabled(busy).Clicked() {
				u.loadAlbum(false, "")
			}
		})
		ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "剧集名").Width(66).TextAlign(ui.End)
			if ui.TextInput(c, &u.showName).Placeholder("生成时用作目录和 SxxEyy 文件名前缀").Label("剧集名").Grow(1).Disabled(busy).Changed() {
				u.showNameDirty = true
				u.showNameEdited = time.Now()
			}
		})
	})
}

func (u *nativeUI) actionsView(c *ui.Context, snapshot Snapshot) {
	busy := u.busy()
	album := snapshot.Album
	windowWidth, _ := c.Size()
	rowWidth := max(float32(1260), windowWidth-2*nativeMainPadding)
	ui.ScrollHorizontal(c).FillWidth().Children(func() {
		ui.Row(c).Width(rowWidth).Gap(7).AlignItems(ui.Center).Children(func() {
			if ui.PrimaryButton(c, "开始生成").Padding(4, 20).Disabled(busy || album == nil).Clicked() {
				u.generate()
			}
			if ui.Button(c, "恢复原始目录结构").Disabled(busy || album == nil).Clicked() {
				u.restoreOriginal()
			}
			if ui.Button(c, "停止").Disabled(!snapshot.Job.Busy).Clicked() {
				u.app.Cancel()
			}
			ui.Text(c, "线程数").Padding(0, 4)
			if ui.NumberInput(c, &u.threadCount, 1, 64, 1).Label("多线程数").Width(76).Disabled(busy).Changed() {
				u.threadAuto = false
				u.settings.Threads = core.NormalizeThreads(int(u.threadCount))
				u.localStatus = fmt.Sprintf("线程数已设为 %d，将在后续任务中生效", u.settings.Threads)
			}
			if ui.Button(c, "恢复自动设置").Disabled(busy || u.threadAuto).Clicked() {
				u.threadAuto = true
				u.threadCount = float64(core.DefaultThreads())
				u.settings.Threads = 0
				u.localStatus = fmt.Sprintf("已恢复自动线程设置（当前机器默认 %d）", core.DefaultThreads())
			}
			ui.Spacer(c).MinWidth(12)
			if ui.Button(c, "显示专辑封面").Disabled(busy || album == nil).Clicked() {
				u.showAlbumDetail = true
				u.albumSelectionKey = ""
				if episode := u.selectedEpisode(); episode != nil {
					u.albumSelectionKey = episode.Key
				}
				u.selectedRow = -1
				u.tab = 0
			}
			if ui.Button(c, "使用选中条目作为专辑封面").Disabled(busy || album == nil).Clicked() {
				u.useSelectedPoster()
			}
			if ui.Button(c, "自定义专辑封面图").Disabled(busy || album == nil).Clicked() {
				u.chooseImage(func(path string) {
					u.settings.PosterSource = path
					u.settings.PosterRemove = false
					u.preview(false)
				})
			}
			if ui.Button(c, "清除专辑封面").Disabled(busy || album == nil).Clicked() {
				u.settings.PosterSource = ""
				u.settings.PosterRemove = true
				u.preview(false)
			}
		})
	})
}

func nativeButtonTextWidth(c *ui.Context, label string) float32 {
	theme := c.Theme()
	textWidth, _ := c.MeasureText(0, ui.Span{Text: label, Font: theme.Font, Size: theme.FontSize})
	return textWidth + 2*theme.Space(3.5) + 2
}

func (u *nativeUI) footerView(c *ui.Context, snapshot Snapshot) {
	status := strings.TrimSpace(u.localStatus)
	if status == "" || snapshot.Job.Busy {
		status = snapshot.Job.Message
	}
	if status == "" {
		status = "就绪"
	}
	progress := float64(snapshot.Job.Done) / float64(max(1, snapshot.Job.Total))
	if snapshot.Job.Busy && snapshot.Job.Done == 0 {
		progress = -1
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "进度").Width(36)
		ui.Progress(c, progress).Label("任务进度").Grow(1)
		ui.Text(c, status).Width(360).SingleLine().Tooltip(status)
		about := "关于"
		if ui.Button(c, about).Width(nativeButtonTextWidth(c, about)).Clicked() {
			u.showDialog("关于", aboutText)
		}
	})
}

func (u *nativeUI) updateShowNamePreview(c *ui.Context, snapshot Snapshot) {
	if !u.showNameDirty || snapshot.Album == nil || u.busy() {
		return
	}
	remaining := 350*time.Millisecond - time.Since(u.showNameEdited)
	if remaining > 0 {
		c.After(remaining)
		return
	}
	u.showNameDirty = false
	u.preview(false)
}

func (u *nativeUI) preview(showError bool) bool {
	snapshot := u.app.Snapshot()
	if snapshot.Album == nil || u.busy() {
		return false
	}
	settings := u.readSettings(true)
	err := u.app.Preview(settings)
	u.settings = cloneSettings(settings)
	if err != nil {
		u.localStatus = "生成设置无效：" + err.Error()
		if showError {
			u.showDialog("无法生成", err.Error())
		}
		return false
	}
	planned := 0
	for _, action := range u.app.Snapshot().Album.Plan {
		if action.Enabled {
			planned++
		}
	}
	u.localStatus = fmt.Sprintf("计划已更新：%d 条动作", planned)
	return true
}

func (u *nativeUI) loadAlbum(reset bool, explicitRoot string) {
	if u.busy() {
		return
	}
	root := strings.TrimSpace(explicitRoot)
	if root == "" {
		root = strings.TrimSpace(u.root)
	}
	if root == "" {
		u.showDialog("提示", "请先选择视频专辑文件夹，或输入专辑路径。")
		return
	}
	if !reset && u.loadedRoot != "" && !samePath(root, u.loadedRoot) {
		reset = true
	}
	u.root = root
	if reset {
		u.resetTable()
		u.showAlbumDetail = false
		u.albumSelectionKey = ""
		u.checked = map[string]bool{}
		u.showNameDirty = false
		u.settings.PosterSource = ""
		u.settings.PosterRemove = false
		u.settings.SeasonPosters = map[int]string{}
		u.settings.SeasonPosterRemove = nil
	}
	u.albumCompletion = -1
	u.localStatus = ""
	settings := u.readSettings(false)
	if err := u.app.Load(root, settings, reset); err != nil {
		u.localStatus = err.Error()
		u.showDialog("无法扫描", err.Error())
	}
}

func (u *nativeUI) handleCompletion(snapshot Snapshot) {
	job := snapshot.Job
	if job.Busy || job.Completion == 0 {
		return
	}
	if job.Error != "" {
		u.showDialog(job.Kind+"失败", job.Error)
		return
	}
	if job.Kind == "扫描" {
		if snapshot.Album != nil {
			u.localStatus = fmt.Sprintf("扫描完成：%d 个条目 / %d 季", len(snapshot.Album.Episodes), snapshot.Album.SeasonCount)
		} else {
			u.localStatus = job.Message
		}
		return
	}
	summary := job.Summary
	if summary == nil {
		return
	}
	root := summary.Root
	if root == "" && snapshot.Album != nil {
		root = snapshot.Album.Root
	}
	if root == "" {
		root = u.root
	}
	message := fmt.Sprintf("成功 %d 条，失败 %d 条，跳过 %d 条", summary.OK, summary.Failed, summary.Skipped)
	if summary.Cancelled {
		message += "（已中止）"
	}
	detail := "所有计划动作已完成。"
	if summary.Failed > 0 || summary.Cancelled || summary.Skipped > 0 {
		detail = "部分动作未执行、跳过或失败，请查看运行日志；不能把本次操作视为完整完成。"
	}
	switch job.Kind {
	case "生成", "恢复原始目录结构":
		u.queueDialog(dialogRequest{title: job.Kind + "结果", text: message + "\n\n" + detail + "\n\n将自动重新扫描专辑。", done: func(bool) {
			u.loadAlbum(false, root)
		}})
	case "删除 NFO":
		u.loadAlbum(false, root)
	}
}

func (u *nativeUI) albumPoster(album *core.Album) (string, string, string) {
	if source := u.settings.PosterSource; source != "" {
		return "已选：" + filepath.Base(source) + "（生成时转换为 poster.jpg）", source, "无"
	}
	if u.settings.PosterRemove {
		return "已清除：生成时删除已有 poster.jpg", "", "无"
	}
	if album != nil {
		source := filepath.Join(album.Root, core.PosterName)
		if fileExists(source) {
			return "沿用已有 poster.jpg", source, "无"
		}
	}
	return "未设置专辑封面（不生成 poster.jpg）", "", "无"
}
