package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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

	snapshot          *ui.Signal[Snapshot]
	root              *ui.Signal[string]
	showName          *ui.Signal[string]
	showNameDirty     bool
	showNameEdited    time.Time
	seasonCount       *ui.Signal[float64]
	threadCount       *ui.Signal[float64]
	threadAuto        *ui.Signal[bool]
	settings          *ui.Signal[core.Settings]
	loadedRoot        string
	currentAlbum      *core.Album
	localStatus       *ui.Signal[string]
	lastCompletion    int
	rows              *ui.Signal[[]episodeRow]
	selectedKey       *ui.Signal[string]
	selectedRows      *ui.Set[string]
	checked           *ui.Signal[map[string]bool]
	tableLayout       *ui.Signal[ui.TableLayout]
	tab               *ui.Signal[int]
	splitHorizontal   *ui.Signal[float32]
	splitVertical     *ui.Signal[float32]
	showAlbumDetail   *ui.Signal[bool]
	albumSelectionKey string
	pickerBusy        *ui.Signal[bool]

	dialogQueue        []dialogRequest
	dialog             *dialogRequest
	dialogResult       int
	dialogRevision     *ui.Signal[int]
	dialogOpen         *ui.Signal[bool]
	closePromptPending bool
	closeApproved      bool
}

func newNativeUI(app *App) *nativeUI {
	return &nativeUI{app: app}
}

func (u *nativeUI) initSignals() {
	snapshot := u.app.Snapshot()
	settings := cloneSettings(snapshot.Settings)
	initialRoot, initialShowName := "", ""
	initialSeasonCount := max(1, settings.SeasonCount)
	if snapshot.Album != nil {
		u.currentAlbum = snapshot.Album
		u.loadedRoot = snapshot.Album.Root
		initialRoot = snapshot.Album.Root
		initialShowName = snapshot.Album.ShowName
		initialSeasonCount = snapshot.Album.SeasonCount
	}
	u.snapshot = ui.NewSignalFunc(snapshot, nil)
	u.root = ui.NewSignal(initialRoot)
	u.showName = ui.NewSignal(initialShowName)
	u.seasonCount = ui.NewSignal(float64(initialSeasonCount))
	u.threadCount = ui.NewSignal(float64(core.NormalizeThreads(settings.Threads)))
	u.threadAuto = ui.NewSignal(settings.Threads <= 0)
	u.settings = ui.NewSignalFunc(settings, nil)
	u.localStatus = ui.NewSignal("")
	u.rows = ui.NewSignalFunc(buildEpisodeRows(snapshot.Album), nil)
	u.selectedKey = ui.NewSignal("")
	u.selectedRows = ui.NewSet[string]()
	u.checked = ui.NewSignalFunc(map[string]bool{}, nil)
	u.tableLayout = ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal)
	u.tab = ui.NewSignal(0)
	u.splitHorizontal = ui.NewSignal(float32(nativeSplitDefault))
	u.splitVertical = ui.NewSignal(float32(54))
	u.showAlbumDetail = ui.NewSignal(false)
	u.pickerBusy = ui.NewSignal(false)
	u.dialogRevision = ui.NewSignal(0)
	u.dialogOpen = ui.NewSignal(false)
	u.lastCompletion = snapshot.Job.Completion
}

