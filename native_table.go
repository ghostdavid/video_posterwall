package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"video_posterwall_go/internal/core"
)

type episodeRow struct {
	key     string
	label   string
	season  int
	episode *core.Episode
	status  string
}

type detailField struct {
	name  string
	value string
}

var episodeColumnTitles = []string{"✓", "季", "集", "单集标题", "状态"}

var detailColumns = []ui.TableColumn{{Title: "字段", Width: 145}, {Title: "值", Width: 430}}

func buildEpisodeRows(album *core.Album) []episodeRow {
	if album == nil {
		return nil
	}
	rows := make([]episodeRow, 0, len(album.Episodes)+album.SeasonCount+1)
	for season := 0; season <= album.SeasonCount; season++ {
		matched := episodesInSeason(album, season)
		if season == 0 && len(matched) == 0 {
			continue
		}
		label := "未分配季"
		if season > 0 {
			label = fmt.Sprintf("第 %d 季", season)
		}
		rows = append(rows, episodeRow{key: "season:" + strconv.Itoa(season), label: label, season: season})
		for _, episode := range matched {
			rows = append(rows, episodeRow{key: "episode:" + episode.Key, label: episode.Title, season: season, episode: episode, status: episodeStatus(episode)})
		}
	}
	return rows
}

func episodeSeasonText(season int) string {
	if season == 0 {
		return "未分配"
	}
	return strconv.Itoa(season)
}

func episodeSeasonOptions(seasonCount int) []string {
	seasonCount = min(99, max(1, seasonCount))
	options := make([]string, 1, seasonCount+1)
	options[0] = "未分配"
	for season := 1; season <= seasonCount; season++ {
		options = append(options, strconv.Itoa(season))
	}
	return options
}

func episodeNumberText(number int) string {
	if number == 0 {
		return "—"
	}
	return strconv.Itoa(number)
}

func episodeStatus(episode *core.Episode) string {
	status := firstValue(episode.Status, "待处理") + "｜" + episode.IssueText()
	if episode.StorageNote != "" {
		status += "｜" + episode.StorageNote
	}
	if episode.Fingerprint != "" {
		status += "｜指纹 " + episode.Fingerprint[:min(8, len(episode.Fingerprint))]
	}
	return status
}

func episodeSeasonSelectWidth() float32 {
	theme := ui.Current().Theme()
	return nativeTextWidth("未分配", 0) + 2*theme.Space(3.5) + theme.Space(1.5) + theme.Space(2.5) + 2
}

func (u *nativeUI) episodeTableColumns(rows []episodeRow) []ui.TableColumn {
	c := ui.Current()
	columns := []ui.TableColumn{
		{Title: episodeColumnTitles[0], Align: s.Center},
		{Title: episodeColumnTitles[1], Align: s.Center},
		{Title: episodeColumnTitles[2], Align: s.Center},
		{Title: episodeColumnTitles[3]},
		{Title: episodeColumnTitles[4]},
	}
	theme := c.Theme()
	cellExtra := 2*theme.Space(2.5) + theme.Space(2)
	minimums := []float32{38, episodeSeasonSelectWidth() + cellExtra, 44, 0, 0}
	desired := append([]float32(nil), minimums...)
	for index, title := range episodeColumnTitles {
		width := nativeTextWidth(title, 600)
		desired[index] = max(desired[index], width+cellExtra)
	}
	minimums[3] = desired[3]
	minimums[4] = desired[4]
	for _, row := range rows {
		values := u.episodeRowValues(row)
		for index, value := range values {
			if value == "" {
				continue
			}
			width := nativeTextWidth(value, 0)
			desired[index] = max(desired[index], width+cellExtra)
		}
	}
	totalDesired := float32(0)
	for index := range desired {
		totalDesired += desired[index]
		columns[index].Width = desired[index]
		columns[index].MinWidth = minimums[index]
	}
	windowWidth := c.Size().Get().Width
	available := max(0, u.episodePanelWidth(windowWidth)-2-theme.ScrollbarStyle.TrackWidth-4)
	if available <= 0 || len(u.tableLayout.Get().Widths) > 0 {
		return columns
	}
	if totalDesired <= available {
		extra := available - totalDesired
		columns[3].Width += extra * 0.45
		columns[4].Width += extra * 0.55
		return columns
	}
	columns[3].Width = max(minimums[3], available-(totalDesired-desired[3]))
	return columns
}

func (u *nativeUI) episodePanel() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Radius(5), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Hex("#d2dbe5"))).Children(func() {
		ui.Row().Style(s.Gap(5), s.Wrap(true), s.Padding(6)).Children(func() {
			ui.Button("全选").Disabled(u.albumUnavailable).OnClick(func() {
				album := u.snapshot.Peek().Album
				checked := map[string]bool{}
				for _, episode := range album.Episodes {
					checked[episode.Key] = true
				}
				u.setCheckedEpisodes(checked)
			})
			ui.Button("清空选择").Disabled(u.albumUnavailable).OnClick(func() {
				u.setCheckedEpisodes(map[string]bool{})
			})
			ui.Button("上移").Disabled(u.albumUnavailable).OnClick(func() {
				u.moveSelected(-1)
			})
			ui.Button("下移").Disabled(u.albumUnavailable).OnClick(func() {
				u.moveSelected(1)
			})
			ui.Button("刷新列表").Disabled(u.albumUnavailable).OnClick(func() {
				u.refresh()
				album := u.snapshot.Peek().Album
				u.localStatus.Set(fmt.Sprintf("列表已刷新：%d 个条目 / %d 季（未扫描磁盘）", len(album.Episodes), album.SeasonCount))
			})
			ui.Button("清理无效记录…").Disabled(u.albumUnavailable).OnClick(func() {
				u.cleanupStaleRecords()
			})
			ui.Button("删除所选 NFO").Style(s.TextColor(s.Palette.Danger)).Disabled(u.albumUnavailable).OnClick(func() {
				u.deleteSelectedNFOs()
			})
			ui.Spacer().Style(s.MinWidth(8))
			ui.Text("线程数")
			ui.NumberInput(u.threadCount, 1, 64, 1).Label("多线程数").OnChange(func() {
				u.threadAuto.Set(false)
				threads := core.NormalizeThreads(int(u.threadCount.Peek()))
				u.updateSettings(func(settings *core.Settings) { settings.Threads = threads })
				u.localStatus.Set(fmt.Sprintf("线程数已设为 %d，将在后续任务中生效", threads))
			}).Disabled(u.busyBinding)
			ui.Button("恢复自动设置").Disabled(func() bool { return u.busyBinding() || u.threadAuto.Get() }).OnClick(func() {
				u.threadAuto.Set(true)
				u.threadCount.Set(float64(core.DefaultThreads()))
				u.updateSettings(func(settings *core.Settings) { settings.Threads = 0 })
				u.localStatus.Set(fmt.Sprintf("已恢复自动线程设置（当前机器默认 %d）", core.DefaultThreads()))
			})
		})
		ui.Dynamic(func() {
			rows := u.rows.Get()
			_ = u.seasonCount.Get()
			if len(rows) == 0 {
				message := "请选择视频专辑文件夹，或直接输入路径后重新载入"
				if u.snapshot.Get().Album != nil {
					message = "文件夹及其子目录中没有识别到视频文件"
				}
				ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text(message).Style(s.TextColor(s.Palette.TextMuted))
				})
				return
			}
			table := ui.Table(rows, func(row episodeRow) string { return row.key }, u.episodeTableColumns(rows), func(row episodeRow, col int) {
				u.episodeCell(row, col)
			}).Columns(u.tableLayout).VirtualColumns().RowHeight(34).Select(u.selectedKey).SelectMany(u.selectedRows).KeepScrollbars(true)
			table.Rows.KeepAccent()
			table.Style(s.Grow(1)).Tooltip("单击选择；Ctrl+单击切换选择；Shift+单击连续选择；Ctrl+A 全选").Disabled(u.busyBinding).OnChange(func() {
				u.syncCheckedEpisodes()
				u.showAlbumDetail.Set(false)
				u.albumSelectionKey = ""
			})
		})
	})
}