func (u *nativeUI) resetTable() {
	u.selectedKey.Set("")
	u.tableLayout.Set(ui.TableLayout{})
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

func (u *nativeUI) updateSettings(update func(*core.Settings)) {
	settings := cloneSettings(u.settings.Peek())
	update(&settings)
	u.settings.Set(settings)
}

func (u *nativeUI) busy() bool {
	return u.pickerBusy.Peek() || u.app.IsBusy()
}

func (u *nativeUI) busyBinding() bool {
	return u.pickerBusy.Get() || u.snapshot.Get().Job.Busy
}

func (u *nativeUI) albumUnavailable() bool {
	return u.busyBinding() || u.snapshot.Get().Album == nil
}

func (u *nativeUI) readSettings(forceShowName bool) core.Settings {
	settings := cloneSettings(u.settings.Peek())
	settings.Backend = "cpu"
	settings.Threads = 0
	if !u.threadAuto.Peek() {
		settings.Threads = core.NormalizeThreads(int(u.threadCount.Peek()))
	}
	settings.SeasonCount = min(99, max(1, int(u.seasonCount.Peek())))
	settings.ShowName = strings.TrimSpace(u.showName.Peek())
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
	u.loadedRoot = snapshot.Album.Root
	u.settings.Set(cloneSettings(snapshot.Settings))
	u.root.Set(snapshot.Album.Root)
	u.showName.Set(snapshot.Album.ShowName)
	u.seasonCount.Set(float64(snapshot.Album.SeasonCount))
	u.threadCount.Set(float64(core.NormalizeThreads(snapshot.Settings.Threads)))
	u.threadAuto.Set(snapshot.Settings.Threads <= 0)
	u.showNameDirty = false
}

func (u *nativeUI) applySnapshot(snapshot Snapshot) {
	if u.snapshot == nil {
		return
	}
	apply := func(snapshot Snapshot) {
		if snapshot.Album != nil && u.currentAlbum != snapshot.Album {
			u.syncAlbum(snapshot)
		}
		u.currentAlbum = snapshot.Album
		u.snapshot.Set(snapshot)
		u.rows.Set(buildEpisodeRows(snapshot.Album))
		u.reconcileTableState(snapshot.Album)
	}
	apply(snapshot)
	if snapshot.Job.Completion != u.lastCompletion {
		u.lastCompletion = snapshot.Job.Completion
		u.handleCompletion(snapshot)
		apply(u.app.Snapshot())
	}
}

func (u *nativeUI) setCheckedEpisodes(selection map[string]bool) {
	checked := make(map[string]bool, len(selection))
	selectedRows := make([]string, 0, len(selection))
	for _, row := range u.rows.Peek() {
		if row.episode != nil && selection[row.episode.Key] {
			checked[row.episode.Key] = true
			selectedRows = append(selectedRows, row.key)
		}
	}
	u.checked.Set(checked)
	u.selectedRows.Replace(selectedRows...)
}

func (u *nativeUI) syncCheckedEpisodes() {
	checked := map[string]bool{}
	for _, row := range u.rows.Peek() {
		if row.episode != nil && u.selectedRows.PeekHas(row.key) {
			checked[row.episode.Key] = true
		}
	}
	u.setCheckedEpisodes(checked)
}

func (u *nativeUI) reconcileTableState(album *core.Album) {
	if album == nil {
		return
	}
	u.setCheckedEpisodes(u.checked.Peek())
	if key := u.selectedKey.Peek(); key != "" && tableRowByKey(u.rows.Peek(), key) == nil {
		u.selectedKey.Set("")
	}
}

func (u *nativeUI) refresh() {
	u.applySnapshot(u.app.Snapshot())
}

func (u *nativeUI) episodePanelWidth(windowWidth float32) float32 {
	contentWidth := max(0, windowWidth-2*nativeMainPadding)
	if windowWidth < nativeVerticalLayoutMax {
		return contentWidth
	}
	splitWidth := max(0, contentWidth-nativeSplitGap)
	panelWidth := splitWidth * u.splitHorizontal.Get() / 100
	if maximum := splitWidth - nativeSplitSecondMin; maximum >= nativeSplitFirstMin {
		panelWidth = min(max(panelWidth, nativeSplitFirstMin), maximum)
	}
	return panelWidth
}

func (u *nativeUI) view() {
	if u.snapshot == nil {
		u.initSignals()
	}
	c := ui.Current()
	setNativeTheme()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		u.titleBarView()
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(nativeMainPadding), s.Gap(7)).Children(func() {
			u.settingsView()
			u.actionsView()
			first := func() { u.episodePanel() }
			second := func() { u.detailsPanel() }
			ui.Dynamic(func() {
				if c.Size().Get().Width < nativeVerticalLayoutMax {
					ui.SplitVerticalPercent(u.splitVertical, first, second).
						Limits(ui.SplitLimits{FirstMin: 200, SecondMin: 180}).Reset(54).Gap(nativeSplitGap).Style(s.Grow(1), s.MinHeight(0))
				} else {
					ui.SplitPercent(u.splitHorizontal, first, second).
						Limits(ui.SplitLimits{FirstMin: nativeSplitFirstMin, SecondMin: nativeSplitSecondMin}).Reset(nativeSplitDefault).Gap(nativeSplitGap).Style(s.Grow(1), s.MinHeight(0))
				}
			})
			u.footerView()
			ui.Show(func() bool { return strings.TrimSpace(u.snapshot.Get().Author) != "" }, func() {
				ui.Text(func() string { return strings.TrimSpace(u.snapshot.Get().Author) }).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.AlignSelf(s.End), s.SingleLine(true))
			})
		})
	})
	u.dialogView()
}