func (u *nativeUI) episodeCell(item episodeRow, col int) {
	if item.episode == nil {
		values := u.episodeRowValues(item)
		if col >= 0 && col < len(values) {
			nativeCellText(values[col], true, false)
		}
		return
	}
	episode := item.episode
	switch col {
	case 0:
		checked := ui.NewSignal(u.checked.Peek()[episode.Key])
		ui.Watch(func() bool { return u.checked.Get()[episode.Key] }, func(value, _ bool) {
			checked.Set(value)
		})
		ui.Checkbox(checked, "").Key("check:" + episode.Key).Label("选择 " + episode.Title).OnChange(func() {
			values := u.checked.Peek()
			updated := make(map[string]bool, len(values)+1)
			for key, value := range values {
				updated[key] = value
			}
			updated[episode.Key] = checked.Peek()
			u.setCheckedEpisodes(updated)
		})
	case 1:
		choice := ui.NewSignal(episodeSeasonText(episode.Season))
		options := episodeSeasonOptions(int(u.seasonCount.Peek()))
		ui.Select(choice, options).Key("season:"+episode.Key).Label("调整 "+episode.Title+" 的季").OnChange(func() {
			season := 0
			var err error
			if choice.Peek() != "未分配" {
				season, err = strconv.Atoi(choice.Peek())
			}
			if err == nil {
				u.changeSeason(episode.Key, season)
			}
		}).Style(s.MinWidth(0), s.Width(episodeSeasonSelectWidth), s.TextColor(s.Palette.Text)).Tooltip("多选时，修改任一选中行的季会同步修改所有选中条目")
	case 2:
		nativeCellText(episodeNumberText(episode.EpisodeNo), false, false)
	case 3:
		nativeCellText("　　└ "+episode.Title, false, false)
	case 4:
		nativeCellText(item.status, false, strings.HasPrefix(episode.Status, "条目已整组跳过"))
	}
}

func nativeCellText(value string, bold, danger bool) {
	if value == "" {
		value = "—"
	}
	attributes := []s.Attr{s.SingleLine(true)}
	if bold {
		attributes = append(attributes, s.FontWeight(s.Bold))
	}
	if danger {
		attributes = append(attributes, s.TextColor(s.Palette.Danger))
	}
	ui.Text(value).Style(attributes...).Tooltip(value)
}

func (u *nativeUI) episodeRowValues(item episodeRow) []string {
	if item.episode != nil {
		return []string{"", episodeSeasonText(item.episode.Season), episodeNumberText(item.episode.EpisodeNo), "　　└ " + item.episode.Title, item.status}
	}
	count := 0
	if album := u.snapshot.Peek().Album; album != nil {
		count = len(episodesInSeason(album, item.season))
	}
	if item.season == 0 {
		return []string{"", "", "", "未分配季", fmt.Sprintf("共 %d 个 · 保留在专辑根目录", count)}
	}
	return []string{"", "", "", fmt.Sprintf("第 %d 季", item.season), fmt.Sprintf("共 %d 集 · 季级元数据", count)}
}

func fileName(info *core.FileInfo) string {
	if info == nil {
		return "—"
	}
	return filepath.Base(info.Path)
}

func fileSummary(info *core.FileInfo) string {
	if info == nil {
		return "—"
	}
	value := info.Summary()
	if info.Note != "" {
		value += "（" + info.Note + "）"
	}
	return value
}

func episodesInSeason(album *core.Album, season int) []*core.Episode {
	result := []*core.Episode{}
	if album == nil {
		return result
	}
	for _, episode := range album.Episodes {
		if episode.Season == season {
			result = append(result, episode)
		}
	}
	return result
}

func (u *nativeUI) seasonDirectory(album *core.Album, season int) string {
	prefix := fmt.Sprintf("创建第 %d 季目录", season)
	for _, action := range album.Plan {
		if action.Kind == "mkdir" && strings.HasPrefix(action.Desc, prefix) {
			return action.Dst
		}
	}
	return filepath.Join(album.Root, core.SeasonDirName(season))
}

func (u *nativeUI) seasonPosterText(album *core.Album, season int, source string) string {
	settings := u.settings.Get()
	if settings.RemovesSeasonPoster(season) {
		return "已清除（生成时删除季封面）"
	}
	if custom := settings.SeasonPosters[season]; custom != "" {
		return "自定义：" + filepath.Base(custom)
	}
	first := ""
	for _, episode := range episodesInSeason(album, season) {
		if episode.Cover != nil {
			first = episode.Cover.Path
			break
		}
	}
	if source != "" {
		if samePath(source, first) {
			return "默认：本季首个条目的封面（" + filepath.Base(source) + "）"
		}
		return "沿用/迁移已有 " + filepath.Base(source)
	}
	if first != "" {
		return "默认：本季首个条目的封面（" + filepath.Base(first) + "）"
	}
	return "本季暂无可用封面"
}

func tableRowByKey(rows []episodeRow, key string) *episodeRow {
	for index := range rows {
		if rows[index].key == key {
			return &rows[index]
		}
	}
	return nil
}

func (u *nativeUI) selectedTableRow() *episodeRow {
	return tableRowByKey(u.rows.Peek(), u.selectedKey.Peek())
}

func (u *nativeUI) detailTableRow() *episodeRow {
	return tableRowByKey(u.rows.Get(), u.selectedKey.Get())
}

func (u *nativeUI) selectedEpisode() *core.Episode {
	row := u.selectedTableRow()
	if row == nil {
		return nil
	}
	return row.episode
}

func (u *nativeUI) detailsPanel() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Radius(5), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Hex("#d2dbe5"))).Children(func() {
		ui.Tabs(u.tab, "详情", "运行日志")
		ui.Dynamic(func() {
			snapshot := u.snapshot.Get()
			if u.tab.Get() == 1 {
				u.logsView(snapshot.Logs)
				return
			}
			u.detailPage(snapshot.Album)
		})
	})
}

func (u *nativeUI) detailPage(album *core.Album) {
	_ = u.settings.Get()
	if album != nil && u.showAlbumDetail.Get() {
		u.albumDetailPage(album)
		return
	}
	row := u.detailTableRow()
	caption := "选中一行查看详情"
	previewPath := ""
	emptyPreview := "选中季标题行预览季封面，选中子视频行预览该条目封面"
	fields := []detailField{}
	season := 0
	if album != nil && row != nil {
		if row.episode == nil {
			if row.season == 0 {
				caption = "未分配季 · 根目录条目"
				emptyPreview = "未分配分组没有季封面"
				fields = []detailField{
					{"类型", "未分配分组"}, {"条目数", fmt.Sprintf("%d 个", len(episodesInSeason(album, 0)))},
					{"位置", album.Root}, {"生成行为", "保留视频及同名封面，不生成单集 NFO"},
				}
			} else {
				season = row.season
				caption, previewPath, emptyPreview, fields = u.seasonDetails(album, season)
			}
		} else {
			if row.episode.Season == 0 {
				caption = "未分配季 · " + row.episode.Title
			} else {
				caption = fmt.Sprintf("第 %d 季 · 第 %d 集 · %s", row.episode.Season, row.episode.EpisodeNo, row.episode.Title)
			}
			if row.episode.Cover != nil {
				previewPath = row.episode.Cover.Path
			}
			emptyPreview = "该条目没有同名封面图"
			fields = episodeDetails(album, row.episode)
		}
	}
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(7), s.Gap(6)).Children(func() {
		ui.Text(caption).Style(s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent), s.SingleLine(true))
		u.showPreview(previewPath, emptyPreview, 0, 150)
		if season > 0 {
			u.seasonSettings(album, season)
		}
		ui.Text("元数据信息").Style(s.FontWeight(s.Bold))
		u.detailTable(fields)
	})
}

func (u *nativeUI) detailTable(fields []detailField) {
	ui.Table(fields, func(field detailField) string { return field.name }, detailColumns, func(field detailField, col int) {
		if col == 0 {
			nativeCellText(field.name, true, false)
		} else {
			nativeCellText(field.value, false, false)
		}
	}).VirtualColumns().RowHeight(28).Style(s.Grow(1), s.MinHeight(180)).KeepScrollbars(true)
}