func setNativeTheme() {
	c := ui.Current()
	theme := *ui.LightTheme().WithAccent(s.Hex("#1f5aa6"))
	theme.Background = s.Hex("#f3f6fa")
	theme.Surface = s.Hex("#ffffff")
	theme.SurfaceHover = s.Hex("#edf4fc")
	theme.SurfacePressed = s.Hex("#e4f0fc")
	theme.Border = s.Hex("#b8c4d1")
	theme.Text = s.Hex("#1d2733")
	theme.TextMuted = s.Hex("#657384")
	theme.Danger = s.Hex("#a12b28")
	theme.Font = "Microsoft YaHei UI"
	theme.FontSize = 13
	theme.Spacing = 3
	theme.ScrollbarStyle = ui.ScrollbarStyle{
		TrackWidth: 12, ThumbWidth: 8, MinLength: 24,
		Track: s.Hex("#e9eef4"), Thumb: s.Hex("#9caec1"),
	}
	c.SetTheme(&theme)
}

func (u *nativeUI) settingsView() {
	ui.Column().Style(s.Padding(8, 10), s.Gap(6), s.Radius(5), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Hex("#d2dbe5"))).Children(func() {
		ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
			ui.Text("专辑目录").Style(s.Width(66), s.TextAlign(s.End))
			ui.TextInput(u.root).Placeholder("选择或粘贴包含视频与同名封面的专辑文件夹").OnSubmit(func() {
				u.loadAlbum(false, "")
			}).Label("专辑目录").Style(s.Grow(1)).Disabled(u.busyBinding)
			ui.Button("选择文件夹…").Disabled(u.busyBinding).OnClick(func() {
				u.chooseDirectory()
			})
			ui.Button("重新载入").Disabled(u.busyBinding).OnClick(func() {
				u.loadAlbum(false, "")
			})
		})
		ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
			ui.Text("剧集名").Style(s.Width(66), s.TextAlign(s.End))
			ui.TextInput(u.showName).Placeholder("生成时用作专辑目录和 NFO 剧集名").Label("剧集名").OnChange(func() {
				u.showNameDirty = true
				u.showNameEdited = time.Now()
				c := ui.Current()
				c.After(350*time.Millisecond, func() {
					if u.showNameDirty && time.Since(u.showNameEdited) >= 350*time.Millisecond && u.snapshot.Peek().Album != nil && !u.busy() {
						u.showNameDirty = false
						u.preview(false)
					}
				})
			}).Style(s.Grow(1)).Disabled(u.busyBinding)
		})
	})
}