func (u *nativeUI) albumDetailPage(album *core.Album) {
	info, source, _ := u.albumPoster(album)
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(7), s.Gap(6)).Children(func() {
		ui.Text("专辑封面").Style(s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent), s.SingleLine(true))
		preview := u.showPreview(source, "未设置专辑封面", 0, 220)
		ui.Text("封面信息").Style(s.FontWeight(s.Bold))
		ui.Dynamic(func() {
			targetRoot := firstValue(album.PlannedRoot, album.Root)
			fields := []detailField{
				{"类型", "专辑封面"},
				{"状态", info},
				{"来源文件", firstValue(source, "无")},
				{"生成目标", filepath.Join(targetRoot, core.PosterName)},
			}
			if source != "" {
				if stat, err := os.Stat(source); err == nil && stat.Mode().IsRegular() {
					fields = append(fields,
						detailField{"文件名", filepath.Base(source)},
						detailField{"文件大小", core.FormatSize(stat.Size())},
						detailField{"图片格式", strings.ToUpper(strings.TrimPrefix(filepath.Ext(source), "."))},
					)
				}
				for _, episode := range album.Episodes {
					if episode.Cover != nil && samePath(episode.Cover.Path, source) {
						fields = append(fields, detailField{"封面信息", fileSummary(episode.Cover)})
						break
					}
				}
				if bitmap := preview.Get().bitmap; bitmap != nil {
					width, height := bitmap.Size()
					fields = append(fields, detailField{"图片尺寸", fmt.Sprintf("%d×%d", width, height)})
				}
			}
			u.detailTable(fields)
		})
	})
}

func (u *nativeUI) seasonDetails(album *core.Album, season int) (string, string, string, []detailField) {
	episodes := episodesInSeason(album, season)
	directory := u.seasonDirectory(album, season)
	nfo := filepath.Join(directory, core.SeasonNFOName)
	source := u.app.EffectiveSeasonPoster(season)
	fields := []detailField{
		{"类型", "季"}, {"季标题 / title", fmt.Sprintf("第 %d 季", season)}, {"季名称 / seasonname", "不再写入"},
		{"季编号 / seasonnumber", strconv.Itoa(season)}, {"排序 / sorttitle", fmt.Sprintf("季 %02d", season)},
		{"所属剧集 / showtitle", album.ShowName}, {"剧集关联 ID", firstValue(album.SeriesID, "待生成")},
		{"本季条目数", fmt.Sprintf("%d 个", len(episodes))}, {"季目录", directory}, {"season.nfo", nfo},
		{"季封面", firstValue(source, "无")}, {"季封面来源", u.seasonPosterText(album, season, source)},
		{"season.nfo 封面引用", "不写入；由本地图片自动发现"},
	}
	return fmt.Sprintf("第 %d 季 · 季级元数据", season), source, "该季暂无封面；可在本页下方设置", fields
}

func episodeDetails(album *core.Album, episode *core.Episode) []detailField {
	runtime := "—"
	if episode.Video != nil && episode.Video.Duration > 0 {
		runtime = fmt.Sprintf("%d 分钟", max(1, int(episode.Video.Duration/60+0.5)))
	}
	nfoPath := firstValue(episode.NFOPath, "—")
	targetVideo := firstValue(episode.StorageVideoName, core.BaseVideoName(episode))
	namingNote := "未分配季：使用清理或截断后的文件名，不生成单集 NFO"
	if episode.StorageNote != "" {
		namingNote = episode.StorageNote
	}
	if episode.Season > 0 {
		var err error
		targetVideo, _, _, namingNote, err = core.EpisodeStorageNames(episode, album.ShowName)
		if err != nil {
			namingNote = "命名检查失败：" + err.Error()
		} else if namingNote == "" {
			namingNote = "符合统一格式：SxxEyy.原始文件名"
		}
	} else {
		nfoPath = "不生成（未分配季）"
	}
	return []detailField{
		{"类型", "单集"}, {"单集标题 / title", episode.Title}, {"所属剧集 / showtitle", album.ShowName},
		{"剧集关联 ID", firstValue(album.SeriesID, "待生成")}, {"单集 ID", firstValue(episode.PersistentID, episode.NFOFields["id"], "待分配季后生成")},
		{"季 / season", episodeSeasonText(episode.Season)}, {"集 / episode", episodeNumberText(episode.EpisodeNo)}, {"时长 / runtime", runtime},
		{"封面（本地同名图）", fileNameOrNone(episode.Cover)}, {"原始视频名", firstValue(episode.OriginalVideoName, "—")},
		{"视频文件", fileName(episode.Video)}, {"生成视频文件名", targetVideo}, {"命名检查", namingNote},
		{"视频信息", fileSummary(episode.Video)}, {"封面信息", fileSummary(episode.Cover)},
		{"目标季目录", firstValue(episode.SeasonDir, "—")}, {"NFO 文件", nfoPath},
		{"磁盘上已有 NFO", firstValue(episode.ExistingNFOPath, "无")}, {"已有 NFO 标题", firstValue(episode.NFOFields["title"], "—")},
		{"已有 NFO 季 / 集", firstValue(episode.NFOFields["season"], "—") + " / " + firstValue(episode.NFOFields["episode"], "—")},
		{"已有 NFO 封面", firstValue(episode.NFOFields["thumb"], "—")}, {"状态", firstValue(episode.Status, "待处理") + "；" + episode.IssueText()},
	}
}

func fileNameOrNone(info *core.FileInfo) string {
	if info == nil {
		return "无"
	}
	return filepath.Base(info.Path)
}

func (u *nativeUI) seasonSettings(album *core.Album, season int) {
	choices := []string{}
	for _, episode := range episodesInSeason(album, season) {
		if episode.Cover != nil {
			choices = append(choices, episode.Cover.Path)
		}
	}
	initial := ""
	configured := u.settings.Peek().SeasonPosters[season]
	for _, choice := range choices {
		if samePath(choice, configured) {
			initial = choice
			break
		}
	}
	if initial == "" && len(choices) > 0 {
		initial = choices[0]
	}
	choice := ui.NewSignal(initial)
	ui.Column().Style(s.Padding(7), s.Gap(6), s.Radius(4), s.BorderWidth(1), s.BorderColor(s.Hex("#d8e0ea"))).Children(func() {
		ui.Textf("第 %d 季封面设置", season).Style(s.FontWeight(s.Bold))
		if len(choices) == 0 {
			ui.Text("本季没有可用的条目封面").Style(s.TextColor(s.Palette.TextMuted))
		} else {
			ui.Select(choice, choices).Label("选择本季条目封面").OnChange(func() {
				u.useSeasonPoster(season, choice.Peek())
			}).Style(s.Width(s.Fill)).Disabled(u.busyBinding).OnScroll(func(event ui.ScrollEvent) bool {
				if event.DY == 0 || u.busy() {
					return false
				}
				current := 0
				for index, value := range choices {
					if value == choice.Peek() {
						current = index
						break
					}
				}
				delta := 1
				if event.DY < 0 {
					delta = -1
				}
				next := min(len(choices)-1, max(0, current+delta))
				if next != current {
					choice.Set(choices[next])
					u.useSeasonPoster(season, choices[next])
				}
				return true
			})
		}
		ui.Row().Style(s.Gap(5), s.Wrap(true)).Children(func() {
			ui.Button("自定义选图…").Disabled(u.busyBinding).OnClick(func() {
				u.chooseSeasonPoster(season)
			})
			ui.Button("清除季封面").Disabled(u.busyBinding).OnClick(func() {
				u.clearSeasonPoster(season)
			})
		})
		info := u.seasonPosterText(album, season, u.app.EffectiveSeasonPoster(season))
		ui.Text(info).Style(s.TextColor(s.Palette.TextMuted))
	})
}

type logRow struct {
	index   int
	message string
}

func (u *nativeUI) logsView(logs []string) {
	rows := make([]logRow, len(logs))
	for index, message := range logs {
		rows[index] = logRow{index: index, message: message}
	}
	ui.List(rows, func(row logRow) string { return strconv.Itoa(row.index) + ":" + row.message }, func(row logRow, listRow ui.ListRow) {
		ui.Text(row.message).Style(s.SingleLine(true), s.Font("Consolas"), s.FontSize(12), s.TextColor(s.Hex("#d7e2ec")), s.Padding(2, 10)).Tooltip(row.message)
	}).FollowEnd().Style(s.Grow(1), s.Width(s.Fill), s.Background(s.Hex("#11161c"))).RowWidth(1800).KeepScrollbars(true)
}