func (u *nativeUI) actionsView() {
	ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Width(func() float32 {
			width := ui.Current().Size().Get().Width
			return max(float32(1260), width-2*nativeMainPadding)
		}), s.Gap(7), s.Align(s.Center)).Children(func() {
			ui.PrimaryButton("开始生成").Style(s.Padding(4, 20)).Disabled(u.albumUnavailable).OnClick(func() {
				u.generate()
			})
			ui.Button("恢复原始目录结构").Disabled(u.albumUnavailable).OnClick(func() {
				u.restoreOriginal()
			})
			ui.Button("停止").Disabled(func() bool { return !u.snapshot.Get().Job.Busy }).OnClick(func() {
				u.app.Cancel()
			})
			ui.Text("季数").Style(s.Padding(0, 4))
			ui.NumberInput(u.seasonCount, 1, 99, 1).Label("季数").OnChange(func() {
				u.preview(false)
			}).Disabled(u.busyBinding)
			ui.Spacer().Style(s.MinWidth(12))
			ui.Button("显示专辑封面").Disabled(u.albumUnavailable).OnClick(func() {
				u.showAlbumDetail.Set(true)
				u.albumSelectionKey = ""
				if episode := u.selectedEpisode(); episode != nil {
					u.albumSelectionKey = episode.Key
				}
				u.selectedKey.Set("")
				u.tab.Set(0)
			})
			ui.Button("使用选中条目作为专辑封面").Disabled(u.albumUnavailable).OnClick(func() {
				u.useSelectedPoster()
			})
			ui.Button("自定义专辑封面图").Disabled(u.albumUnavailable).OnClick(func() {
				u.chooseImage(func(path string) {
					u.updateSettings(func(settings *core.Settings) {
						settings.PosterSource = path
						settings.PosterRemove = false
					})
					u.preview(false)
				})
			})
			ui.Button("清除专辑封面").Disabled(u.albumUnavailable).OnClick(func() {
				u.updateSettings(func(settings *core.Settings) {
					settings.PosterSource = ""
					settings.PosterRemove = true
				})
				u.preview(false)
			})
		})
	})
}

func nativeTextWidth(text string, weight s.Weight) float32 {
	theme := ui.Current().Theme()
	layout := ui.ShapeText(text, s.Of(s.Font(theme.Font), s.FontSize(theme.FontSize), s.FontWeight(weight)), 0)
	return layout.Width
}

func nativeButtonTextWidth(label string) float32 {
	theme := ui.Current().Theme()
	return nativeTextWidth(label, 0) + 2*theme.Space(3.5) + 2
}

func (u *nativeUI) statusText() string {
	snapshot := u.snapshot.Get()
	status := strings.TrimSpace(u.localStatus.Get())
	if status == "" || snapshot.Job.Busy {
		status = snapshot.Job.Message
	}
	if status == "" {
		return "就绪"
	}
	return status
}

func (u *nativeUI) footerView() {
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text("进度").Style(s.Width(36))
		ui.ProgressBar(func() float64 {
			job := u.snapshot.Get().Job
			if job.Busy && job.Done == 0 {
				return -1
			}
			return float64(job.Done) / float64(max(1, job.Total))
		}).Label("任务进度").Style(s.Grow(1))
		ui.Text(u.statusText).Style(s.Width(360), s.SingleLine(true)).Tooltip(u.statusText)
		ui.Button("关于").Style(s.Width(func() float32 { return nativeButtonTextWidth("关于") })).OnClick(func() {
			u.showDialog("关于", aboutText)
		})
	})
}

func (u *nativeUI) preview(showError bool) bool {
	snapshot := u.app.Snapshot()
	if snapshot.Album == nil || u.busy() {
		return false
	}
	settings := u.readSettings(true)
	err := u.app.Preview(settings)
	u.settings.Set(cloneSettings(settings))
	if err != nil {
		u.localStatus.Set("生成设置无效：" + err.Error())
		if showError {
			u.showDialog("无法生成", err.Error())
		}
		u.refresh()
		return false
	}
	planned := 0
	for _, action := range u.app.Snapshot().Album.Plan {
		if action.Enabled {
			planned++
		}
	}
	u.localStatus.Set(fmt.Sprintf("计划已更新：%d 条动作", planned))
	u.refresh()
	return true
}

func (u *nativeUI) loadAlbum(reset bool, explicitRoot string) {
	if u.busy() {
		return
	}
	root := strings.TrimSpace(explicitRoot)
	if root == "" {
		root = strings.TrimSpace(u.root.Peek())
	}
	if root == "" {
		u.showDialog("提示", "请先选择视频专辑文件夹，或输入专辑路径。")
		return
	}
	if !reset && u.loadedRoot != "" && !samePath(root, u.loadedRoot) {
		reset = true
	}
	u.root.Set(root)
	if reset {
		u.resetTable()
		u.showAlbumDetail.Set(false)
		u.albumSelectionKey = ""
		u.setCheckedEpisodes(map[string]bool{})
		u.showNameDirty = false
		u.showName.Set("")
		u.updateSettings(func(settings *core.Settings) {
			settings.ShowName = ""
			settings.ShowNameSet = false
			settings.PosterSource = ""
			settings.PosterRemove = false
			settings.SeasonPosters = map[int]string{}
			settings.SeasonPosterRemove = nil
		})
	}
	u.localStatus.Set("")
	settings := u.readSettings(false)
	if reset {
		settings.ShowName = ""
		settings.ShowNameSet = false
	}
	if err := u.app.Load(root, settings, reset); err != nil {
		u.localStatus.Set(err.Error())
		u.showDialog("无法扫描", err.Error())
		return
	}
	u.refresh()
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
			u.localStatus.Set(fmt.Sprintf("扫描完成：%d 个条目 / %d 季", len(snapshot.Album.Episodes), snapshot.Album.SeasonCount))
			if len(snapshot.Album.PlacementErrors) > 0 {
				paths := snapshot.Album.PlacementErrors
				shown := append([]string(nil), paths[:min(8, len(paths))]...)
				if len(paths) > len(shown) {
					shown = append(shown, fmt.Sprintf("等共 %d 个文件", len(paths)))
				}
				u.showDialog("发现异常新增媒体", "以下新增视频或封面位于季目录或其它子目录，未经过本软件整理：\n"+strings.Join(shown, "\n")+"\n\n新增视频及同名封面必须放在专辑根目录。请移回根目录后重新载入；当前已阻止生成。")
			}
		} else {
			u.localStatus.Set(job.Message)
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
		root = u.root.Peek()
	}
	message := fmt.Sprintf("成功 %d 条，失败 %d 条，跳过 %d 条", summary.OK, summary.Failed, summary.Skipped)
	if summary.Cancelled {
		message += "（已中止）"
	}
	detail := "所有计划动作已完成。"
	if summary.Failed > 0 || summary.Cancelled || summary.Skipped > 0 {
		detail = "部分动作未执行、跳过或失败，请查看运行日志；不能把本次操作视为完整完成。"
	}
	if len(summary.Messages) > 0 && (summary.Failed > 0 || summary.Cancelled) {
		shown := summary.Messages[:min(5, len(summary.Messages))]
		detail += "\n\n具体原因：\n" + strings.Join(shown, "\n")
		if len(summary.Messages) > len(shown) {
			detail += fmt.Sprintf("\n其余 %d 条请查看运行日志。", len(summary.Messages)-len(shown))
		}
	}
	switch job.Kind {
	case "检查无效记录":
		if len(summary.Messages) == 0 {
			u.showDialog("无效记录检查结果", "没有发现可清理的孤立 NFO 或无效恢复记录。")
			return
		}
		shown := summary.Messages[:min(100, len(summary.Messages))]
		text := job.Message + "\n\n待清理明细：\n" + strings.Join(shown, "\n")
		if len(summary.Messages) > len(shown) {
			text += fmt.Sprintf("\n其余 %d 项请查看运行日志中的待清理清单。", len(summary.Messages)-len(shown))
		}
		text += "\n\n仅清理上述 NFO 和恢复记录；原始视频文件和原始封面图文件禁止进入清理集合。是否继续？"
		u.confirmDialog("确认清理无效内容", text, func(yes bool) {
			if !yes {
				return
			}
			if err := u.app.ApplyCleanup(); err != nil {
				u.showDialog("无法清理无效记录", err.Error())
			}
		})
	case "生成", "恢复原始目录结构":
		u.queueDialog(dialogRequest{title: job.Kind + "结果", text: message + "\n\n" + detail + "\n\n将自动重新扫描专辑。", done: func(bool) {
			u.loadAlbum(false, root)
		}})
	case "清理无效记录":
		u.queueDialog(dialogRequest{title: "无效记录清理结果", text: job.Message + "\n\n将自动重新扫描专辑。", done: func(bool) {
			u.loadAlbum(false, root)
		}})
	case "删除 NFO":
		u.loadAlbum(false, root)
	}
}

func (u *nativeUI) albumPoster(album *core.Album) (string, string, string) {
	settings := u.settings.Get()
	if source := settings.PosterSource; source != "" {
		return "已选：" + filepath.Base(source) + "（生成时转换为 poster.jpg）", source, "无"
	}
	if settings.PosterRemove {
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
